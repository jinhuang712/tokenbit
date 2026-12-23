package meter

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestLocalResetAndPaymentRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadPreferences(dir); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Millisecond).Add(-time.Minute)
	pay := Payment{Account: "personal", Subscription: "chatgpt", Kind: "subscription", At: at, Cents: 20000}
	if err := SaveBilling(dir, "chatgpt", "personal", 31, &pay); err != nil {
		t.Fatal(err)
	}
	if SaveBilling(dir, "chatgpt", "personal", 15, &pay) == nil {
		t.Fatal("accepted duplicate payment")
	}
	a := Reset{At: at, Kind: "paid", Account: "personal", Subscription: "chatgpt", Pool: "codex", Minutes: 300, Before: 85, After: 0, Cents: 5000}
	if err := SaveReset(dir, a); err != nil {
		t.Fatal(err)
	}
	b := a
	b.Minutes = 10080
	if SaveReset(dir, b) == nil || SaveReset(dir, a) == nil {
		t.Fatal("duplicate fee or duplicate event")
	}
	b.Cents = 0
	if err := SaveReset(dir, b); err != nil {
		t.Fatal(err)
	}
	p, err := ReadPreferences(dir)
	if err != nil || len(p.Payments) != 1 || len(p.Resets) != 2 || p.BillingDay("chatgpt", "personal") != 31 || p.BillingDay("chatgpt", "team") != 1 {
		t.Fatal(p, err)
	}
	a.At = a.At.In(time.FixedZone("fixture", 3600))
	if RemoveReset(dir, a) != nil || RemoveReset(dir, a) == nil || RemovePayment(dir, pay) != nil || SaveBilling(dir, "chatgpt", "personal", 0, nil) != nil {
		t.Fatal("failed to remove individual records")
	}
	p, err = ReadPreferences(dir)
	if err != nil || len(p.Payments) != 0 || len(p.Resets) != 1 || p.Resets[0] != b || p.BillingDay("chatgpt", "personal") != 1 {
		t.Fatal(p, err)
	}
}
func TestResetRejectsInvalidInput(t *testing.T) {
	a := segmentReset(segmentTime, "manual", 85, 0)
	raw, _ := json.Marshal(a)
	for _, replacement := range []string{`"after_used_percent":null`, `"extra":1`, `"after_used_percent":85`, `"after_used_percent":-1`, `"after_used_percent":0,"extra":1`} {
		bad := strings.Replace(string(raw), `"after_used_percent":0`, replacement, 1)
		if _, err := DecodePreferences([]byte(`{"resets":[` + bad + `]}`)); err == nil {
			t.Fatal(bad)
		}
	}
}
func TestInteriorTiesNeedConfirmation(t *testing.T) {
	end := segmentTime.Add(2 * time.Hour)
	samples := []Sample{segmentSample(0, 0, end), segmentSample(time.Minute, 10, end), segmentSample(time.Minute, 11, end.Add(time.Second)), segmentSample(3*time.Minute, 12, end)}
	late := SplitQuota(samples[:3], nil, segmentTime.Add(time.Hour))
	if !late[0].Uncertain {
		t.Fatal("unresolved conflict accepted")
	}
	recovered := SplitQuota(samples, nil, segmentTime.Add(time.Hour))
	if len(recovered) != 1 || recovered[0].Uncertain || recovered[0].Dips != 1 {
		t.Fatal(recovered)
	}
}
