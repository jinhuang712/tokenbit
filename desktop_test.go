package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/index"
	"github.com/jinhuang712/tokenbit/internal/meter"
)

type desktopRun struct {
	ctx      context.Context
	dir      string
	frames   chan *screen
	navigate chan selection
}

func startDesktop(t *testing.T, roots []index.Root) desktopRun {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	run := desktopRun{ctx: ctx, dir: t.TempDir(), frames: make(chan *screen), navigate: make(chan selection, 1)}
	done := make(chan error, 1)
	go func() {
		defer close(done)
		defer close(run.frames)
		done <- runDesktop(ctx, run.dir, roots, desktopChannels{
			navigate: run.navigate,
			show: func(v *screen) {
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
func (run desktopRun) until(t *testing.T, what string, ok func(*screen) bool) *screen {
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
	run.navigate <- selection{Page: "config"}
	v := run.until(t, "the page", func(v *screen) bool { return v.Select.Page == "config" && len(v.Profiles) == 1 })
	if v.Settings.Notices() != (meter.Notices{RunOut: true, Credits: true}) {
		t.Fatal(v.Settings)
	}
	v.saveNotices(func(n *meter.Notices) { n.RunOut = false })
	v = run.until(t, "the notice", func(v *screen) bool { return !v.Settings.Notices().RunOut })
	if !v.Settings.Notices().Credits {
		t.Fatal("the other notice changed too")
	}
	if len(quotaSwitches(v)) != 0 {
		t.Fatal("a folder without usage is not a subscription", v.Found)
	}
	if err := meter.SaveBilling(run.dir, "claude", "", 15, nil); err != nil {
		t.Fatal(err)
	}
	claude := func(v *screen) quotaSwitch { return switchOf(v, "claude") }
	v = run.until(t, "the subscription that was recorded", func(v *screen) bool { return claude(v).sub != "" })
	if len(claude(v).on) != 0 {
		t.Fatal("finding a subscription switched its check on")
	}
	if !slices.Equal(v.Fresh, []string{"claude"}) {
		t.Fatal("a new subscription has no mark", v.Fresh)
	}
	run.navigate <- selection{}
	run.until(t, "the overview without a mark", func(v *screen) bool { return v.Select.Page == "" && len(v.Fresh) == 0 })
	run.navigate <- selection{Page: "config"}
	v = run.until(t, "the page again", func(v *screen) bool { return v.Select.Page == "config" })
	if len(v.Fresh) != 0 {
		t.Fatal("a subscription is new only once", v.Fresh)
	}
	for _, action := range claude(v).actions() {
		v.quotaAction(action)
	}
	v = run.until(t, "the query", func(v *screen) bool { return len(claude(v).on) == 1 && claude(v).on[0].Code == "relay_missing" })
	for _, action := range claude(v).actions() {
		v.quotaAction(action)
	}
	v = run.until(t, "the end of the query", func(v *screen) bool { return len(claude(v).on) == 0 })
	if err := os.WriteFile(filepath.Join(run.dir, meter.PreferencesFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	v.saveNotices(func(n *meter.Notices) { n.RunOut = true })
	run.until(t, "the failure", func(v *screen) bool { return v.Broken != "" && !v.Settings.Notices().RunOut })
}

func TestClaudeHistoryArrivesByItself(t *testing.T) {
	root := t.TempDir()
	data := fmt.Sprintf(`{"version":2,"samples":[{"t":%d,"org":"00000000-0000-4444-8888-222222222222","u":{"fh":20}}]}`, time.Now().UnixMilli())
	if err := os.WriteFile(filepath.Join(root, "plan-usage-history.json"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	run := startDesktop(t, []index.Root{{Client: "claude-desktop", Path: root}})
	run.until(t, "the reading", func(v *screen) bool {
		return slices.ContainsFunc(v.Windows, func(a allowance) bool { return a.Remaining != nil && *a.Remaining == 80 && !a.Stale })
	})
}

func TestGoingToAnotherPageEndsTheQuery(t *testing.T) {
	navigate := make(chan selection, 1)
	page := "slow"
	var ran []string
	untilSettled(t.Context(), navigate, func(ctx context.Context) {
		ran = append(ran, page)
		if page == "slow" {
			navigate <- selection{Page: "report"}
			<-ctx.Done() // it only ends when it is told to
		}
	}, func(sel selection) { page = sel.Page })
	if len(ran) != 2 || ran[1] != "report" {
		t.Fatal(ran)
	}
}

func TestRefreshPauseGrowsWithTheQuery(t *testing.T) {
	for _, tc := range []struct {
		command     string
		query, want time.Duration
	}{
		{"report", 30 * time.Millisecond, desktopFastCooldown},
		{"report", 340 * time.Millisecond, 3060 * time.Millisecond},
		{"economics", 100 * time.Millisecond, desktopSlowCooldown},
		{"economics", time.Second, 9 * time.Second},
		{"windows", 12 * time.Millisecond, desktopHiddenCooldown},
	} {
		if got := refreshPause(tc.command, tc.query); got != tc.want {
			t.Errorf("%s after %v waits %v", tc.command, tc.query, got)
		}
	}
}
