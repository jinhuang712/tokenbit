package pages

import "github.com/egoist/mygo/ui"

// pnFocus keeps the keyboard focus in its place when new figures make every
// element anew. It knows an element by its order among those that take a tap.
var pnFocus = focusKeeper{at: -1}

type focusKeeper struct {
	next, at int
	passed   bool // the focus is on its way to the next element, with its ring
}

// skip keeps the place of an element that comes and goes, so that those after it
// keep theirs.
func (k *focusKeeper) skip() { k.next++ }

// pass hands the focus on from an element that goes with its own tap. Without
// it the keyboard would have to begin at the top again.
func (k *focusKeeper) pass() { k.at, k.passed = k.at+1, true }

func (k *focusKeeper) keep(el ui.Element) ui.Element {
	n := k.next
	k.next++
	if k.at == n {
		el.AutoFocus(ui.FocusOptions{PreventScroll: true, FocusVisible: k.passed})
	}
	return el.OnFocus(func(on bool) {
		if on {
			k.at, k.passed = n, false
		} else if k.at == n {
			k.at = -1
		}
	})
}
