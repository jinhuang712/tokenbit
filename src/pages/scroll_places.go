package pages

import "github.com/egoist/mygo/ui"

const scrollPlacesKept = 64

// scrollPlaces remembers where each part of each page was scrolled to. New
// figures make every element anew, and without it each refresh would jump
// back to the top.
type scrollPlaces struct {
	page  Selection // the page that is being drawn
	parts map[scrollPart]*ui.ScrollState
}

type scrollPart struct {
	page Selection
	name string
}

var pnScroll = &scrollPlaces{parts: map[scrollPart]*ui.ScrollState{}}

func (p *scrollPlaces) of(name string) *ui.ScrollState {
	part := scrollPart{p.page, name}
	if p.parts[part] == nil {
		if len(p.parts) >= scrollPlacesKept {
			clear(p.parts)
		}
		p.parts[part] = ui.NewScrollState()
	}
	return p.parts[part]
}
