package desktop

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/pages"
)

const zoomNoteHold = 900 * time.Millisecond // before the note fades

// zoomNote tells for a moment what a key of the zoom did. Each view of the main
// window has one of its own, so that nothing is left of it in the next.
type zoomNote struct {
	notice *ui.Signal[pages.ZoomNotice]
	after  func(d time.Duration, fn func()) (cancel func())
	cancel func() // ends the wait, nil while there is none
}

func newZoomNote(view *ui.Context) *zoomNote {
	return &zoomNote{notice: ui.NewSignal(pages.ZoomNotice{}), after: view.After}
}

// tell shows a notice, for as long after the last key as after a single one.
func (n *zoomNote) tell(notice pages.ZoomNotice) {
	if n == nil {
		return // the window has closed
	}
	n.halt()
	n.notice.Set(notice)
	n.cancel = n.after(zoomNoteHold, n.clear)
}

func (n *zoomNote) clear() {
	if n == nil {
		return
	}
	n.halt()
	n.notice.Set(pages.ZoomNotice{})
}

func (n *zoomNote) halt() {
	if n.cancel != nil {
		n.cancel()
		n.cancel = nil
	}
}

// limitOf tells that a step in or out left the zoom where it was, or lower for
// a window that could not grow.
func limitOf(dir, was, now int) pages.ZoomLimit {
	switch {
	case dir > 0 && now <= was:
		return pages.ZoomMost
	case dir < 0 && now >= was:
		return pages.ZoomLeast
	}
	return pages.ZoomFree
}
