package meter

import (
	"testing"
	"time"
)

var segmentTime = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

func segmentSample(offset time.Duration, used float64, reset time.Time) Sample {
	return Sample{
		Client: "codex", Subscription: "chatgpt", Account: "account", Pool: "codex",
		AsOf: segmentTime.Add(offset), Reset: reset, Minutes: 300, Used: &used, Fixed: !reset.IsZero(),
	}
}

func segmentReset(at time.Time, kind string, before, after float64) Reset {
	return Reset{
		At: at, Kind: kind, Account: "account", Subscription: "chatgpt", Pool: "codex",
		Minutes: 300, Before: before, After: after,
	}
}

func TestSplitQuotaNaturalReset(t *testing.T) {
	boundary := segmentTime.Add(2 * time.Hour)
	samples := []Sample{
		segmentSample(0, 71, boundary),
		segmentSample(time.Hour, 85, boundary),
		segmentSample(3*time.Hour, 9, boundary.Add(5*time.Hour)),
		segmentSample(4*time.Hour, 14, boundary.Add(5*time.Hour)),
		segmentSample(5*time.Hour, 90, boundary.Add(5*time.Hour)),
	}
	now := segmentTime.Add(4 * time.Hour)
	got := SplitQuota(samples, nil, now)
	if len(got) != 2 {
		t.Fatalf("segments = %+v", got)
	}
	a, b := got[0], got[1]
	if a.Active || a.Uncertain || a.Reason != "observed" || !a.Start.Equal(samples[0].AsOf) || !a.End.Equal(boundary) || !a.Last.AsOf.Equal(samples[1].AsOf) || *a.Last.Used != 85 {
		t.Errorf("previous segment = %+v", a)
	}
	if !b.Active || b.Uncertain || b.Reason != "scheduled" || !b.Start.Equal(boundary) || !b.End.Equal(now) || !b.First.AsOf.Equal(samples[2].AsOf) || *b.First.Used != 9 || *b.Last.Used != 14 || b.Samples != 2 {
		t.Errorf("current segment = %+v", b)
	}

	// A reset with no readings after it closes the old segment. A later
	// observed window can skip the gap without inheriting the old boundary.
	got = SplitQuota(samples[:2], nil, now)
	if len(got) != 1 || got[0].Active || !got[0].End.Equal(boundary) {
		t.Fatalf("elapsed window = %+v", got)
	}
	later := segmentSample(9*time.Hour, 28, boundary.Add(10*time.Hour))
	got = SplitQuota(append(samples[:2:2], later), nil, later.AsOf)
	if len(got) != 2 || !got[1].Start.Equal(later.AsOf) || !got[1].First.AsOf.Equal(later.AsOf) {
		t.Fatalf("skipped window = %+v", got)
	}
}

func TestSplitQuotaExplicitResetAnchors(t *testing.T) {
	boundary := segmentTime.Add(3 * time.Hour)
	at := segmentTime.Add(time.Hour)
	for _, tc := range []struct {
		kind  string
		after float64
		next  time.Time
	}{
		{"manual", 0, boundary},
		{"paid", 0, at.Add(5 * time.Hour)},
		{"partial", 55, boundary},
		{"refill", 15, boundary},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			event := segmentReset(at, tc.kind, 85, tc.after)
			samples := []Sample{
				segmentSample(0, 35, boundary),
				segmentSample(time.Hour, tc.after+1, tc.next),
				segmentSample(2*time.Hour, tc.after+5, tc.next),
			}
			got := SplitQuota(samples, []Reset{event}, samples[2].AsOf)
			if len(got) != 2 {
				t.Fatalf("segments = %+v", got)
			}
			a, b := got[0], got[1]
			if a.Uncertain || a.Samples != 1 || !a.End.Equal(at) || !a.Last.AsOf.Equal(at) || *a.Last.Used != 85 {
				t.Errorf("before reset = %+v", a)
			}
			if b.Uncertain || b.Reason != tc.kind || b.Reset == nil || !b.Start.Equal(at) || !b.First.AsOf.Equal(at) || *b.First.Used != tc.after || *b.Last.Used != tc.after+5 || b.Samples != 2 {
				t.Errorf("after reset = %+v", b)
			}
		})
	}
}

func TestSplitQuotaResetWithoutObservation(t *testing.T) {
	boundary := segmentTime.Add(2 * time.Hour)
	at := segmentTime.Add(3 * time.Hour)
	samples := []Sample{segmentSample(0, 31, boundary)}
	reset := segmentReset(at, "paid", 85, 0)
	got := SplitQuota(samples, []Reset{reset}, segmentTime.Add(4*time.Hour))
	if len(got) != 2 || !got[0].End.Equal(boundary) || *got[0].Last.Used != 31 {
		t.Fatalf("segments = %+v", got)
	}
	a := got[1]
	if a.Samples != 0 || !a.Active || !a.Start.Equal(at) || !a.End.Equal(segmentTime.Add(4*time.Hour)) || !a.Last.AsOf.Equal(at) || *a.Last.Used != 0 {
		t.Errorf("reset without gauge = %+v", a)
	}
}

func TestSplitQuotaRegressions(t *testing.T) {
	boundary := segmentTime.Add(2 * time.Hour)
	samples := []Sample{
		segmentSample(0, 45, boundary),
		segmentSample(time.Minute, 43, boundary.Add(time.Second)),
		segmentSample(3*time.Minute, 44, boundary.Add(-time.Second)),
		segmentSample(6*time.Minute, 46, boundary.Add(2*time.Second)),
		segmentSample(20*time.Minute, 26, boundary),
		segmentSample(24*time.Minute, 31, boundary),
	}
	got := SplitQuota(samples, nil, segmentTime.Add(time.Hour))
	if len(got) != 2 {
		t.Fatalf("segments = %+v", got)
	}
	a, b := got[0], got[1]
	if a.Uncertain || a.Samples != 2 || a.Dips != 2 || *a.Last.Used != 46 {
		t.Errorf("recovered segment = %+v", a)
	}
	if !b.Uncertain || b.Reset != nil || b.Reason != "uncertain" || b.Samples != 2 || *b.First.Used != 26 {
		t.Errorf("unexplained drop = %+v", b)
	}
}

func TestSplitQuotaEarlyScheduleChange(t *testing.T) {
	boundary := segmentTime.Add(2 * time.Hour)
	samples := []Sample{
		segmentSample(0, 25, boundary),
		segmentSample(time.Minute, 35, boundary.Add(time.Hour)),
	}
	got := SplitQuota(samples, nil, samples[1].AsOf)
	if len(got) != 2 || !got[0].End.Equal(samples[1].AsOf) || got[1].Reason != "uncertain" || !got[1].Uncertain || got[1].Reset != nil {
		t.Fatalf("early schedule change = %+v", got)
	}
}

func TestSplitQuotaMovingResetSettles(t *testing.T) {
	boundary := segmentTime.Add(5 * time.Hour)
	idle := segmentSample(0, 0, boundary)
	idle.Fixed = false
	samples := []Sample{
		idle,
		segmentSample(time.Minute, 5, boundary),
		segmentSample(2*time.Minute, 10, boundary),
	}
	now := samples[2].AsOf
	got := SplitQuota(samples, nil, now)
	if len(got) != 2 || got[1].Uncertain || !got[1].Start.Equal(samples[1].AsOf) || got[1].Samples != 2 {
		t.Fatalf("settled schedule = %+v", got)
	}

	event := segmentReset(idle.AsOf, "paid", 85, 0)
	got = SplitQuota(samples, []Reset{event}, now)
	if len(got) != 1 || got[0].Uncertain || got[0].Reason != "paid" || !got[0].Start.Equal(event.At) || !got[0].First.Reset.Equal(boundary) || got[0].Samples != 3 {
		t.Fatalf("settled schedule after explicit reset = %+v", got)
	}
}
