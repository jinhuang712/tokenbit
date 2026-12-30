package quota

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// claudeRedraw is a status line that a terminal drew some time ago, with what
// an answer told it. A negative time is still to come.
type claudeRedraw struct {
	terminal        string
	answered, drawn time.Duration
	limits          map[string]any
}

func (h claudeHome) redraws(dir string, one claudeRedraw) {
	h.t.Helper()
	transcript := filepath.Join(h.projects(), "work", one.terminal+".jsonl")
	if err := errors.Join(os.MkdirAll(filepath.Dir(transcript), 0o700), os.WriteFile(transcript, []byte(h.answer(one.answered)), 0o600)); err != nil {
		h.t.Fatal(err)
	}
	h.captures(dir, testClaudeSource, claudePass{transcript, one.drawn, one.limits})
}

// week is the reading of a week that is on record, nil without one.
func (h claudeHome) week(dir string) *claudeReading {
	h.t.Helper()
	return storedClaudeCapture(h.t, dir, testClaudeSource).SevenDay
}

// Whoever logs in to another account leaves terminals open that show the
// numbers of the earlier one, and draw them again at any time.
func TestAnOldTerminalDoesNotSpeakForANewLogin(t *testing.T) {
	const day = 24 * time.Hour
	h, dir := newClaudeHome(t), t.TempDir()
	before := claudeRedraw{terminal: "old", answered: 10 * time.Minute, drawn: 10 * time.Minute, limits: map[string]any{"seven_day": h.window(80, 6*day)}}
	h.redraws(dir, before)
	first := storedClaudeCapture(t, dir, testClaudeSource)

	h.login("another")
	another := "org-" + meter.Hash("another")
	for _, drawn := range []time.Duration{9 * time.Minute, 0, -20 * time.Minute, -3 * time.Hour} {
		before.drawn = drawn
		h.redraws(dir, before)
		if got := storedClaudeCapture(t, dir, testClaudeSource); got.Organization != testOrganizationAccount() || !got.SevenDay.Captured.Equal(first.SevenDay.Captured) {
			t.Fatalf("drawn again, the old terminal speaks for the new login: %+v", got)
		}
		if got := readClaudeQuota(dir, testClaudeSource, h.projects(), "", h.now); got.Code != "relay_stale" || len(got.Samples) != 0 {
			t.Fatalf("the new login has the quota of the old one: %+v", got)
		}
	}

	// The first answer of the new login counts, though its week ends earlier.
	h.redraws(dir, claudeRedraw{terminal: "new", answered: time.Minute, drawn: time.Minute, limits: map[string]any{"seven_day": h.window(10, 2*day)}})
	reads := func(when string) {
		t.Helper()
		got := readClaudeQuota(dir, testClaudeSource, h.projects(), "", h.now).Samples
		if len(got) != 1 || *got[0].Used != 10 || got[0].Account != another || !got[0].AsOf.Equal(h.now.Add(-time.Minute)) {
			t.Fatalf("%s: %+v", when, got)
		}
	}
	reads("the first answer")

	// From now on both name the new login, so only the answers tell them apart.
	before.drawn = 0
	h.redraws(dir, before)
	reads("the old terminal again")
	before.terminal, before.answered = "older", 20*time.Minute
	before.limits = map[string]any{"five_hour": h.window(99, time.Hour), "seven_day": h.window(99, 6*day)}
	h.redraws(dir, before)
	reads("another old terminal, with a window more")
}

// While work goes on, a counter that stays the same is still news.
func TestAnAnswerRenewsAnUnchangedCounter(t *testing.T) {
	h, dir := newClaudeHome(t), t.TempDir()
	week := map[string]any{"seven_day": h.window(32, 48*time.Hour)}
	for _, at := range []time.Duration{time.Hour, 50 * time.Minute, 30 * time.Minute, 5 * time.Minute} {
		h.redraws(dir, claudeRedraw{terminal: "busy", answered: at, drawn: at - time.Second, limits: week})
		if got := h.week(dir); !got.AnsweredAt.Equal(h.now.Add(-at)) || !got.Captured.Equal(got.AnsweredAt) {
			t.Fatalf("an answer %s ago: %+v", at, got)
		}
	}
	if got := ReadClaude(dir, testClaudeSource, h.now).Samples; len(got) != 1 || *got[0].Used != 32 {
		t.Fatalf("the week is not fresh: %+v", got)
	}
	// Then it rests, and a redraw renews nothing.
	h.redraws(dir, claudeRedraw{terminal: "busy", answered: 5 * time.Minute, drawn: -30 * time.Minute, limits: week})
	if got := ReadClaude(dir, testClaudeSource, h.now.Add(30*time.Minute)); got.Code != "relay_stale" {
		t.Fatalf("an idle terminal: %+v", got)
	}
}

func TestTheStatusLineMayBeAheadOfItsTranscript(t *testing.T) {
	h, dir := newClaudeHome(t), t.TempDir()
	// A window that began after the last answer on file is of a later one.
	h.redraws(dir, claudeRedraw{terminal: "busy", answered: 10 * time.Hour, drawn: time.Minute, limits: map[string]any{"five_hour": h.window(1, 4*time.Hour), "seven_day": h.window(30, 48*time.Hour)}})
	if got := storedClaudeCapture(t, dir, testClaudeSource); got.isAnswered() || !got.FiveHour.Captured.Equal(h.now.Add(-time.Minute)) {
		t.Errorf("%+v", got.FiveHour)
	}
	// An answer that failed is none.
	failed := fmt.Sprintf(`{"type":"assistant","isApiErrorMessage":true,"timestamp":%q,"message":{"model":"<synthetic>"}}`, h.now.Format(time.RFC3339))
	transcript := filepath.Join(h.projects(), "work", "failed.jsonl")
	if err := os.WriteFile(transcript, []byte(h.answer(20*time.Minute)+failed+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	h.captures(other, testClaudeSource, claudePass{transcript, 0, map[string]any{"seven_day": h.window(30, 48*time.Hour)}})
	if got := ReadClaude(other, testClaudeSource, h.now); got.Code != "relay_stale" {
		t.Errorf("a request that failed makes a reading fresh: %+v", got)
	}
}

// claudeNumbers are of an answer, or of a redraw that names none.
type claudeNumbers struct {
	dated bool
	ago   time.Duration
	used  float64
	left  time.Duration
}

// What becomes of the reading on record: it is kept, gives way to the next one,
// or to the counter of the next one as of now, or it is gone with its window.
// One that is kept can still have the later answer noted down with it.
const kept, noted, taken, risen, gone = "kept", "noted", "taken", "risen", "gone"

type claudeFollowing struct {
	name           string
	previous, next claudeNumbers
	same, switched string // under the same login, and under another one
}

func TestWhichAnswerFollows(t *testing.T) {
	const answer, redraw, m, h = true, false, time.Minute, time.Hour
	checkFollowing(t, []claudeFollowing{
		{"an earlier answer", claudeNumbers{answer, 5 * m, 10, 2 * h}, claudeNumbers{answer, 6 * m, 90, 4 * h}, kept, kept},
		{"an earlier answer, higher", claudeNumbers{answer, 5 * m, 80, 4 * h}, claudeNumbers{answer, 6 * m, 90, 4 * h}, risen, kept},
		{"the same answer", claudeNumbers{answer, 5 * m, 80, 4 * h}, claudeNumbers{answer, 5 * m, 80, 4 * h}, kept, kept},
		{"the same answer, lower", claudeNumbers{answer, 5 * m, 80, 4 * h}, claudeNumbers{answer, 5 * m, 70, 4 * h}, kept, kept},
		{"the same answer, higher", claudeNumbers{answer, 5 * m, 80, 4 * h}, claudeNumbers{answer, 5 * m, 81, 4 * h}, risen, kept},
		{"the same answer, a later window", claudeNumbers{answer, 5 * m, 80, 3 * h}, claudeNumbers{answer, 5 * m, 1, 4 * h}, risen, kept},
		{"the same answer, an earlier window", claudeNumbers{answer, 5 * m, 80, 4 * h}, claudeNumbers{answer, 5 * m, 90, 3 * h}, kept, kept},
		{"a later answer", claudeNumbers{answer, 5 * m, 80, 4 * h}, claudeNumbers{answer, m, 81, 4 * h}, taken, taken},
		{"a later answer, unchanged", claudeNumbers{answer, 5 * m, 80, 4 * h}, claudeNumbers{answer, m, 80, 4 * h}, taken, taken},
		{"a later answer, lower", claudeNumbers{answer, 5 * m, 80, 4 * h}, claudeNumbers{answer, m, 70, 4 * h}, noted, taken},
		{"a later answer, lower, at the end of a life", claudeNumbers{answer, 15 * m, 80, 4 * h}, claudeNumbers{answer, m, 70, 4 * h}, noted, taken},
		{"a later answer, lower, after a life", claudeNumbers{answer, 15*m + time.Second, 80, 4 * h}, claudeNumbers{answer, m, 70, 4 * h}, taken, taken},
		{"a later answer, an earlier window", claudeNumbers{answer, 5 * m, 80, 4 * h}, claudeNumbers{answer, m, 10, 2 * h}, taken, taken},
		{"an answer once the window ended", claudeNumbers{answer, 5 * m, 80, 0}, claudeNumbers{answer, m, 1, 4 * h}, taken, taken},
		{"the same answer once the window ended", claudeNumbers{answer, 5 * m, 80, 0}, claudeNumbers{answer, 5 * m, 1, 4 * h}, taken, kept},
		{"an earlier answer once the window ended", claudeNumbers{answer, m, 80, 0}, claudeNumbers{answer, 5 * m, 90, 4 * h}, gone, kept},
		{"an earlier answer once a redraw ended", claudeNumbers{redraw, m, 80, 0}, claudeNumbers{answer, 5 * m, 90, 4 * h}, gone, kept},
	})
}

func TestWhichReadingFollowsWithoutAnAnswer(t *testing.T) {
	const answer, redraw, m, h = true, false, time.Minute, time.Hour
	checkFollowing(t, []claudeFollowing{
		{"an answer after a redraw", claudeNumbers{redraw, 5 * m, 80, 4 * h}, claudeNumbers{answer, m, 10, 4 * h}, taken, taken},
		{"an answer as old as a redraw", claudeNumbers{redraw, 5 * m, 80, 4 * h}, claudeNumbers{answer, 5 * m, 10, 3 * h}, kept, kept},
		{"an answer before a redraw, higher", claudeNumbers{redraw, 5 * m, 80, 4 * h}, claudeNumbers{answer, 6 * m, 90, 4 * h}, risen, kept},
		{"an answer before a redraw, lower", claudeNumbers{redraw, 5 * m, 80, 4 * h}, claudeNumbers{answer, 6 * m, 70, 4 * h}, kept, kept},
		{"an answer before a redraw, unchanged", claudeNumbers{redraw, 5 * m, 80, 4 * h}, claudeNumbers{answer, 6 * m, 80, 4 * h}, kept, kept},
		{"an answer before a redraw, another window", claudeNumbers{redraw, 5 * m, 80, 4 * h}, claudeNumbers{answer, 6 * m, 90, 3 * h}, kept, kept},
		{"a redraw after an answer", claudeNumbers{answer, 5 * m, 80, 4 * h}, claudeNumbers{redraw, 0, 80, 4 * h}, kept, kept},
		{"a redraw after an answer, higher", claudeNumbers{answer, 5 * m, 80, 4 * h}, claudeNumbers{redraw, 0, 81, 4 * h}, risen, kept},
		{"a redraw after an answer, a later window", claudeNumbers{answer, 20 * m, 80, 3 * h}, claudeNumbers{redraw, 0, 90, 4 * h}, kept, kept},
		{"a redraw after an answer, an earlier window", claudeNumbers{answer, 20 * m, 80, 4 * h}, claudeNumbers{redraw, 0, 90, 3 * h}, kept, kept},
		{"a redraw once the answer's window ended", claudeNumbers{answer, 20 * m, 80, 0}, claudeNumbers{redraw, 0, 1, 4 * h}, taken, taken},
		{"a redraw, lower", claudeNumbers{redraw, 20 * m, 80, 4 * h}, claudeNumbers{redraw, 0, 70, 4 * h}, kept, kept},
		{"a redraw, higher", claudeNumbers{redraw, 5 * m, 80, 4 * h}, claudeNumbers{redraw, 0, 81, 4 * h}, taken, taken},
		{"a redraw, a later window", claudeNumbers{redraw, 5 * m, 80, 3 * h}, claudeNumbers{redraw, 0, 1, 4 * h}, taken, taken},
		{"a redraw, an earlier window", claudeNumbers{redraw, 20 * m, 80, 4 * h}, claudeNumbers{redraw, 0, 1, 3 * h}, kept, taken},
		{"a late redraw, higher", claudeNumbers{redraw, m, 80, 4 * h}, claudeNumbers{redraw, 2 * m, 81, 4 * h}, kept, kept},
		{"a late redraw, a later window", claudeNumbers{redraw, m, 80, 3 * h}, claudeNumbers{redraw, 2 * m, 1, 4 * h}, kept, kept},
		{"a late redraw after an answer, higher", claudeNumbers{answer, m, 80, 4 * h}, claudeNumbers{redraw, 2 * m, 81, 4 * h}, kept, kept},
		{"a late redraw once the window ended", claudeNumbers{redraw, m, 80, 0}, claudeNumbers{redraw, 2 * m, 1, 4 * h}, gone, kept},
	})
}

func checkFollowing(t *testing.T, all []claudeFollowing) {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	for _, tc := range all {
		capture := func(r claudeNumbers, organization string) claudeCapture {
			one := &claudeReading{Used: &r.used, Reset: now.Add(r.left).Unix(), Captured: now.Add(-r.ago)}
			if r.dated {
				one.AnsweredAt = one.Captured
			}
			return claudeCapture{Organization: organization, FiveHour: one}
		}
		for organization, want := range map[string]string{"org-a": tc.same, "org-b": tc.switched} {
			previous, next := capture(tc.previous, "org-a"), capture(tc.next, organization)
			merged, got := next.after(previous, now), ""
			switch one := merged.FiveHour; {
			case one == nil:
				got = gone
			case one == previous.FiveHour:
				got = kept
			case one == next.FiveHour:
				got = taken
			case !one.AnsweredAt.Equal(laterOf(previous.FiveHour.AnsweredAt, next.FiveHour.AnsweredAt)):
				got = "undated"
			case one.Captured.Equal(now) && one.claudeUsage == next.FiveHour.claudeUsage:
				got = risen
			case one.Captured.Equal(previous.FiveHour.Captured) && one.claudeUsage == previous.FiveHour.claudeUsage:
				got = noted
			}
			if got != want {
				t.Errorf("%s, then under %s: %q, want %q", tc.name, organization, got, want)
			}
			if owner := map[bool]string{true: organization, false: "org-a"}[got == taken]; merged.Organization != owner {
				t.Errorf("%s, then under %s: names %q", tc.name, organization, merged.Organization)
			}
		}
	}
}

// While subagents work, the counter goes up under an answer that stays the
// same. It is fresh for as long as it does.
func TestACounterRisesWithoutAnAnswer(t *testing.T) {
	h, dir := newClaudeHome(t), t.TempDir()
	answered := h.now.Add(-50 * time.Minute)
	draw := func(ago time.Duration, five float64) *claudeReading {
		t.Helper()
		h.redraws(dir, claudeRedraw{terminal: "busy", answered: 50 * time.Minute, drawn: ago, limits: map[string]any{"five_hour": h.window(five, 3*time.Hour)}})
		return storedClaudeCapture(t, dir, testClaudeSource).FiveHour
	}
	if got := draw(50*time.Minute, 40); !got.Captured.Equal(answered) {
		t.Fatalf("the answer: %+v", got)
	}
	for _, one := range []struct {
		ago  time.Duration
		used float64
	}{{40 * time.Minute, 41}, {20 * time.Minute, 43}, {time.Minute, 47}} {
		if got := draw(one.ago, one.used); *got.Used != one.used || !got.AnsweredAt.Equal(answered) || !got.Captured.Equal(h.now.Add(-one.ago)) {
			t.Fatalf("%v%% drawn %s ago: %+v", one.used, one.ago, got)
		}
	}
	if got := ReadClaude(dir, testClaudeSource, h.now).Samples; len(got) != 1 || *got[0].Used != 47 {
		t.Fatalf("subagents at work: %+v", got)
	}
	for _, used := range []float64{47, 46} { // and once they are done
		if got := draw(-20*time.Minute, used); *got.Used != 47 || !got.Captured.Equal(h.now.Add(-time.Minute)) {
			t.Fatalf("%v%% again: %+v", used, got)
		}
	}
	if got := ReadClaude(dir, testClaudeSource, h.now.Add(20*time.Minute)); got.Code != "relay_stale" {
		t.Fatalf("at rest: %+v", got)
	}
}

// When all windows on record have ended, an older answer leaves them there, so
// that the relay is old and not broken.
func TestAnEndedCaptureIsNotEmptied(t *testing.T) {
	h, dir := newClaudeHome(t), t.TempDir()
	h.redraws(dir, claudeRedraw{terminal: "new", answered: 10 * time.Minute, drawn: 10 * time.Minute, limits: map[string]any{"five_hour": h.window(90, -time.Minute)}})
	before := readRelayFile(t, dir, testClaudeSource)
	h.redraws(dir, claudeRedraw{terminal: "old", answered: 20 * time.Minute, limits: map[string]any{"five_hour": h.window(50, 2*time.Hour)}})
	if after := readRelayFile(t, dir, testClaudeSource); !bytes.Equal(before, after) {
		t.Errorf("the capture was\n%s\nand is\n%s", before, after)
	}
	if got := ReadClaude(dir, testClaudeSource, h.now); got.Code != "relay_stale" {
		t.Errorf("%+v", got)
	}
}

// A capture of one login is taken whole or not at all by another one.
func TestTwoLoginsNeverShareACapture(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	reading := func(ago time.Duration, used float64, left time.Duration) *claudeReading {
		return &claudeReading{Used: &used, Reset: now.Add(left).Unix(), Captured: now.Add(-ago), AnsweredAt: now.Add(-ago)}
	}
	// Its week was read before its five hours, since a session beside it was behind.
	first := claudeCapture{Organization: "org-a", FiveHour: reading(2*time.Minute, 50, 4*time.Hour), SevenDay: reading(8*time.Minute, 80, 48*time.Hour)}
	between := claudeCapture{Organization: "org-b", FiveHour: reading(5*time.Minute, 40, 4*time.Hour), SevenDay: reading(5*time.Minute, 79, 48*time.Hour)}
	if got := between.after(first, now); got != first {
		t.Errorf("a redraw between two answers: %+v", got)
	}
	redrawn := claudeCapture{Organization: "org-b", SevenDay: reading(0, 1, 24*time.Hour)}
	redrawn.SevenDay.AnsweredAt = time.Time{}
	alone := claudeCapture{Organization: "org-a", FiveHour: first.FiveHour}
	if got := redrawn.after(alone, now); got != alone {
		t.Errorf("a redraw of a window that is not on record: %+v", got)
	}
	level := claudeCapture{Organization: "org-b", FiveHour: reading(2*time.Minute, 1, time.Hour), SevenDay: reading(2*time.Minute, 1, 24*time.Hour)}
	if got := level.after(first, now); got != first {
		t.Errorf("an answer as old as the newest on record: %+v", got)
	}
	later := claudeCapture{Organization: "org-b", FiveHour: reading(time.Minute, 1, 4*time.Hour)}
	want := later
	want.SwitchedAt = later.FiveHour.AnsweredAt
	if got := later.after(first, now); got != want {
		t.Errorf("an answer that tells of one window: %+v", got)
	}
}

// An old answer names the login of the day that it is drawn again, not its own.
func TestARedrawGivesACaptureNoLogin(t *testing.T) {
	h, dir := newClaudeHome(t), t.TempDir()
	h.write(h.path+".json", map[string]any{})
	one := claudeRedraw{terminal: "old", answered: 5 * time.Minute, drawn: 5 * time.Minute, limits: map[string]any{"seven_day": h.window(80, 48*time.Hour)}}
	h.redraws(dir, one)
	h.login("another")
	one.drawn = 0
	h.redraws(dir, one)
	if got := storedClaudeCapture(t, dir, testClaudeSource).Organization; got != "" {
		t.Errorf("a redraw names %q", got)
	}
	one.answered = time.Minute
	h.redraws(dir, one)
	if got := storedClaudeCapture(t, dir, testClaudeSource).Organization; got != "org-"+meter.Hash("another") {
		t.Errorf("an answer names %q", got)
	}
}

// The age of a capture alone lets nothing pass for news. Without a login on
// record it only gives way to a window that ends earlier, as of another login.
func TestExpiredClaudeCaptureGivesWay(t *testing.T) {
	root := filepath.Join(t.TempDir(), "projects")
	transcript := claudeTranscriptFixture(t, root)
	now := time.Now().Truncate(time.Second)
	limits := func(used float64, reset time.Time) string {
		return fmt.Sprintf(`{"five_hour":{"used_percentage":%v,"resets_at":%d}}`, used, reset.Unix())
	}
	early, late, old := now.Add(2*time.Hour), now.Add(4*time.Hour), meter.WindowTTL+time.Second
	for _, tc := range []struct {
		name  string
		first time.Time // the reset of the capture on record, which is at 90%
		after time.Duration
		used  float64
		reset time.Time
		taken bool
	}{
		{"another login, once the first is old", late, old, 10, early, true},
		{"another login, while the first counts", late, time.Minute, 10, early, false},
		{"a lower counter, once the first is old", late, old, 10, late, false},
		{"the same counter, once the first is old", late, old, 90, late, false},
		{"the same counter, while the first counts", late, meter.WindowTTL, 90, late, false},
		{"a higher counter, once the first is old", late, old, 91, late, true},
		{"a later window", early, time.Minute, 1, late, true},
		{"a window that ended", now.Add(time.Minute), time.Minute, 1, late, true},
	} {
		dataDir, at := t.TempDir(), now.Add(tc.after)
		for _, payload := range []struct {
			limits string
			at     time.Time
		}{{limits(90, tc.first), now}, {limits(tc.used, tc.reset), at}} {
			if _, err := CaptureClaude(dataDir, claudeFixtureSource, root, claudePayload(transcript, payload.limits), payload.at); err != nil {
				t.Fatal(err)
			}
		}
		full := 90.0
		want := claudeReading{Used: &full, Reset: tc.first.Unix(), Captured: now}
		if tc.taken {
			want = claudeReading{Used: &tc.used, Reset: tc.reset.Unix(), Captured: at}
		}
		got := storedClaudeCapture(t, dataDir, claudeFixtureSource).FiveHour
		if got == nil || *got.Used != *want.Used || got.Reset != want.Reset || !got.Captured.Equal(want.Captured) {
			t.Errorf("%s: %+v", tc.name, got)
		}
		if fresh := len(ReadClaude(dataDir, claudeFixtureSource, at).Samples) == 1; fresh != (at.Sub(want.Captured) <= meter.WindowTTL) {
			t.Errorf("%s: fresh is %v", tc.name, fresh)
		}
	}
}

func storedClaudeCapture(t *testing.T, dir string, s Source) claudeCapture {
	t.Helper()
	capture, err := loadClaudeCapture(filepath.Join(claudeRelayDir(dir), s.ID()+".json"), s)
	if err != nil {
		t.Fatal(err)
	}
	return capture
}

func readRelayFile(t *testing.T, dir string, s Source) []byte {
	t.Helper()
	root, err := os.OpenRoot(claudeRelayDir(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	data, err := root.ReadFile(s.ID() + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func writeRelayFile(t *testing.T, dir string, s Source, data []byte) {
	t.Helper()
	root, err := os.OpenRoot(claudeRelayDir(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if err := root.WriteFile(s.ID()+".json", data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// A terminal that nobody uses draws its status line again and again, with what
// it heard last.
func TestAnIdleStatusLineRenewsNothing(t *testing.T) {
	h, dir := newClaudeHome(t), t.TempDir()
	drawn := func(used float64) map[string]any {
		return map[string]any{"five_hour": h.window(used, 4*time.Hour), "seven_day": h.window(used/2, 48*time.Hour)}
	}
	h.passes(dir, testClaudeSource, 0, drawn(90))
	first := readRelayFile(t, dir, testClaudeSource)
	for _, after := range []time.Duration{meter.WindowTTL + time.Second, 16 * time.Minute, 31 * time.Minute, 3 * time.Hour} {
		for _, used := range []float64{90, 40, 90} {
			h.passes(dir, testClaudeSource, -after, drawn(used))
			if got := ReadClaude(dir, testClaudeSource, h.now.Add(after)); got.Code != "relay_stale" || len(got.Samples) != 0 {
				t.Fatalf("%v%% again after %s: %+v", used, after, got)
			}
		}
	}
	if last := readRelayFile(t, dir, testClaudeSource); !bytes.Equal(first, last) {
		t.Fatalf("the capture was\n%s\nand is\n%s", first, last)
	}

	// So the cache of Claude Code, which is newer, keeps its place.
	later := h
	later.now = h.now.Add(20 * time.Minute)
	later.cached(time.Minute, map[string]any{"five_hour": map[string]any{"utilization": 93, "resets_at": h.now.Add(4 * time.Hour).Format(time.RFC3339)}})
	h.passes(dir, testClaudeSource, -20*time.Minute, drawn(90))
	if got := readClaudeQuota(dir, testClaudeSource, h.projects(), "", later.now).Samples; len(got) != 1 || got[0].Origin != "claude_usage_cache" || *got[0].Used != 93 {
		t.Fatalf("beside a newer cache: %+v", got)
	}

	// Work goes on, and the counter with it.
	h.passes(dir, testClaudeSource, -time.Hour, drawn(94))
	if got := ReadClaude(dir, testClaudeSource, h.now.Add(time.Hour)).Samples; len(got) != 2 || *got[0].Used != 94 || !got[0].AsOf.Equal(h.now.Add(time.Hour)) {
		t.Fatalf("a new answer: %+v", got)
	}
}

func TestAWindowBeginsAnewBesideOneThatRuns(t *testing.T) {
	h, dir := newClaudeHome(t), t.TempDir()
	week := h.window(32, 48*time.Hour)
	h.passes(dir, testClaudeSource, 0, map[string]any{"five_hour": h.window(90, time.Hour), "seven_day": week})
	h.passes(dir, testClaudeSource, -time.Hour, map[string]any{"five_hour": h.window(1, 6*time.Hour), "seven_day": week})
	stored := storedClaudeCapture(t, dir, testClaudeSource)
	if *stored.FiveHour.Used != 1 || !stored.FiveHour.Captured.Equal(h.now.Add(time.Hour)) {
		t.Errorf("the window that began: %+v", stored.FiveHour)
	}
	if *stored.SevenDay.Used != 32 || !stored.SevenDay.Captured.Equal(h.now) {
		t.Errorf("the week: %+v", stored.SevenDay)
	}
	if got := ReadClaude(dir, testClaudeSource, h.now.Add(time.Hour)).Samples; len(got) != 1 || got[0].Period != "5h" {
		t.Errorf("read %+v", got)
	}
	h.passes(dir, testClaudeSource, -7*time.Hour, map[string]any{"seven_day": h.window(33, 48*time.Hour)})
	if stored = storedClaudeCapture(t, dir, testClaudeSource); stored.FiveHour != nil || *stored.SevenDay.Used != 33 {
		t.Errorf("a window that ended stays on record: %+v", stored)
	}
}

// Without an answer to go by, only other numbers tell that a login is another
// one. The same ones, or a lower counter, may be a redraw of the earlier login.
func TestANewLoginReplacesTheCapture(t *testing.T) {
	first := func(h claudeHome) map[string]any {
		return map[string]any{"five_hour": h.window(90, 4*time.Hour), "seven_day": h.window(80, 48*time.Hour)}
	}
	for _, tc := range []struct {
		name  string
		next  func(h claudeHome) map[string]any
		taken bool
	}{
		{"an earlier reset", func(h claudeHome) map[string]any { return map[string]any{"five_hour": h.window(95, 2*time.Hour)} }, true},
		{"an earlier reset and a lower counter", func(h claudeHome) map[string]any { return map[string]any{"five_hour": h.window(10, 2*time.Hour)} }, true},
		{"a lower counter", func(h claudeHome) map[string]any { return map[string]any{"five_hour": h.window(10, 4*time.Hour)} }, false},
		{"the same numbers", first, false},
	} {
		for _, switched := range []bool{true, false} {
			h, dir := newClaudeHome(t), t.TempDir()
			h.passes(dir, testClaudeSource, time.Minute, first(h))
			if switched {
				h.login("another")
			}
			h.passes(dir, testClaudeSource, 0, tc.next(h))
			stored, organization := storedClaudeCapture(t, dir, testClaudeSource), testOrganizationAccount()
			if switched && tc.taken {
				organization = "org-" + meter.Hash("another")
			}
			if stored.Organization != organization {
				t.Errorf("%s: another login is %v, the capture names %q", tc.name, switched, stored.Organization)
			}
			if taken := stored.SevenDay == nil && stored.FiveHour.Captured.Equal(h.now); taken != (switched && tc.taken) {
				t.Errorf("%s: another login is %v, the capture %+v", tc.name, switched, stored)
			}
		}
	}
}

// After an undated login switch, replaying the earlier login's undated payload
// must not replace the new login's running window with the earlier later reset.
func TestAnUndatedRedrawAfterSwitchCannotReplaceRunningWindow(t *testing.T) {
	h, dir := newClaudeHome(t), t.TempDir()
	earlier := map[string]any{"five_hour": h.window(90, 4*time.Hour)}
	h.passes(dir, testClaudeSource, time.Minute, earlier)
	h.login("another")
	h.passes(dir, testClaudeSource, 0, map[string]any{"five_hour": h.window(10, 2*time.Hour)})
	h.passes(dir, testClaudeSource, -time.Second, earlier)
	stored := storedClaudeCapture(t, dir, testClaudeSource)
	wantReset := h.now.Add(2 * time.Hour).Unix()
	if stored.FiveHour == nil || *stored.FiveHour.Used != 10 || stored.FiveHour.Reset != wantReset || !stored.FiveHour.Captured.Equal(h.now) {
		t.Fatalf("undated redraw overwrote new login: %+v", stored.FiveHour)
	}
}

// With its login on record, an old capture is still of the same windows.
func TestAnOldCaptureOfTheSameLoginStays(t *testing.T) {
	h, dir := newClaudeHome(t), t.TempDir()
	h.passes(dir, testClaudeSource, 0, map[string]any{"five_hour": h.window(90, 4*time.Hour)})
	h.passes(dir, testClaudeSource, -time.Hour, map[string]any{"five_hour": h.window(10, 2*time.Hour)})
	if got := storedClaudeCapture(t, dir, testClaudeSource).FiveHour; *got.Used != 90 || !got.Captured.Equal(h.now) {
		t.Errorf("%+v", got)
	}
}

// A capture names a login only where that holds for all of its windows.
func TestWhichLoginACaptureNames(t *testing.T) {
	both := func(h claudeHome, five float64) map[string]any {
		return map[string]any{"five_hour": h.window(five, 4*time.Hour), "seven_day": h.window(30, 48*time.Hour)}
	}
	anew := func(h claudeHome) map[string]any {
		return map[string]any{"five_hour": h.window(1, 290*time.Minute), "seven_day": h.window(30, 48*time.Hour)}
	}
	for _, tc := range []struct {
		name          string
		before, after bool // a login is on record
		next          func(h claudeHome) map[string]any
		named         bool
	}{
		{"the same windows, now with a login", false, true, func(h claudeHome) map[string]any { return both(h, 20) }, true},
		{"a higher counter, now with a login", false, true, func(h claudeHome) map[string]any { return both(h, 40) }, true},
		{"only one of the windows, now with a login", false, true, func(h claudeHome) map[string]any { return map[string]any{"five_hour": h.window(40, 4*time.Hour)} }, false},
		{"the same windows, while the login cannot be read", true, false, func(h claudeHome) map[string]any { return both(h, 40) }, true},
		{"a new window, while the login cannot be read", true, false, anew, false},
		{"a new window of the login", true, true, anew, true},
		{"never a login", false, false, anew, false},
	} {
		h, dir := newClaudeHome(t), t.TempDir()
		for i, named := range []bool{tc.before, tc.after} {
			h.write(h.path+".json", map[string]any{})
			if named {
				h.login(testOrganization)
			}
			h.passes(dir, testClaudeSource, time.Duration(1-i)*time.Minute, []map[string]any{both(h, 20), tc.next(h)}[i])
		}
		want := ""
		if tc.named {
			want = testOrganizationAccount()
		}
		if got := storedClaudeCapture(t, dir, testClaudeSource).Organization; got != want {
			t.Errorf("%s: %q", tc.name, got)
		}
		data, err := os.ReadFile(filepath.Join(claudeRelayDir(dir), testClaudeSource.ID()+".json"))
		if err != nil || strings.Contains(strings.ToLower(string(data)), strings.ToLower(testOrganization)) || strings.Contains(string(data), testClaudeAccount) {
			t.Errorf("%s: the capture tells who it is: %s, %v", tc.name, data, err)
		}
	}
}

func TestAnEmptyWindowOnRecordIsReplaced(t *testing.T) {
	h, dir := newClaudeHome(t), t.TempDir()
	h.passes(dir, testClaudeSource, time.Minute, map[string]any{"seven_day": h.window(30, 48*time.Hour)})
	data := readRelayFile(t, dir, testClaudeSource)
	empty := fmt.Sprintf(`{"five_hour":{"used_percentage":null,"resets_at":%d,"captured_at":%q},`, h.now.Add(4*time.Hour).Unix(), h.now.Add(-time.Minute).Format(time.RFC3339))
	writeRelayFile(t, dir, testClaudeSource, []byte(empty+strings.TrimPrefix(string(data), "{")))
	h.passes(dir, testClaudeSource, 0, map[string]any{"five_hour": h.window(5, 4*time.Hour)})
	if got := ReadClaude(dir, testClaudeSource, h.now).Samples; len(got) != 2 || *got[0].Used != 5 {
		t.Errorf("%+v", got)
	}
}
