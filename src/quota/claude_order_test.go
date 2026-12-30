package quota

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

const day = 24 * time.Hour

func (h claudeHome) ago(d time.Duration) time.Time { return h.now.Add(-d) }

// While subagents of the new login work, its counter rises with no new answer.
// It is still the login that was heard of last.
func TestACounterThatRisesKeepsItsAnswer(t *testing.T) {
	h, dir := newClaudeHome(t), t.TempDir()
	old := claudeRedraw{terminal: "old", answered: 20 * time.Minute, drawn: 20 * time.Minute,
		limits: map[string]any{"five_hour": h.window(80, 3*time.Hour), "seven_day": h.window(70, 6*day)}}
	h.redraws(dir, old)
	h.login("another")
	for _, one := range []struct {
		drawn time.Duration
		used  float64
	}{{15 * time.Minute, 10}, {5 * time.Minute, 11}} {
		h.redraws(dir, claudeRedraw{terminal: "new", answered: 15 * time.Minute, drawn: one.drawn, limits: map[string]any{"seven_day": h.window(one.used, 2*day)}})
	}
	old.drawn = 0
	h.redraws(dir, old)

	got := storedClaudeCapture(t, dir, testClaudeSource)
	if got.FiveHour != nil || *got.SevenDay.Used != 11 || !got.SevenDay.Captured.Equal(h.ago(5*time.Minute)) || !got.SevenDay.AnsweredAt.Equal(h.ago(15*time.Minute)) {
		t.Errorf("the old terminal adds to the new login: %+v %+v", got.FiveHour, got.SevenDay)
	}
	if all := readClaudeQuota(dir, testClaudeSource, h.projects(), "", h.now).Samples; len(all) != 1 || *all[0].Used != 11 || all[0].Account != "org-"+meter.Hash("another") {
		t.Errorf("%+v", all)
	}
}

// Two terminals of one login work side by side. The one whose answer is older
// can still be the one whose subagents move the counter.
func TestAnOlderAnswerCanShowTheHigherCounter(t *testing.T) {
	h, dir := newClaudeHome(t), t.TempDir()
	for _, one := range []struct {
		terminal        string
		answered, drawn time.Duration
		five, week      float64
		off             time.Duration // of the end of the week, as far as one window may be
	}{
		{"zero", 20 * time.Minute, 20 * time.Minute, 40, 58, 0},
		{"one", 15 * time.Minute, 15 * time.Minute, 42, 60, 0},
		{"zero", 20 * time.Minute, 10 * time.Minute, 45, 61, 0},
		{"zero", 20 * time.Minute, 5 * time.Minute, 47, 61, time.Second},
		{"zero", 20 * time.Minute, 0, 50, 62, 0},
	} {
		h.redraws(dir, claudeRedraw{one.terminal, one.answered, one.drawn, map[string]any{"five_hour": h.window(one.five, 3*time.Hour), "seven_day": h.window(one.week, 2*day+one.off)}})
		got, answered := storedClaudeCapture(t, dir, testClaudeSource), h.ago(min(one.answered, 15*time.Minute))
		if one.drawn == 20*time.Minute {
			answered = h.ago(one.answered)
		}
		if *got.FiveHour.Used != one.five || *got.SevenDay.Used != one.week || !got.FiveHour.Captured.Equal(h.ago(one.drawn)) || !got.FiveHour.AnsweredAt.Equal(answered) {
			t.Fatalf("%s, drawn %s ago: %+v %+v", one.terminal, one.drawn, got.FiveHour, got.SevenDay)
		}
	}
	if got := ReadClaude(dir, testClaudeSource, h.now.Add(meter.WindowTTL)).Samples; len(got) != 2 {
		t.Errorf("the counters are not fresh: %+v", got)
	}
}

// An answer whose lower counter is refused was heard under the login all the
// same. After a change of login its terminal tells nothing new.
func TestARefusedAnswerIsNoNewsLater(t *testing.T) {
	h, dir := newClaudeHome(t), t.TempDir()
	week := func(used float64) map[string]any { return map[string]any{"seven_day": h.window(used, 2*day)} }
	h.redraws(dir, claudeRedraw{"ahead", 20 * time.Minute, 20 * time.Minute, week(50)})
	behind := claudeRedraw{"behind", 15 * time.Minute, 15 * time.Minute, week(49)}
	h.redraws(dir, behind)
	if got := h.week(dir); *got.Used != 50 || !got.Captured.Equal(h.ago(20*time.Minute)) || !got.AnsweredAt.Equal(h.ago(15*time.Minute)) {
		t.Fatalf("the lower counter: %+v", got)
	}
	h.login("another")
	behind.drawn = 0
	h.redraws(dir, behind)
	if got := storedClaudeCapture(t, dir, testClaudeSource); got.Organization != testOrganizationAccount() || *got.SevenDay.Used != 50 {
		t.Errorf("it speaks for the new login: %+v", got)
	}
}

// Two logins that began within one hour share the end of their five hours. The
// week tells them apart, so the higher counter of one is no news of the other.
func TestLoginsThatShareOneResetStayApart(t *testing.T) {
	h, dir := newClaudeHome(t), t.TempDir()
	old := claudeRedraw{"old", 10 * time.Minute, 10 * time.Minute, map[string]any{"five_hour": h.window(80, 3*time.Hour), "seven_day": h.window(70, 6*day)}}
	h.redraws(dir, old)
	h.login("another")
	h.redraws(dir, claudeRedraw{"new", 5 * time.Minute, 5 * time.Minute, map[string]any{"five_hour": h.window(5, 3*time.Hour), "seven_day": h.window(10, 2*day)}})
	old.drawn = 0
	h.redraws(dir, old)
	if got := storedClaudeCapture(t, dir, testClaudeSource); *got.FiveHour.Used != 5 || *got.SevenDay.Used != 10 {
		t.Errorf("%+v %+v", got.FiveHour, got.SevenDay)
	}
}

// Without a week to go by, the time that the new login took over tells. Its own
// terminals answered after that, so each of them can still raise the counter.
func TestLoginsThatShareTheirOnlyResetStayApart(t *testing.T) {
	h, dir := newClaudeHome(t), t.TempDir()
	five := func(used float64) map[string]any { return map[string]any{"five_hour": h.window(used, 3*time.Hour)} }
	old := claudeRedraw{"old", 30 * time.Minute, 30 * time.Minute, map[string]any{"five_hour": h.window(80, 3*time.Hour), "seven_day": h.window(70, 6*day)}}
	h.redraws(dir, old)
	h.login("another")
	for _, one := range []struct {
		terminal        string
		answered, drawn time.Duration
		used            float64
	}{
		{"new", 20 * time.Minute, 20 * time.Minute, 5},
		{"beside", 15 * time.Minute, 15 * time.Minute, 6},
		{"new", 20 * time.Minute, 5 * time.Minute, 8},
	} {
		h.redraws(dir, claudeRedraw{one.terminal, one.answered, one.drawn, five(one.used)})
		old.drawn = one.drawn - time.Minute
		h.redraws(dir, old)
		got := storedClaudeCapture(t, dir, testClaudeSource)
		if *got.FiveHour.Used != one.used || !got.FiveHour.Captured.Equal(h.ago(one.drawn)) || got.SevenDay != nil || !got.SwitchedAt.Equal(h.ago(20*time.Minute)) {
			t.Fatalf("%v%% of %s, then the old terminal: %+v %+v", one.used, one.terminal, got, got.FiveHour)
		}
	}
	h.passes(dir, testClaudeSource, 0, five(9))
	if got := storedClaudeCapture(t, dir, testClaudeSource).FiveHour; *got.Used != 9 || !got.Captured.Equal(h.now) {
		t.Errorf("a counter that rises without any answer: %+v", got)
	}
}

// A login that took over without an answer did so when its status line was
// drawn. An answer from before that is of the earlier login.
func TestALoginCanTakeOverWithoutAnAnswer(t *testing.T) {
	for terminal, tc := range map[string]struct {
		answered time.Duration
		used     float64
	}{"old": {7 * time.Minute, 5}, "new": {5 * time.Minute, 90}} {
		h, dir := newClaudeHome(t), t.TempDir()
		five := func(used float64) map[string]any { return map[string]any{"five_hour": h.window(used, 2*time.Hour)} }
		h.passes(dir, testClaudeSource, 10*time.Minute, map[string]any{"five_hour": h.window(80, 3*time.Hour)})
		h.login("another")
		h.passes(dir, testClaudeSource, 5*time.Minute, five(5))
		h.redraws(dir, claudeRedraw{terminal, tc.answered, 0, five(90)})
		if got := storedClaudeCapture(t, dir, testClaudeSource); *got.FiveHour.Used != tc.used || !got.SwitchedAt.Equal(h.ago(5*time.Minute)) {
			t.Errorf("%s: %+v %+v", terminal, got, got.FiveHour)
		}
	}
}

// A redraw that names no answer fills no window, if its other one shows that it
// is of another login.
func TestAForeignRedrawFillsNoWindow(t *testing.T) {
	for _, tc := range []struct {
		name     string
		before   time.Duration // left of the five hours on record, zero for none
		answered bool
		week     time.Duration // left of the week, two days on record
		filled   bool
	}{
		{"no window on record", 0, false, 6 * day, false},
		{"a window that ended", -time.Minute, false, 6 * day, false},
		{"the same week", 0, false, 2 * day, true},
		{"the same week, a window that ended", -time.Minute, false, 2 * day, true},
		{"another week, by a later answer", 0, true, 6 * day, true},
	} {
		h, dir := newClaudeHome(t), t.TempDir()
		limits := map[string]any{"seven_day": h.window(10, 2*day)}
		if tc.before != 0 {
			limits["five_hour"] = h.window(5, tc.before)
		}
		h.redraws(dir, claudeRedraw{"new", 5 * time.Minute, 5 * time.Minute, limits})
		limits = map[string]any{"five_hour": h.window(80, 3*time.Hour), "seven_day": h.window(10, tc.week)}
		if tc.answered {
			h.redraws(dir, claudeRedraw{"new", time.Minute, 0, limits})
		} else {
			h.passes(dir, testClaudeSource, 0, limits)
		}
		if got := storedClaudeCapture(t, dir, testClaudeSource); (got.FiveHour != nil) != tc.filled || *got.SevenDay.Used != 10 {
			t.Errorf("%s: %+v %+v", tc.name, got.FiveHour, got.SevenDay)
		}
	}
}

// A writer that read its input first can get its turn last.
func TestALateWriterChangesNothing(t *testing.T) {
	const later, another = -5 * time.Second, "another"
	for _, tc := range []struct {
		name          string
		first, second string        // the logins, in the order of writing
		answered      time.Duration // of both, zero for none
		used          float64       // by the late one, against 40
		left          time.Duration // for the late one, against two days
	}{
		{"of the same login", testOrganization, testOrganization, 0, 41, 2 * day},
		{"of the same login, a later window", testOrganization, testOrganization, 0, 1, 3 * day},
		{"of the earlier login", another, testOrganization, 0, 90, 5 * day},
		{"of the same login, with an answer", testOrganization, testOrganization, time.Minute, 40, 2 * day},
		{"of the earlier login, with an answer", another, testOrganization, time.Minute, 90, 5 * day},
	} {
		h, dir := newClaudeHome(t), t.TempDir()
		draw := func(login string, drawn time.Duration, limits map[string]any) []byte {
			h.login(login)
			if tc.answered == 0 {
				h.passes(dir, testClaudeSource, drawn, limits)
			} else {
				h.redraws(dir, claudeRedraw{"busy", tc.answered, drawn, limits})
			}
			data, err := os.ReadFile(filepath.Join(claudeRelayDir(dir), testClaudeSource.ID()+".json"))
			if err != nil {
				t.Fatal(err)
			}
			return data
		}
		before := draw(tc.first, later, map[string]any{"seven_day": h.window(40, 2*day)})
		after := draw(tc.second, 0, map[string]any{"seven_day": h.window(tc.used, tc.left)})
		if !bytes.Equal(before, after) {
			t.Errorf("a late writer %s: the capture was\n%s\nand is\n%s", tc.name, before, after)
		}
	}
}

// What a late writer adds to a counter is not older than what it adds to. Only
// a clock that was set back leaves a record far ahead, and that one has to go.
func TestHowFarAWriterCanBeLate(t *testing.T) {
	for ahead, kept := range map[time.Duration]bool{5 * time.Second: true, claudeWriterLead: true, claudeWriterLead + time.Second: false} {
		h, dir := newClaudeHome(t), t.TempDir()
		week := func(used float64) map[string]any { return map[string]any{"seven_day": h.window(used, 2*day)} }
		h.redraws(dir, claudeRedraw{"ahead", time.Minute, -ahead, week(40)})
		h.redraws(dir, claudeRedraw{"ahead", time.Minute, -ahead, week(41)}) // rises, so it is as new as its status line
		h.redraws(dir, claudeRedraw{"late", 2 * time.Minute, 0, week(42)})
		want := h.ago(2 * time.Minute)
		if kept {
			want = h.now.Add(ahead)
		}
		if got := h.week(dir); *got.Used != 42 || !got.Captured.Equal(want) {
			t.Errorf("%s ahead: %+v", ahead, got)
		}
	}
}

// Undated readings have no time of an answer on record, not one of year 1.
func TestACaptureNamesItsAnswerOnlyIfThereIsOne(t *testing.T) {
	h, dir := newClaudeHome(t), t.TempDir()
	names := func() bool {
		return bytes.Contains(readRelayFile(t, dir, testClaudeSource), []byte("answered_at"))
	}
	h.relayed(dir, testClaudeSource, 2*time.Minute, 20)
	if names() {
		t.Error("a redraw has an answer")
	}
	if data := readRelayFile(t, dir, testClaudeSource); bytes.Contains(data, []byte("switched_at")) {
		t.Errorf("no login took over: %s", data)
	}
	h.redraws(dir, claudeRedraw{"busy", time.Minute, 0, map[string]any{"seven_day": h.window(21, 2*day)}})
	if got := h.week(dir); !names() || !got.AnsweredAt.Equal(h.ago(time.Minute)) {
		t.Errorf("%+v", got)
	}
	// A time still to come would hold off every answer until then.
	got := storedClaudeCapture(t, dir, testClaudeSource)
	got.SevenDay.AnsweredAt = h.now.Add(time.Hour)
	if all := got.samples(testClaudeSource, h.now); len(all) != 0 {
		t.Errorf("an answer still to come: %+v", all)
	}
}

// A counter that rose is newer than an answer from before that, also for a
// terminal that heard this answer later than the one on record.
func TestAnAnswerFromBeforeARiseMakesNothingOlder(t *testing.T) {
	h, dir := newClaudeHome(t), t.TempDir()
	draw := func(terminal string, answered, drawn time.Duration, limits map[string]any) claudeCapture {
		t.Helper()
		h.redraws(dir, claudeRedraw{terminal, answered, drawn, limits})
		return storedClaudeCapture(t, dir, testClaudeSource)
	}
	both := func(five, week float64) map[string]any {
		return map[string]any{"five_hour": h.window(five, -time.Minute), "seven_day": h.window(week, 2*day)}
	}
	draw("busy", 20*time.Minute, 20*time.Minute, both(90, 45))
	draw("busy", 20*time.Minute, 10*time.Minute, both(95, 50))
	// Its five hours have ended since, and it is no older than itself.
	got := draw("busy", 20*time.Minute, 0, map[string]any{"five_hour": h.window(1, 4*time.Hour), "seven_day": h.window(50, 2*day)})
	if got.FiveHour == nil || *got.FiveHour.Used != 1 {
		t.Errorf("the window that began: %+v", got.FiveHour)
	}
	for _, used := range []float64{50, 49} {
		got = draw("beside", 15*time.Minute, 0, map[string]any{"seven_day": h.window(used, 2*day)})
		if *got.SevenDay.Used != 50 || !got.SevenDay.Captured.Equal(h.ago(10*time.Minute)) || !got.SevenDay.AnsweredAt.Equal(h.ago(15*time.Minute)) {
			t.Errorf("%v%% by an answer from before: %+v", used, got.SevenDay)
		}
	}
}

// The answer that was noted last can be ahead of a late writer too.
func TestALateWriterFindsALaterAnswer(t *testing.T) {
	h, dir := newClaudeHome(t), t.TempDir()
	for _, one := range []struct {
		terminal string
		answered time.Duration
		used     float64
	}{{"ahead", 10 * time.Minute, 50}, {"behind", -5 * time.Second, 49}, {"late", time.Minute, 48}} {
		h.redraws(dir, claudeRedraw{one.terminal, one.answered, min(one.answered, 0), map[string]any{"seven_day": h.window(one.used, 2*day)}})
	}
	if got := h.week(dir); *got.Used != 50 || !got.AnsweredAt.Equal(h.ago(-5*time.Second)) {
		t.Errorf("%+v", got)
	}
}
