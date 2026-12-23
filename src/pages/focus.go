package pages

import "github.com/egoist/mygo/ui"

// pnFocus keeps the keyboard focus in its place when new figures make every
// element anew. It knows an element by its order among those that take a tap.
var pnFocus = focusKeeper{at: -1}

type focusKeeper struct{ next, at int }

func (k *focusKeeper) keep(el ui.Element) ui.Element {
	n := k.next
	k.next++
	if k.at == n {
		el.AutoFocus(ui.FocusOptions{PreventScroll: true})
	}
	return el.OnFocus(func(on bool) {
		if on {
			k.at = n
		} else if k.at == n {
			k.at = -1
		}
	})
}
