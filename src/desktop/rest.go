package desktop

import (
	"context"

	"github.com/jinhuang712/tokenbit/src/index"
)

// rest has the index keep little in memory while the window is out of sight.
// If a store does not follow, it goes on as it was, which costs only memory.
type rest struct {
	writer, reader *index.Store
	turns          chan job // to rest or to wake
}

// job is what a store does.
type job func(*index.Store, context.Context) error

// serve has the writer do jobs beside the loop, since each waits for the write
// that is under way, which can take minutes. A job that comes before the one in
// line was begun takes its place, and one that fails is let go.
func serve(ctx context.Context, writer *index.Store, jobs <-chan job) {
	for {
		select {
		case do := <-jobs:
			_ = do(writer, ctx)
		case <-ctx.Done():
			return
		}
	}
}

func newRest(writer, reader *index.Store) rest {
	return rest{writer: writer, reader: reader, turns: make(chan job, 1)}
}

// tell has both stores rest or wake. It never waits, since the loop calls it.
func (r rest) tell(ctx context.Context, to job) {
	_ = to(r.reader, ctx)
	sendLatest(r.turns, to)
}

// follow turns the writer. It begins after the first scan, since a first
// reading is slower with little memory.
func (r rest) follow(ctx context.Context, scanned <-chan struct{}) {
	select {
	case <-scanned:
		serve(ctx, r.writer, r.turns)
	case <-ctx.Done():
	}
}
