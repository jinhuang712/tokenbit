package main

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The column of a quota window is this wide in the smallest window, without
// the space between two of them, and in one of the usual size.
const (
	quotaCellLeast = (desktopMinWidth-pnSideWidth-2*pnPageSide-pnLeadWidth)/pnQuotaCells - pnQuotaApart
	quotaCellUsual = (desktopWindowWidth-pnSideWidth-2*pnPageSide-pnLeadWidth)/pnQuotaCells - pnQuotaApart
)

func TestTheTimeOfAWindowStaysInItsColumn(t *testing.T) {
	now := time.Date(2026, 12, 22, 13, 0, 0, 0, time.Local)
	was := inEnglish.Load()
	t.Cleanup(func() { inEnglish.Store(was) })
	for _, en := range []bool{false, true} {
		inEnglish.Store(en)
		for _, in := range []time.Duration{119 * time.Minute, 9*time.Hour + 48*time.Minute, 25*time.Hour + 40*time.Minute, 100*time.Hour + 48*time.Minute} {
			for _, a := range []allowance{{Reset: now.Add(in)}, {Risk: true, Exhaust: now.Add(in), Reset: now.Add(200 * time.Hour)}} {
				if _, texts, end := windowWhenIn(t, quotaCellLeast, a, now); end > quotaCellLeast || texts[0] == "" {
					t.Errorf("%q ends at %.0f of %d", texts, end, quotaCellLeast)
				}
				if all, texts, _ := windowWhenIn(t, quotaCellUsual, a, now); len(texts) != len(all) {
					t.Errorf("%q leaves words out where there is room: %q", texts, all)
				}
			}
		}
	}
}

// windowWhenIn draws the time in a column and returns its texts, those that
// are in sight, and where the last of these ends.
func windowWhenIn(t *testing.T, width float32, a allowance, now time.Time) (all, seen []string, end float32) {
	t.Helper()
	tt := ui.NewTesterWith(func() {
		ui.Column().Style(s.Width(width)).Children(func() { pnWindowWhen(a, now) })
	}, 400, 60, ui.TesterOptions{Now: now})
	defer tt.Close()
	for _, text := range tt.AccessAll() {
		if text.Role != ui.RoleText {
			continue
		}
		all = append(all, text.Name)
		if text.Bounds.Y < pnWhenLine {
			seen = append(seen, text.Name)
			end = max(end, text.Bounds.X+text.Bounds.W)
		}
	}
	return all, seen, end
}
