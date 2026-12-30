package pages

import "github.com/egoist/mygo/ui"

const scrollPlacesKept = 64

// scrollPlaces remembers where each part of each page was scrolled to. New
// figures make every element anew, and without it each refresh would jump
// back to the top.
type scrollPlaces struct {
	revealed int        // the most recent arrival scrolled into view
	page     Selection  // the page that is being drawn
	shown    scrollView // and what it scrolls in
	parts    map[scrollPart]*ui.ScrollState
}

// scrollView is an element that scrolls, and how far it is.
type scrollView struct {
	el    ui.Element
	place *ui.ScrollState
}

type scrollPart struct {
	page Selection
	name string
}

var pnScroll = &scrollPlaces{parts: map[scrollPart]*ui.ScrollState{}}

func (p *scrollPlaces) of(name string) *ui.ScrollState {
	key := p.page
	part := scrollPart{key, name}
	if p.parts[part] == nil {
		if len(p.parts) >= scrollPlacesKept {
			clear(p.parts)
		}
		p.parts[part] = ui.NewScrollState()
	}
	return p.parts[part]
}
