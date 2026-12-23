package desktop

import (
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
