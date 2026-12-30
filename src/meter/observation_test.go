package meter

import (
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

var readAt = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

// reading is a valid observation of a kind.
func reading(kind ObservationKind) Observation {
	o := Observation{
		Kind: kind, Origin: "acme_usage", Adapter: "acme", Client: "ext.acme.app", Profile: "p", Account: "me",
		Subscription: "ext.acme.pro", Pool: "main", Label: "Premium requests", AsOf: readAt, Reset: readAt.Add(time.Hour),
	}
	switch kind {
	case ObservationWindow:
		o.Period, o.Minutes, o.UsedPercent, o.FixedReset = "5h", 300, new(42.5), true
	case ObservationBalance:
		o.Reset = time.Time{}
		o.Currency, o.Remaining, o.TotalAmount = "USD", new(3.5), new(20.0)
	case ObservationBudget:
		o.Currency, o.UsedAmount, o.LimitAmount, o.Minutes = "EUR", new(12.0), new(10.0), 43200
	case ObservationInventory:
		o.Available, o.ResetType, o.Expiries = new(2), "weekly", []time.Time{readAt.Add(time.Hour), readAt.Add(48 * time.Hour)}
	}
	return o
}

var kinds = []ObservationKind{ObservationWindow, ObservationBalance, ObservationBudget, ObservationInventory}

func TestObservationsOfEveryKind(t *testing.T) {
	groups := map[string]ObservationKind{}
	for _, kind := range kinds {
		o := reading(kind)
		if !o.Valid() || !o.Fresh(readAt.Add(time.Minute)) {
			t.Errorf("%s: a plain reading is refused", kind)
		}
		if o.Fresh(readAt.Add(-time.Second)) || o.Fresh(readAt.Add(WindowTTL+time.Second)) {
			t.Errorf("%s: fresh before it was taken, or long after", kind)
		}
		if other, taken := groups[o.Group()]; taken {
			t.Errorf("%s and %s share a group", kind, other)
		}
		groups[o.Group()] = kind
		later := o
		later.Reset = readAt.Add(2 * time.Hour)
		if later.Group() != o.Group() || later.Key() == o.Key() {
			t.Errorf("%s: a reset has to change the key and not the group", kind)
		}
		data, err := json.Marshal(o)
		var back Observation
		if err != nil || json.Unmarshal(data, &back) != nil || !reflect.DeepEqual(o, back) {
			t.Errorf("%s: %s came back as %+v, %v", kind, data, back, err)
		}
		if _, ok := o.ToSample(); ok != (kind == ObservationWindow) {
			t.Errorf("%s is a sample: %v", kind, ok)
		}
	}
}

// Only a window and a budget have a limit that something can be a share of.
func TestTheUsedShareOfAReading(t *testing.T) {
	for kind, want := range map[ObservationKind]*float64{
		ObservationWindow: new(42.5), ObservationBalance: nil, ObservationBudget: new(120.0), ObservationInventory: nil,
	} {
		if got := reading(kind).UsedShare(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v", kind, got)
		}
	}
	o := reading(ObservationBudget)
	for _, limit := range []*float64{nil, new(0.0)} {
		if o.LimitAmount = limit; o.UsedShare() != nil {
			t.Error("a share of nothing")
		}
	}
}

// JSON has no word for infinity, so that one such share would take the whole
// answer of a command with it.
func TestAWildAmountBreaksNoAnswer(t *testing.T) {
	for _, c := range []struct {
		used, limit   float64
		valid, shared bool
	}{
		{1e307, 1, false, false}, {1e307, 1e307, false, true}, {math.Inf(1), 1, false, false}, {math.NaN(), 1, false, false}, {1, math.Inf(1), false, true},
		{1e12, 5e-324, true, false}, {1e12, 1e12, true, true}, {1.1e12, 1e12, false, true}, {0, 1, true, true},
	} {
		o := reading(ObservationBudget)
		o.UsedAmount, o.LimitAmount = &c.used, &c.limit
		if o.Valid() != c.valid {
			t.Errorf("%g of %g is valid: %v", c.used, c.limit, o.Valid())
		}
		share := o.UsedShare()
		if _, err := json.Marshal(share); err != nil || (share != nil) != c.shared {
			t.Errorf("%g of %g has the share %v: %v", c.used, c.limit, share, err)
		}
	}
	for _, kind := range []ObservationKind{ObservationBalance, ObservationBudget} {
		o := reading(kind)
		for _, amount := range []*float64{o.Remaining, o.TotalAmount, o.UsedAmount, o.LimitAmount} {
			if amount == nil {
				continue
			}
			before := *amount
			if *amount = 1e307; o.Valid() {
				t.Errorf("%s: %+v is valid", kind, o)
			}
			*amount = before
		}
	}
}

// A window goes by whose it is. Of anything else no way to read it takes the
// place of another.
func TestReadingsOfOneQuotaStayApart(t *testing.T) {
	for _, kind := range kinds {
		first := reading(kind)
		for what, change := range map[string]func(*Observation){
			"client": func(o *Observation) { o.Client = "opencode" }, "profile": func(o *Observation) { o.Profile = "elsewhere" }, "origin": func(o *Observation) { o.Origin = "adapter:acme" },
		} {
			other := first
			change(&other)
			if apart := other.Group() != first.Group(); apart != (kind != ObservationWindow) {
				t.Errorf("%s: another %s gives another group: %v", kind, what, apart)
			}
		}
	}
}

func TestObservationsThatSayNothing(t *testing.T) {
	type edit = func(*Observation)
	everywhere := map[string]edit{
		"no kind":                   func(o *Observation) { o.Kind = "" },
		"an unknown kind":           func(o *Observation) { o.Kind = "guess" },
		"no time":                   func(o *Observation) { o.AsOf = time.Time{} },
		"a clock that ran wild":     func(o *Observation) { o.AsOf, o.Reset = readAt.AddDate(9000, 0, 0), time.Time{} },
		"a reset before it":         func(o *Observation) { o.Reset = readAt },
		"no account":                func(o *Observation) { o.Account = "" },
		"an unknown account":        func(o *Observation) { o.Account = Unknown },
		"an address":                func(o *Observation) { o.Account = "me@example.com" },
		"no pool":                   func(o *Observation) { o.Pool = "" },
		"a pool with spaces":        func(o *Observation) { o.Pool = "a pool" },
		"no subscription":           func(o *Observation) { o.Subscription = "" },
		"a colon":                   func(o *Observation) { o.Subscription = "ext.acme.pro:me" },
		"an unknown client":         func(o *Observation) { o.Client = "bogus" },
		"another adapter's client":  func(o *Observation) { o.Client = "ext.other.app" },
		"another adapter's plan":    func(o *Observation) { o.Subscription = "ext.other.pro" },
		"no adapter":                func(o *Observation) { o.Adapter = "" },
		"a broken adapter":          func(o *Observation) { o.Adapter = "a.b" },
		"a plan of the owner":       func(o *Observation) { o.Subscription = "zai-coding" },
		"a built-in plan":           func(o *Observation) { o.Client, o.Subscription = "claude", "claude" },
		"half a name for a plan":    func(o *Observation) { o.Subscription = "ext.acme" },
		"a hidden character":        func(o *Observation) { o.Label = "Pre\u200bmium" },
		"a label turned around":     func(o *Observation) { o.Label = "\u202emuimerP" },
		"a path for a label":        func(o *Observation) { o.Label = "/home/me" },
		"a path for a profile":      func(o *Observation) { o.Profile = "/home/me" },
		"a path for an origin":      func(o *Observation) { o.Origin = "/home/me" },
		"a share above the whole":   func(o *Observation) { o.UsedPercent = new(100.1) },
		"a share that is no number": func(o *Observation) { o.UsedPercent = new(math.NaN()) },
		"a count below zero":        func(o *Observation) { o.Available = new(-1) },
	}
	only := map[ObservationKind]map[string]edit{
		ObservationWindow: {
			"no share": func(o *Observation) { o.UsedPercent = nil }, "a share below zero": func(o *Observation) { o.UsedPercent = new(-1.0) },
			"no length": func(o *Observation) { o.Minutes = 0 }, "more than a year": func(o *Observation) { o.Minutes, o.Reset = 525601, time.Time{} },
			"a reset beyond the window": func(o *Observation) { o.Reset = readAt.Add(302 * time.Minute) },
			"money":                     func(o *Observation) { o.Currency, o.Remaining = "USD", new(1.0) }, "a currency": func(o *Observation) { o.Currency = "USD" },
			"an inventory": func(o *Observation) { o.Available, o.ResetType = new(1), "weekly" },
		},
		ObservationBalance: {
			"nothing left out": func(o *Observation) { o.Remaining = nil }, "a debt": func(o *Observation) { o.Remaining = new(-.01) },
			"endless money": func(o *Observation) { o.Remaining, o.TotalAmount = new(math.Inf(1)), nil }, "no number": func(o *Observation) { o.TotalAmount = new(math.NaN()) },
			"more left than there was": func(o *Observation) { o.TotalAmount = new(3.0) },
			"no currency":              func(o *Observation) { o.Currency = "" }, "a sign": func(o *Observation) { o.Currency = "$" }, "small letters": func(o *Observation) { o.Currency = "usd" },
			"a currency of two letters": func(o *Observation) { o.Currency = "US" }, "one of thirteen": func(o *Observation) { o.Currency = "ABCDEFGHIJKLM" }, "a digit": func(o *Observation) { o.Currency = "USD2" },
			"a limit": func(o *Observation) { o.LimitAmount = new(5.0) }, "a length": func(o *Observation) { o.Minutes = 300 }, "a share": func(o *Observation) { o.UsedPercent = new(1.0) },
		},
		ObservationBudget: {
			"no limit": func(o *Observation) { o.LimitAmount = nil }, "a limit of nothing": func(o *Observation) { o.LimitAmount = new(0.0) },
			"no use": func(o *Observation) { o.UsedAmount = nil }, "use below zero": func(o *Observation) { o.UsedAmount = new(-1.0) },
			"no currency": func(o *Observation) { o.Currency = "" }, "what remains": func(o *Observation) { o.Remaining = new(1.0) },
			"a length below zero": func(o *Observation) { o.Minutes = -1 }, "a share": func(o *Observation) { o.UsedPercent = new(1.0) },
		},
		ObservationInventory: {
			"no count": func(o *Observation) { o.Available = nil }, "no type": func(o *Observation) { o.ResetType = "" },
			"an expiry at no time": func(o *Observation) { o.Expiries = append(o.Expiries, time.Time{}) },
			"too many expiries": func(o *Observation) {
				o.Available, o.Expiries = new(maxExpiries+1), slices.Repeat([]time.Time{readAt.Add(time.Hour)}, maxExpiries+1)
			},
			"more expiries than there are": func(o *Observation) { o.Available = new(1) }, "an expiry of nothing": func(o *Observation) { o.Available = new(0) },
			"money": func(o *Observation) { o.Currency = "USD" }, "a length": func(o *Observation) { o.Minutes = 300 },
		},
	}
	for _, kind := range kinds {
		for _, edits := range []map[string]edit{everywhere, only[kind]} {
			for name, change := range edits {
				o := reading(kind)
				change(&o)
				if o.Valid() || o.Fresh(readAt.Add(time.Second)) {
					t.Errorf("%s with %s was taken: %+v", kind, name, o)
				}
				if _, ok := o.ToSample(); ok {
					t.Errorf("%s with %s became a sample", kind, name)
				}
			}
		}
	}
}

func TestObservationsAtTheirEdges(t *testing.T) {
	for name, o := range map[string]Observation{
		"nothing used":     func() Observation { o := reading(ObservationWindow); o.UsedPercent = new(0.0); return o }(),
		"all used":         func() Observation { o := reading(ObservationWindow); o.UsedPercent = new(100.0); return o }(),
		"no reset is told": func() Observation { o := reading(ObservationWindow); o.Reset = time.Time{}; return o }(),
		"an empty purse": func() Observation {
			o := reading(ObservationBalance)
			o.Remaining, o.TotalAmount = new(0.0), nil
			return o
		}(),
		"a budget without span": func() Observation { o := reading(ObservationBudget); o.Minutes, o.Reset = 0, time.Time{}; return o }(),
		"none in the inventory": func() Observation {
			o := reading(ObservationInventory)
			o.Available, o.Expiries = new(0), nil
			return o
		}(),
		"some expiries untold":   func() Observation { o := reading(ObservationInventory); o.Available = new(5); return o }(),
		"a client of Tokenbit's": func() Observation { o := reading(ObservationBalance); o.Client = "opencode"; return o }(),
		"credits":                func() Observation { o := reading(ObservationBalance); o.Currency = "CREDITS"; return o }(),
		"a currency of twelve":   func() Observation { o := reading(ObservationBudget); o.Currency = "ABCDEFGHIJKL"; return o }(),
		"no origin":              func() Observation { o := reading(ObservationWindow); o.Origin = ""; return o }(),
	} {
		if !o.Valid() {
			t.Errorf("%s was refused: %+v", name, o)
		}
	}
	spent := reading(ObservationInventory)
	if now := readAt.Add(10 * time.Minute); !spent.Fresh(now) {
		t.Error("an inventory went stale early")
	}
	spent.Reset, spent.Expiries[0] = time.Time{}, readAt.Add(5*time.Minute)
	if spent.Fresh(readAt.Add(10 * time.Minute)) {
		t.Error("the count is not known after something expired")
	}
}

// What an adapter reads can never be taken for what Tokenbit read itself.
func TestAnAdapterCannotPassForTokenbit(t *testing.T) {
	fake := Observation{
		Kind: ObservationWindow, Adapter: "acme", Client: "claude", Subscription: "claude", Pool: "claude", Origin: "claude_statusline",
		Account: "org-1", AsOf: readAt, Minutes: 300, UsedPercent: new(1.0),
	}
	own := fake
	own.Adapter = ""
	if !own.Valid() {
		t.Fatal("the reading of Tokenbit is refused")
	}
	if fake.Valid() || fake.Fresh(readAt) {
		t.Error("an adapter speaks for Claude")
	}
	if _, ok := fake.ToSample(); ok {
		t.Error("it becomes a window of Claude")
	}
	if fake.Group() == own.Group() || fake.Key() == own.Key() {
		t.Error("it shares the group of the window of Claude")
	}
	// Each of the three claims is refused by itself.
	for name, change := range map[string]func(*Observation){
		"the plan":   func(o *Observation) { o.Client, o.Origin = "ext.acme.app", "acme_usage" },
		"the origin": func(o *Observation) { o.Client, o.Subscription = "ext.acme.app", "ext.acme.pro" },
	} {
		o := fake
		if change(&o); o.Valid() {
			t.Errorf("an adapter claims %s", name)
		}
	}
	for _, origin := range []string{"claude_statusline", "claude_usage_cache", "claude_sdk", "claude_history", "claude_log", "codex_log", "codex_rpc", "agy_cli", "agy_usage", "opencode_api", "go_usage", "local_import"} {
		for _, kind := range kinds {
			o := reading(kind)
			if o.Origin = origin; o.Valid() {
				t.Errorf("a %s of an adapter comes from %s", kind, origin)
			}
		}
	}
	for _, kind := range kinds {
		groups := map[string]string{}
		for _, adapter := range []string{"", "acme", "other"} {
			o := reading(kind)
			o.Adapter = adapter // the rest being the same
			if before, taken := groups[o.Group()]; taken {
				t.Errorf("%s: %q and %q share a group", kind, adapter, before)
			}
			groups[o.Group()] = adapter
		}
	}
}

// What is storable can be written, in its own zone and in UTC.
func TestStorableTimesCanBeWritten(t *testing.T) {
	hour := time.Hour
	for _, year := range []int{-1, 0, 1, 2, 1970, 2026, 9998, 9999, 10000} {
		for _, month := range []time.Month{time.January, time.December} {
			for _, zone := range []time.Duration{0, 8 * hour, -11 * hour, 14 * hour, 24*hour - time.Minute, 24 * hour, -24 * hour, 25 * hour, -99 * hour} {
				day := 1
				if month == time.December {
					day = 31
				}
				at := time.Date(year, month, day, 12, 0, 0, 0, time.FixedZone("", int(zone.Seconds())))
				_, local := at.MarshalJSON()
				_, utc := at.UTC().MarshalJSON()
				if Storable(at) && (local != nil || utc != nil) {
					t.Errorf("%v cannot be written: %v %v", at, local, utc)
				}
				if ordinary := year > 1 && year < 9999 && zone.Abs() < 24*hour; Storable(at) != ordinary && year != 1 && year != 9999 {
					t.Errorf("%v is storable: %v", at, !ordinary)
				}
			}
		}
	}
	var parsed time.Time // as a log can have it
	if err := json.Unmarshal([]byte(`"2026-01-01T12:00:00+24:00"`), &parsed); err != nil {
		t.Fatal(err)
	}
	if Storable(parsed) || Storable(readAt, parsed) || !Storable() || !Storable(time.Time{}, readAt) {
		t.Error("one wild time is lost among others")
	}
}

// A window goes into a sample and back whole, and keeps its place in the index.
func TestObservationsAndSamples(t *testing.T) {
	used := 12.5
	for _, s := range []Sample{
		{Client: "codex", Profile: "p", Subscription: "chatgpt", Account: "a", Pool: "codex", Origin: "codex_rpc", AsOf: readAt, Reset: readAt.Add(time.Hour), Minutes: 300, Used: &used, Fixed: true},
		{Client: "claude-desktop", Subscription: "claude", Account: "org-1", Pool: "claude", Origin: "claude_history", Period: "weekly", AsOf: readAt, Minutes: 10080, Used: &used},
		{Client: "opencode", Subscription: "opencode-go", Account: "go-local", Pool: "go", Origin: "go_usage", Period: "monthly", AsOf: readAt, Minutes: 43200, Used: &used},
		{Client: "ext.acme.app", Subscription: "ext.acme.pro", Account: "me", Pool: "main", AsOf: readAt, Minutes: 60, Used: &used},
		{Client: "opencode", Subscription: "ext.acme.pro", Account: "me", Pool: "main", AsOf: readAt, Minutes: 60, Used: &used},
	} {
		o := FromSample(s)
		back, ok := o.ToSample()
		if !ok || !reflect.DeepEqual(back, s) {
			t.Errorf("%+v came back as %+v", s, back)
			continue
		}
		if o.Group() != s.Group() || o.Key() != s.Key() || o.Fresh(readAt) != s.Fresh(readAt) {
			t.Errorf("%s %s: a window has another key than its sample", s.Client, s.Origin)
		}
		if strings.HasPrefix(s.Subscription, "ext.") != (o.Adapter == "acme") {
			t.Errorf("%s is read by %q", s.Subscription, o.Adapter)
		}
		*o.UsedPercent = 99
		if used != 12.5 || *back.Used != 12.5 {
			t.Fatal("the two share a figure")
		}
	}
}
