package index

import (
	"context"
	"io"
	"os"
	"slices"

	"github.com/jinhuang712/tokenbit/src/adapter"
)

// state is the newest one of a file, of this pass or committed.
func (p *updatePass) state(key string) stream {
	for _, ch := range slices.Backward(p.batch) {
		if ch.key == key {
			return ch.state
		}
	}
	return p.scanner.states[key]
}

// inheritedRoute is the route that a subagent of Claude Code starts with. Its
// own log need not name one. Without its parent it keeps what an earlier scan
// took from there, and is not taken for the login otherwise.
func (p *updatePass) inheritedRoute(v file, prev stream) adapter.ClaudeRoute {
	if !v.subagent {
		return adapter.ClaudeRoute{}
	}
	if v.parent != nil {
		if parent := p.state(v.parent.key); parent.ClaudeRouteRead {
			return handedDownRoute(parent)
		}
	}
	if prev.ClaudeRouteRead && prev.ClaudeInherited.Connection != "" {
		return prev.ClaudeInherited
	}
	return adapter.ClaudeOther
}

func handedDownRoute(parent stream) adapter.ClaudeRoute {
	switch taken := parent.ClaudeRouteSummary; {
	case taken.Multiple:
		return adapter.ClaudeMultiple
	case taken.Route.Connection != "":
		return taken.Route
	case parent.ClaudeInherited.Connection != "":
		return parent.ClaudeInherited // a subagent that started another
	default:
		return adapter.ClaudeLogin
	}
}

// readParent reads the transcript that started a subagent before the subagent,
// once in a pass.
func (p *updatePass) readParent(ctx context.Context, v file) error {
	if v.client == "claude" {
		p.visited[v.key] = true
	}
	if v.parent == nil || p.visited[v.parent.key] || !isRegularFile(v.parent.path) {
		return nil
	}
	return p.readFile(ctx, *v.parent, scanHot, nil)
}

// rereadSubagents corrects the subagents that were read with another route
// than their parent now hands down.
func (p *updatePass) rereadSubagents(ctx context.Context, parent file) error {
	for _, v := range p.scanner.subagents[parent.key] {
		st := p.state(v.key)
		if !st.ClaudeRouteRead || st.ClaudeInherited == p.inheritedRoute(v, st) || !isRegularFile(v.path) {
			continue
		}
		if err := p.readFile(ctx, v, scanHot, nil); err != nil {
			return err
		}
	}
	return nil
}

// resumeClaude takes over what the counted part of a transcript said about its
// routes and refusals. A state from before either was read gets it from that
// part once. It answers false where requests of that part went another way than
// they were counted, so that the whole transcript is read again.
func (cr *changeReader) resumeClaude(ctx context.Context, f *os.File) (bool, error) {
	prev, start := cr.prev, cr.file.inherited
	if cr.countedRoute() != start {
		return false, nil
	}
	past := adapter.ClaudePrefix{Route: prev.ClaudeRoute, Summary: prev.ClaudeRouteSummary}
	if !prev.ClaudeRouteRead || !prev.ClaudeLimitsRead {
		scanned, err := adapter.ScanClaudePrefix(ctx, io.NewSectionReader(f, 0, prev.Cursor.Offset), start)
		if err != nil {
			return false, err
		}
		if prev.Rejections = scanned.Rejections; !prev.ClaudeRouteRead {
			past = scanned
		}
	}
	if past.NeedsReplay {
		return false, nil
	}
	if prev.Cursor.Session != "" {
		past.Answer() // only an answer names the session of the cursor
	}
	cr.st.ClaudeRoute, cr.st.ClaudeRouteSummary = past.Route, past.Summary
	cr.st.Rejections = slices.Clone(prev.Rejections)
	return true, nil
}

// countedRoute is the one that a transcript was taken to start with. Before
// routes were read, that was the login for a subagent as well.
func (cr *changeReader) countedRoute() adapter.ClaudeRoute {
	if cr.file.subagent && !cr.prev.ClaudeRouteRead {
		return adapter.ClaudeLogin
	}
	return cr.prev.ClaudeInherited
}
