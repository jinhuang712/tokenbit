package adapter

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// The inbox is a folder in which the command leaves work for the app, which
// alone writes to the index. Whatever lies there has been cleaned, and is
// checked once more when the app takes it.

// InboxDir is the folder in the data folder.
const InboxDir = "adapter-inbox"

const (
	inboxVersion   = 1
	inboxScan      = "scan"
	inboxUsage     = "usage"
	inboxSuffix    = ".json"
	maxInboxFiles  = 256
	maxInboxFile   = 32 << 20
	maxIngestInput = 16 << 20
)

// What can go wrong with the inbox.
var (
	ErrInbox     = errors.New("invalid_inbox_file")
	ErrInboxFull = errors.New("adapter_inbox_full")
)

// InboxItem is one piece of work: a scan of one adapter or of all of them, or
// usage that was handed over.
type InboxItem struct {
	File    string
	Kind    string
	Adapter string
	Usage   []SourceUsage
}

// IsUsage reports an item that brings usage.
func (i InboxItem) IsUsage() bool { return i.Kind == inboxUsage }

type inboxDoc struct {
	Version int           `json:"version"`
	Kind    string        `json:"kind"`
	Adapter string        `json:"adapter,omitempty"`
	Sources []inboxSource `json:"sources,omitempty"`
}

type inboxSource struct {
	Client  string       `json:"client"`
	Profile string       `json:"profile"`
	Result  UsageResult  `json:"result"`
	Spans   []inboxSpans `json:"spans,omitempty"`
}

// inboxSpans are the times of an event that its own JSON leaves out.
type inboxSpans struct {
	Event   int    `json:"event"`
	Elapsed int64  `json:"elapsed_ms,omitempty"`
	ToFirst *int64 `json:"to_first_ms,omitempty"`
}

// QueueScan asks the app to scan one adapter, or all of them for an empty ID.
func QueueScan(dataDir, id string) error {
	return queue(dataDir, inboxDoc{Kind: inboxScan, Adapter: id})
}

// QueueUsage hands usage that the sanitizer cleaned to the app.
func QueueUsage(dataDir, id string, usage []SourceUsage) error {
	doc := inboxDoc{Kind: inboxUsage, Adapter: id}
	for _, u := range usage {
		src := inboxSource{Client: u.Client, Profile: u.Profile, Result: u.Result}
		for i, e := range u.Result.Events {
			if e.ElapsedMS != 0 || e.ToFirstMS != nil {
				src.Spans = append(src.Spans, inboxSpans{Event: i, Elapsed: e.ElapsedMS, ToFirst: e.ToFirstMS})
			}
		}
		doc.Sources = append(doc.Sources, src)
	}
	return queue(dataDir, doc)
}

func queue(dataDir string, doc inboxDoc) error {
	doc.Version = inboxVersion
	data, err := json.Marshal(doc)
	if err != nil || len(data) > maxInboxFile {
		return fmt.Errorf("%w: too large", ErrInbox)
	}
	dir, err := OpenInbox(dataDir)
	if err != nil {
		return ErrRegistryWrite
	}
	names, err := InboxFiles(dataDir)
	if err != nil || len(names) >= maxInboxFiles {
		return ErrInboxFull
	}
	tag, err := nonce()
	if err != nil {
		return ErrRegistryWrite
	}
	// The name begins with the time, so that the oldest comes first.
	name := fmt.Sprintf("%s-%s-%s%s", time.Now().UTC().Format("20060102T150405.000000000"), doc.Kind, tag, inboxSuffix)
	if writeWhole(dir, name, data) != nil {
		return ErrRegistryWrite
	}
	return nil
}

// OpenInbox makes the folder if it is not there yet.
func OpenInbox(dataDir string) (string, error) {
	dir := filepath.Join(dataDir, InboxDir)
	return dir, os.MkdirAll(dir, privateDir)
}

// InboxFiles names what lies in the inbox, the oldest first.
func InboxFiles(dataDir string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(dataDir, InboxDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasSuffix(e.Name(), inboxSuffix) && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	slices.Sort(out)
	return out, nil
}

// ReadInbox reads one file of the inbox. Only the adapter of usage says whether
// that usage is clean: see Sanitizer.Verify.
func ReadInbox(dataDir, name string) (InboxItem, error) {
	var doc inboxDoc
	data, err := readBounded(filepath.Join(dataDir, InboxDir, name), maxInboxFile)
	if err != nil || decodeStrict(data, &doc) != nil || !doc.valid() {
		return InboxItem{}, ErrInbox
	}
	item := InboxItem{File: name, Kind: doc.Kind, Adapter: doc.Adapter}
	for _, src := range doc.Sources {
		usage, ok := src.usage()
		if !ok {
			return InboxItem{}, ErrInbox
		}
		item.Usage = append(item.Usage, usage)
	}
	return item, nil
}

func (d inboxDoc) valid() bool {
	switch {
	case d.Version != inboxVersion:
		return false
	case d.Kind == inboxScan:
		return len(d.Sources) == 0 && (d.Adapter == "" || meter.ValidExtSegment(d.Adapter))
	}
	return d.Kind == inboxUsage && meter.ValidExtSegment(d.Adapter)
}

// usage puts the times back that the JSON of an event leaves out.
func (s inboxSource) usage() (SourceUsage, bool) {
	events := s.Result.Events
	for _, at := range s.Spans {
		if at.Event < 0 || at.Event >= len(events) {
			return SourceUsage{}, false
		}
		events[at.Event].ElapsedMS, events[at.Event].ToFirstMS = at.Elapsed, at.ToFirst
	}
	return SourceUsage{Client: s.Client, Profile: s.Profile, Result: s.Result}, true
}

// DropInbox removes a file that has been dealt with.
func DropInbox(dataDir, name string) error {
	return os.Remove(filepath.Join(dataDir, InboxDir, filepath.Base(name)))
}

// MaxIngestInput bounds what can be handed over at once.
const MaxIngestInput = maxIngestInput

// DecodeIngest cleans usage that somebody hands over in the lines of the
// protocol. There was no request, so that each line names its client, and its
// profile unless that is "default".
func DecodeIngest(reg RegisteredAdapter, data []byte) ([]SourceUsage, error) {
	if !reg.Manifest.Can(CapUsage) {
		return nil, ErrUnsupported
	}
	if len(data) > maxIngestInput {
		return nil, ErrOutputLimit
	}
	raw, err := decodeUsage(reg.Manifest, data)
	if err != nil {
		return nil, err
	}
	if raw.Mode != ModeIncremental || !raw.Complete {
		return nil, fmt.Errorf("%w: what is handed over is incremental and complete", ErrResult)
	}
	clean := NewSanitizer(reg.Manifest)
	clean.modes = []string{ModeIncremental}
	parts := splitSources(clean, raw)
	out := make([]SourceUsage, 0, len(parts))
	for _, part := range parts {
		req := UsageRequest{Client: part.Client, Profile: clean.profile(part.Profile)}
		result, err := clean.Usage(req, part.Result)
		if err != nil {
			return nil, err
		}
		out = append(out, SourceUsage{Client: req.Client, Profile: req.Profile, Result: result})
	}
	return out, nil
}

// splitSources sorts lines by the profile that they are about, in the order in
// which the profiles first come up.
func splitSources(clean Sanitizer, raw UsageResult) []SourceUsage {
	var parts []SourceUsage
	of := func(client, profile string) *UsageResult {
		if profile == "" {
			profile = defaultRoute
		}
		i := slices.IndexFunc(parts, func(p SourceUsage) bool {
			return p.Client == client && clean.profile(p.Profile) == clean.profile(profile)
		})
		if i < 0 {
			i = len(parts)
			parts = append(parts, SourceUsage{Client: client, Profile: profile, Result: UsageResult{Mode: ModeIncremental, Complete: true}})
		}
		return &parts[i].Result
	}
	for _, e := range raw.Events {
		to := of(e.Client, e.Profile)
		to.Events = append(to.Events, e)
	}
	for _, v := range raw.Rejections {
		to := of(v.Client, v.Profile)
		to.Rejections = append(to.Rejections, v)
	}
	for _, o := range raw.Observations {
		to := of(o.Client, o.Profile)
		to.Observations = append(to.Observations, o)
	}
	if len(parts) == 1 {
		parts[0].Result.Gaps = raw.Gaps // otherwise nobody can say whose they are
	}
	return parts
}
