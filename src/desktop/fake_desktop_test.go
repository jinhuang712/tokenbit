package desktop

import (
	"fmt"
	"maps"
	"os"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/apptest"
)

// The tests run inside the app on a fake desktop, so that they can open and
// close its windows without one on the screen. Where the windows were goes to
// places, and what else MyGo would keep for the user to a folder of the tests.
func TestMain(m *testing.M) { os.Exit(runApart(m)) }

func runApart(m *testing.M) int {
	folder, err := os.MkdirTemp("", "tokenbit-desktop-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() { _ = os.RemoveAll(folder) }()
	mygo.App.SetPath(mygo.PathUserData, folder)
	mygo.App.SetWindowStateStore(places)
	return apptest.Run(m)
}

// places keeps in memory what MyGo remembers of the windows.
var places = &windowPlaces{live: map[string]mygo.WindowState{}}

// windowPlaces is a store for MyGo, which loads it once in a process and goes
// on with the map it got. So that map is the one to clear between two tests:
// App.ClearWindowStates would end the remembering for all the tests to come.
type windowPlaces struct {
	live, saved map[string]mygo.WindowState
	loads       int
}

func (p *windowPlaces) LoadWindowStates() (map[string]mygo.WindowState, error) {
	p.loads++
	return p.live, nil
}

func (p *windowPlaces) SaveWindowStates(states map[string]mygo.WindowState) error {
	p.saved = maps.Clone(states)
	return nil
}

func (p *windowPlaces) forget() {
	onMain(func() {
		clear(p.live)
		p.saved = nil
	})
}
