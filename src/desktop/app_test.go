package desktop

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jinhuang712/tokenbit/src/pages"
)

func TestDesktopChannelSendHelpers(t *testing.T) {
	latest := make(chan int, 1)
	sendLatest(latest, 1)
	sendLatest(latest, 2)
	if got := <-latest; got != 2 {
		t.Fatalf("sendLatest delivered %d, want 2", got)
	}
	nb := make(chan int, 1)
	sendNonBlocking(nb, 10)
	sendNonBlocking(nb, 20)
	if got := <-nb; got != 10 {
		t.Fatalf("sendNonBlocking delivered %d, want 10", got)
	}
}

func TestWindowFitsASmallScreen(t *testing.T) {
	for room, want := range map[int]int{0: 1130, 1920: 1130, 1024: 1024} {
		if got := fit(pages.WindowWidth, room); got != want {
			t.Errorf("a screen of %d gives %d instead of %d", room, got, want)
		}
	}
}

// The index fails while a refresh runs. The window says so, and its button does
// not wait for an end that never comes.
func TestAFailureOfTheIndexEndsTheRefresh(t *testing.T) {
	d := openDesk(t, t.TempDir())
	onMain(func() { d.gate.Arrive(&pages.Screen{Refreshing: true, Refresh: func() {}}) })
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	d.watch(t.Context(), filepath.Join(file, "no folder"), t.TempDir())
	eventually(t, "the failure", func() bool { return d.failure.Peek() != "" })
	onMain(func() {
		if v := d.gate.View.Peek(); v.Refreshing || v.Refresh != nil {
			t.Error("the window goes on refreshing")
		}
	})
}
