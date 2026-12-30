package pages

import (
	"slices"
	"testing"

	"github.com/jinhuang712/tokenbit/src/index"
)

func TestSubsAreTheSameInAnyOrder(t *testing.T) {
	want := Subs("chatgpt,claude")
	for how, got := range map[string]Subs{
		"one by one":          Subs("").Toggle("chatgpt").Toggle("claude"),
		"the other way round": Subs("").Toggle("claude").Toggle("chatgpt"),
		"at once":             Subs("").With("claude", "chatgpt"),
		"twice":               Subs("claude").With("claude", "chatgpt", "chatgpt", ""),
		"from a rough list":   Subs(",claude,,chatgpt,claude,").With(),
		"without a third":     Subs("opencode-go,claude,chatgpt").Without("opencode-go"),
	} {
		if got != want {
			t.Errorf("%s: %q, want %q", how, got, want)
		}
	}
	screens := map[Selection]int{{Subscription: Subs("").With("claude", "chatgpt")}: 1}
	if screens[Selection{Subscription: Subs("").With("chatgpt", "claude")}] != 1 {
		t.Error("the same picks are two pages")
	}
}

func TestSubsTellNoneFromOneFromSeveral(t *testing.T) {
	for _, c := range []struct {
		picked Subs
		list   []string
		one    string
	}{
		{"", nil, ""},
		{",", nil, ""},
		{"claude", []string{"claude"}, "claude"},
		{"claude,claude", []string{"claude"}, "claude"},
		{"claude,chatgpt", []string{"chatgpt", "claude"}, ""},
	} {
		if got := c.picked.List(); !slices.Equal(got, c.list) || c.picked.Count() != len(c.list) || c.picked.Any() != (len(c.list) > 0) || c.picked.One() != c.one {
			t.Errorf("%q: %q, %d, %v, %q", c.picked, got, c.picked.Count(), c.picked.Any(), c.picked.One())
		}
		for _, id := range []string{"claude", "chatgpt", "chat", "claude,chatgpt", ""} {
			if c.picked.Has(id) != slices.Contains(c.list, id) {
				t.Errorf("%q has %q: %v", c.picked, id, c.picked.Has(id))
			}
		}
	}
	if got := Subs("claude").Toggle("claude"); got != "" {
		t.Errorf("the last one leaves %q", got)
	}
	if got := Subs("claude").Without("chatgpt"); got != "claude" {
		t.Errorf("%q", got)
	}
}

func TestSubsNameThemselves(t *testing.T) {
	picked := Subs("").With("google-ai-ultra", "chatgpt")
	if got := picked.Names(); got != "ChatGPT、Google AI Ultra" {
		t.Error(got)
	}
	english(t)
	if got := picked.Names(); got != "ChatGPT, Google AI Ultra" {
		t.Error(got)
	}
	if got := Subs("claude").Names() + Subs("").Names(); got != "Claude" {
		t.Error(got)
	}
}

func TestARequestAsksForThePickedSubscriptions(t *testing.T) {
	for _, page := range []string{"", "models", "report"} {
		for picked, want := range map[Subs]index.Filter{
			"":                       {},
			"claude":                 {Subscription: "claude", Inferred: true},
			"chatgpt,claude":         {Subscriptions: "chatgpt,claude", Inferred: true},
			"claude,chatgpt,chatgpt": {Subscriptions: "chatgpt,claude", Inferred: true},
		} {
			q := Request(Selection{Page: page, Subscription: picked}, overviewNow)
			if got := (index.Filter{Subscription: q.Subscription, Subscriptions: q.Subscriptions, Inferred: q.Inferred}); got != want {
				t.Errorf("%q on %q asks for %+v", picked, page, got)
			}
			if models := page == "models" || page == "" && want.Subscription != ""; (q.Group == "model") != models { // the overview of one plan has their table
				t.Errorf("%q on %q groups by %q", picked, page, q.Group)
			}
		}
	}
	if q := Request(Selection{Page: "economics", Subscription: "chatgpt,claude"}, overviewNow); q.Filter != (index.Filter{Inferred: true}) {
		t.Errorf("the ledger leaves plans out: %+v", q.Filter)
	}
}
