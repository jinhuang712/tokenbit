package desktop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/pages"
)

type testRun struct {
	ctx      context.Context
	dir      string
	frames   chan *pages.Screen
	navigate chan pages.Selection
}

func startDesktop(t *testing.T, roots []index.Root) testRun {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	run := testRun{ctx: ctx, dir: t.TempDir(), frames: make(chan *pages.Screen), navigate: make(chan pages.Selection, 1)}
	done := make(chan error, 1)
	go func() {
		defer close(done)
		defer close(run.frames)
		done <- follow(ctx, run.dir, roots, channels{
			navigate: run.navigate,
			show: func(v *pages.Screen) {
				select {
				case run.frames <- v:
				case <-ctx.Done():
				}
			},
		})
	}()
	t.Cleanup(func() {
		cancel()
		for err := range done {
			_ = err
		}
	})
	return run
}

// until waits for a screen that is as it should be.
func (run testRun) until(t *testing.T, what string, ok func(*pages.Screen) bool) *pages.Screen {
	t.Helper()
	for {
		select {
		case v := <-run.frames:
			if v == nil {
				t.Fatal("desktop stopped unexpectedly")
			}
			if ok(v) {
				return v
			}
		case <-run.ctx.Done():
			t.Fatal("never came: " + what)
		}
	}
}

func TestConfigurationTakesEffect(t *testing.T) {
	// The relay of Claude Code is a local file, so nothing goes online.
	run := startDesktop(t, []index.Root{{Client: "claude", Path: t.TempDir()}})
	run.navigate <- pages.Selection{Page: "config"}
	v := run.until(t, "the page", func(v *pages.Screen) bool { return v.Select.Page == "config" && len(v.Profiles) == 1 })
	if v.Settings.Notices() != (meter.Notices{RunOut: true, Credits: true}) {
		t.Fatal(v.Settings)
	}
	v.SaveNotices(func(n *meter.Notices) { n.RunOut = false })
	v = run.until(t, "the notice", func(v *pages.Screen) bool { return !v.Settings.Notices().RunOut })
	if !v.Settings.Notices().Credits {
		t.Fatal("the other notice changed too")
	}
	if len(pages.QuotaSwitches(v)) != 0 {
		t.Fatal("a folder without usage is not a subscription", v.Found)
	}
	if err := meter.SaveBilling(run.dir, "claude", "", 15, nil); err != nil {
		t.Fatal(err)
	}
	claude := func(v *pages.Screen) pages.QuotaSwitch {
		for _, one := range pages.QuotaSwitches(v) {
			if one.Sub == "claude" {
				return one
			}
		}
		return pages.QuotaSwitch{}
	}
	v = run.until(t, "the subscription that was recorded", func(v *pages.Screen) bool { return claude(v).Sub != "" })
	if len(claude(v).On) != 0 {
		t.Fatal("finding a subscription switched its check on")
	}
	if !slices.Equal(v.Fresh, []string{"claude"}) {
		t.Fatal("a new subscription has no mark", v.Fresh)
	}
	run.navigate <- pages.Selection{}
	run.until(t, "the overview without a mark", func(v *pages.Screen) bool { return v.Select.Page == "" && len(v.Fresh) == 0 })
	run.navigate <- pages.Selection{Page: "config"}
	v = run.until(t, "the page again", func(v *pages.Screen) bool { return v.Select.Page == "config" })
	if len(v.Fresh) != 0 {
		t.Fatal("a subscription is new only once", v.Fresh)
	}
	for _, action := range claude(v).Actions() {
		v.QuotaAction(action)
	}
	v = run.until(t, "the query", func(v *pages.Screen) bool { return len(claude(v).On) == 1 && claude(v).On[0].Code == "relay_missing" })
	for _, action := range claude(v).Actions() {
		v.QuotaAction(action)
	}
	v = run.until(t, "the end of the query", func(v *pages.Screen) bool { return len(claude(v).On) == 0 })
	if err := os.WriteFile(filepath.Join(run.dir, meter.PreferencesFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	v.SaveNotices(func(n *meter.Notices) { n.RunOut = true })
	run.until(t, "the failure", func(v *pages.Screen) bool { return v.Broken != "" && !v.Settings.Notices().RunOut })
}

func TestClaudeHistoryArrivesByItself(t *testing.T) {
	root := t.TempDir()
	data := fmt.Sprintf(`{"version":2,"samples":[{"t":%d,"org":"00000000-0000-4444-8888-222222222222","u":{"fh":20}}]}`, time.Now().UnixMilli())
	if err := os.WriteFile(filepath.Join(root, "plan-usage-history.json"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	run := startDesktop(t, []index.Root{{Client: "claude-desktop", Path: root}})
	run.until(t, "the reading", func(v *pages.Screen) bool {
		return slices.ContainsFunc(v.Windows, func(a pages.Allowance) bool { return a.Remaining != nil && *a.Remaining == 80 && !a.Stale })
	})
}

func TestGoingToAnotherPageEndsTheQuery(t *testing.T) {
	navigate := make(chan pages.Selection, 1)
	page := "slow"
	var ran []string
	untilSettled(t.Context(), navigate, func(ctx context.Context) {
		ran = append(ran, page)
		if page == "slow" {
			navigate <- pages.Selection{Page: "report"}
			<-ctx.Done() // it only ends when it is told to
		}
	}, func(sel pages.Selection) { page = sel.Page })
	if len(ran) != 2 || ran[1] != "report" {
		t.Fatal(ran)
	}
}

func TestRefreshPauseGrowsWithTheQuery(t *testing.T) {
	for _, tc := range []struct {
		command     string
		query, want time.Duration
	}{
		{"report", 30 * time.Millisecond, fastCooldown},
		{"report", 340 * time.Millisecond, 3060 * time.Millisecond},
		{"economics", 100 * time.Millisecond, slowCooldown},
		{"economics", time.Second, 9 * time.Second},
		{"windows", 12 * time.Millisecond, hiddenCooldown},
	} {
		if got := refreshPause(tc.command, tc.query); got != tc.want {
			t.Errorf("%s after %v waits %v", tc.command, tc.query, got)
		}
	}
}
