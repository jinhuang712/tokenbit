package desktop

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/pages"
)

// unseenRest is how long new figures wait to be drawn before the app rests.
// Going from one app to another and back brings a window up again sooner, and
// each return asks for the figures anew.
const unseenRest = 10 * time.Second

// sight tells the loop whether anybody can see the main window. Tools at work
// bring new figures every second, and a window that is behind another one, on
// another desktop or on a dark screen would work them all out for nobody.
//
// It goes by what is drawn: MyGo holds the frames of a window that nothing
// shows of, and draws them as soon as some of it does. The system tells only of
// a change, and so never of a window that was covered from the start. sight runs
// on the main thread.
type sight struct {
	tell   func(away bool)
	later  func(fn func()) (cancel func()) // runs fn after unseenRest
	cancel func()                          // ends the wait for a frame, nil while there is none
	away   bool                            // what the loop was told last
	told   bool                            // false until the app opens its window or starts without one
}

func newSight(tell func(away bool)) *sight {
	return &sight{tell: tell, later: func(fn func()) func() {
		t := time.AfterFunc(unseenRest, func() { mygo.RunOnMain(fn) })
		return func() { t.Stop() }
	}}
}

// mount watches the window that is being drawn, which shows the view.
func (s *sight) mount(view func() *pages.Screen) {
	ui.AfterFrame(s.drew)
	ui.Watch(view, func(_, _ *pages.Screen) { s.brought() })
}

// brought takes in that the window has something new to draw.
func (s *sight) brought() {
	if s.away || s.cancel != nil {
		return
	}
	var ended bool // the wait can end just as its time is up
	stop := s.later(func() {
		if !ended {
			s.set(true)
		}
	})
	s.cancel = func() { ended = true; stop() }
}

// drew takes in that a frame of the window was shown.
func (s *sight) drew() { s.set(false) }

// set tells at once, and only of a change.
func (s *sight) set(away bool) {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	if !s.told || s.away != away {
		s.told, s.away = true, away
		s.tell(away)
	}
}
