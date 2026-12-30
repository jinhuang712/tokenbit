package index

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/codex"
	"github.com/jinhuang712/tokenbit/src/meter"
)

const (
	streamBoundaryBytes = 1024
	maxZstdDecoderMem   = 128 << 20
)

func boundary(f *os.File, at int64) (string, error) {
	buf := make([]byte, min(at, streamBoundaryBytes))
	if _, err := f.ReadAt(buf, at-int64(len(buf))); err != nil {
		return "", err
	}
	return codex.Hash(string(buf)), nil
}

func signature(path string) (string, error) {
	var v strings.Builder
	for _, ext := range []string{"-wal", "-journal"} {
		st, err := os.Lstat(path + ext)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&v, "%s:%d:%d:%s", ext, st.ModTime().UnixNano(), st.Size(), fileID(st))
	}
	return v.String(), nil
}

func openVerifiedFile(path string, info os.FileInfo) (*os.File, error) {
	f, current, err := openRegularNoBlock(path)
	if err != nil {
		return nil, err
	}
	if !os.SameFile(current, info) {
		_ = f.Close()
		return nil, errors.New("replaced_file")
	}
	return f, nil
}

type changeReader struct {
	file    file
	info    os.FileInfo
	prev    stream
	st      stream
	same    bool
	ch      *change
	parents func(string) map[string]bool
}

// errUnsupportedClient reports a file of a client that has no reader here.
var errUnsupportedClient = errors.New("unsupported_client")

func readChange(ctx context.Context, v file, prev stream, parents func(string) map[string]bool) (*change, error) {
	if !meter.BuiltInClient(v.client) {
		return nil, fmt.Errorf("%w: %q", errUnsupportedClient, v.client)
	}
	info, st, err := prepareStream(v)
	if err != nil {
		return nil, err
	}
	cr := &changeReader{
		file:    v,
		info:    info,
		prev:    prev,
		st:      st,
		same:    isSameStream(v, prev, st),
		ch:      &change{key: v.key, replace: true},
		parents: parents,
	}
	unchanged, err := cr.isUnchanged()
	if err != nil || unchanged {
		return nil, err
	}
	if err = cr.readContent(ctx); err != nil {
		return nil, err
	}
	if err = verifyStableFile(v, info, cr.st); err != nil {
		return nil, err
	}
	normalizeChangeEvents(v, cr.ch, &cr.st)
	cr.ch.forgetPauses()
	cr.ch.sanitizeBuiltIn(v.client, &cr.st)
	cr.ch.state = cr.st
	return cr.ch, nil
}

func prepareStream(v file) (os.FileInfo, stream, error) {
	info, err := os.Lstat(v.path)
	if err != nil {
		return nil, stream{}, err
	}
	if !info.Mode().IsRegular() {
		return nil, stream{}, errors.New("unavailable")
	}
	st := stream{
		Client: v.client, Profile: v.profile, ExtraProfile: v.extraProfile,
		Size: info.Size(), Modified: info.ModTime().UnixNano(),
		Compressed: v.packed, FileID: fileID(info),
		TimingRead: v.client == "codex" || v.client == "opencode",
		OutputRead: v.client != "gemini" && v.client != "claude-desktop",
	}
	if v.db {
		if st.Signature, err = signature(v.path); err != nil {
			return nil, stream{}, err
		}
	}
	return info, st, nil
}

func isSameStream(v file, prev, st stream) bool {
	if prev.Client != v.client || prev.Profile != v.profile || prev.ExtraProfile != v.extraProfile || prev.FileID != st.FileID {
		return false
	}
	// Older cursors can lack the Codex parent/response context or the
	// timing records. Replay only affected readable sources once.
	if st.TimingRead && !prev.TimingRead || st.OutputRead && !prev.OutputRead || v.client == "codex" && (!prev.CodexReplayChecked || !prev.CodexZeroResetChecked) {
		return false
	}
	if v.client == "opencode" && prev.OpenCodeLoginStore == "" {
		return false // Revisit an old DB cursor once for login-store discovery.
	}
	return true
}

func (cr *changeReader) keepForkCursor() (bool, error) {
	if cr.prev.Cursor.Parent == "" {
		return true, nil
	}
	if cr.parents == nil {
		return false, &codex.DeferredFork{Session: cr.prev.Cursor.Session, Parent: cr.prev.Cursor.Parent}
	}
	turns := cr.parents(cr.prev.Cursor.Parent)
	if len(turns) == 0 {
		return false, codex.ErrParent
	}
	return cr.prev.Cursor.ForkPrefixMatches(turns), nil
}

func (cr *changeReader) sameMetadata() bool { return cr.same && cr.st.untouched(cr.prev) }

// untouched reports a file that nobody wrote to since the other reading of it.
func (st stream) untouched(prev stream) bool {
	return st.Size == prev.Size && st.Modified == prev.Modified && st.Signature == prev.Signature
}

func (cr *changeReader) isUnchanged() (bool, error) {
	if !cr.sameMetadata() {
		return false, nil
	}
	keep, err := cr.keepForkCursor()
	if err != nil || !keep {
		return false, err
	}
	return cr.file.client != "claude" || cr.prev.ClaudeLimitsRead && cr.prev.ClaudeRouteRead && cr.prev.ClaudeInherited == cr.file.inherited, nil
}

func (cr *changeReader) readContent(ctx context.Context) error {
	if cr.file.db {
		return cr.readDatabase(ctx)
	}
	return cr.readFile(ctx)
}

func (cr *changeReader) readDatabase(ctx context.Context) error {
	b, err := adapter.Database(ctx, cr.file.client, cr.file.path)
	if err != nil {
		return err
	}
	cr.ch.events = b.Events
	cr.st.OpenCodeLoginStore = b.OpenCodeLoginStore
	cr.st.Cursor.Reasons = b.Gaps
	for _, n := range b.Gaps {
		cr.st.Cursor.Skipped += n
	}
	return nil
}

func (cr *changeReader) readFile(ctx context.Context) error {
	f, err := openVerifiedFile(cr.file.path, cr.info)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if err = cr.tryResume(ctx, f); err != nil {
		return err
	}
	start := cr.st.Cursor.Offset
	var src io.Reader = io.NewSectionReader(f, start, cr.st.Size-start)
	if cr.file.packed {
		dec, err := zstd.NewReader(src, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(maxZstdDecoderMem))
		if err != nil {
			return err
		}
		defer dec.Close()
		src = dec
	}
	if err = cr.decodeStream(ctx, start, src); err != nil {
		return err
	}
	return recordStreamBoundaries(cr.file, f, &cr.st)
}

func (cr *changeReader) tryResume(ctx context.Context, f *os.File) error {
	v := cr.file
	if v.packed || v.client == "gemini" || v.client == "claude-desktop" || !cr.same || (!cr.sameMetadata() && cr.st.Size <= cr.prev.Size) || cr.prev.Cursor.Offset <= 0 {
		return nil
	}
	tail, err := boundary(f, cr.prev.Cursor.Offset)
	if err != nil {
		return err
	}
	head, err := boundary(f, min(streamBoundaryBytes, cr.prev.Cursor.Offset))
	if err != nil {
		return err
	}
	if tail != cr.prev.Tail || head != cr.prev.Head {
		return nil
	}
	keep, err := cr.keepCursor(ctx, f)
	if err != nil || !keep {
		return err
	}
	cr.st.Cursor = cr.prev.Cursor
	cr.st.Cursor.Reasons = maps.Clone(cr.prev.Cursor.Reasons)
	cr.st.Cursor.Started = slices.Clip(cr.prev.Cursor.Started)
	cr.ch.replace = false
	return nil
}

func (cr *changeReader) keepCursor(ctx context.Context, f *os.File) (bool, error) {
	if cr.file.client == "claude" {
		return cr.resumeClaude(ctx, f)
	}
	return cr.keepForkCursor()
}

func (cr *changeReader) decodeStream(ctx context.Context, start int64, src io.Reader) error {
	switch cr.file.client {
	case "codex":
		return cr.decodeCodex(ctx, src)
	case "claude-desktop":
		return decodeClaudeDesktopStream(cr.file, src, cr.ch)
	case "claude", "gemini":
		return cr.decodeBatch(ctx, start, src)
	default:
		return fmt.Errorf("%w: %q", errUnsupportedClient, cr.file.client)
	}
}

func (cr *changeReader) decodeCodex(ctx context.Context, src io.Reader) error {
	c := &cr.st.Cursor
	events, err := c.Read(ctx, src, cr.parents)
	cr.st.CodexReplayChecked = true
	cr.st.CodexZeroResetChecked = true
	if err != nil {
		return err
	}
	if c.Session == "" {
		return errors.New("missing_header")
	}
	for _, ev := range events {
		basis := "counter_delta"
		if strings.HasPrefix(ev.Identity, "r:") {
			basis = "response"
		}
		cr.ch.events = append(cr.ch.events, meter.Event{
			Client: cr.file.client, Version: c.Version, Session: c.Session, ID: ev.Identity, Turn: ev.Turn,
			Project: ev.Project, Model: ev.Model, At: ev.At, Tokens: ev.Tokens, Line: ev.Line, Basis: basis,
			Provider: c.Provider, Account: ev.BillingAccount, Creator: c.Account, Connection: c.Provider, NoCache: ev.NoCache, OutputMS: ev.OutputMS,
		})
	}
	cr.ch.messages, c.Messages = c.Messages, nil
	if !c.LastActivity.IsZero() {
		cr.ch.events = append(cr.ch.events, meter.Event{
			ID: "task:" + c.Session, Client: cr.file.client, At: c.LastActivity, Project: c.Project, Model: c.Model,
			Provider: c.Provider, Connection: c.Provider, Creator: c.Account, Session: c.Session, NoUsage: true, Basis: "task_started",
		})
	}
	appendCodexWindows(cr.file.profile, c, cr.ch)
	c.Samples = nil
	return nil
}

func appendCodexWindows(profile string, c *codex.Cursor, ch *change) {
	if !c.AccountScoped || c.Account == "" {
		return
	}
	for _, lim := range c.Samples {
		for _, w := range [2]*codex.Window{lim.Primary, lim.Secondary} {
			if w == nil {
				continue
			}
			var reset time.Time
			if w.Reset != 0 {
				reset = time.Unix(w.Reset, 0).UTC()
			}
			ch.windows = append(ch.windows, meter.Sample{
				Client: "codex", Profile: profile, Subscription: "chatgpt", Account: c.Account, Pool: "codex",
				Minutes: w.Minutes, Reset: reset, AsOf: lim.AsOf, Used: w.Used, Fixed: !reset.IsZero(),
			})
		}
	}
}

func decodeClaudeDesktopStream(v file, src io.Reader, ch *change) error {
	windows, err := adapter.ClaudeHistory(src)
	if err != nil {
		return err
	}
	for i := range windows {
		windows[i].Profile = v.profile
	}
	ch.windows = windows
	return nil
}

func (cr *changeReader) decodeBatch(ctx context.Context, start int64, src io.Reader) error {
	b, err := cr.readBatch(ctx, start, src)
	if err != nil {
		return err
	}
	if cr.ch.replace && cr.prev.Client != "" && cr.torn(b.Partial) {
		return errors.New("incomplete_replacement")
	}
	c := &cr.st.Cursor
	c.Offset, c.Line, c.Partial = b.Offset, b.Line, b.Partial
	if c.Reasons == nil {
		c.Reasons = map[string]int{}
	}
	for k, n := range b.Gaps {
		c.Reasons[k] += n
		c.Skipped += n
	}
	cr.ch.events = b.Events
	return nil
}

// torn tells a rewrite caught halfway: it exposes an empty file for a moment,
// or one without its end. Gemini writes the whole file again. A Claude log only
// grows, so one that has not shrunk is as complete as it was before.
func (cr *changeReader) torn(partial bool) bool {
	shrunk := cr.st.Size < cr.prev.Size
	return shrunk && cr.st.Size == 0 || partial && (shrunk || cr.file.client == "gemini")
}

func (cr *changeReader) readBatch(ctx context.Context, start int64, src io.Reader) (meter.Batch, error) {
	switch cr.file.client {
	case "claude":
		return cr.readClaude(ctx, start, src)
	case "gemini":
		return adapter.Gemini(ctx, src, filepath.Base(cr.file.path))
	default:
		return meter.Batch{}, fmt.Errorf("%w: %q", errUnsupportedClient, cr.file.client)
	}
}

func (cr *changeReader) readClaude(ctx context.Context, start int64, src io.Reader) (meter.Batch, error) {
	st := &cr.st
	b, state, err := adapter.ClaudeWithRoute(ctx, src, start, st.Cursor.Line, adapter.ClaudeState{
		Route: cmp.Or(st.ClaudeRoute, cr.file.inherited), Summary: st.ClaudeRouteSummary,
	})
	st.ClaudeLimitsRead, st.ClaudeRouteRead, st.ClaudeInherited = true, true, cr.file.inherited
	st.ClaudeRoute, st.ClaudeRouteSummary = state.Route, state.Summary
	st.Rejections = append(st.Rejections, b.Rejections...)
	for i := range st.Rejections {
		st.Rejections[i].Profile = cr.file.profile
	}
	return b, err
}

func recordStreamBoundaries(v file, f *os.File, st *stream) error {
	if v.packed {
		return nil
	}
	var err error
	if st.Tail, err = boundary(f, st.Cursor.Offset); err != nil {
		return err
	}
	st.Head, err = boundary(f, min(streamBoundaryBytes, st.Cursor.Offset))
	return err
}

func verifyStableFile(v file, info os.FileInfo, st stream) error {
	after, err := os.Lstat(v.path)
	if err != nil || !os.SameFile(info, after) || after.Size() < st.Size || v.client == "claude-desktop" && after.Size() != st.Size || after.Size() == st.Size && after.ModTime().UnixNano() != st.Modified {
		return errors.New("unstable_file")
	}
	return nil
}

func normalizeChangeEvents(v file, ch *change, st *stream) {
	for i := range ch.events {
		e := &ch.events[i]
		e.Profile = v.profile
		e.ExtraProfile = v.extraProfile
		e.Session = cmp.Or(e.Session, v.key)
		e.Project = cmp.Or(e.Project, "unknown")
		e.Model = cmp.Or(e.Model, "unknown")
		e.Provider = cmp.Or(e.Provider, "unknown")
		e.Connection = cmp.Or(e.Connection, defaultConnection)
		if st.Cursor.Session == "" {
			st.Cursor.Session = e.Session
		}
	}
}
