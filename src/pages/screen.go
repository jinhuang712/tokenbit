package pages

import (
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/quota"
)

// Snapshot for the current selection, computed in a single read transaction.
// The UI never opens files or performs queries on its own.
type Selection struct {
	Page         string // "" overview, "models", "economics", "report", "config"
	View         string // the part of the model page: "" usage, or viewSpeed
	Subscription Subs   // plan filters on analysis pages
	Account      string // one account on its detail or model analysis
	timeRange           // of the overview and of the models
	Week         int    // 0 this week, 1 previous, etc
	BillingCycle int    // of the ledger: 0 this billing cycle, 1 previous
}

const viewSpeed = "speed"

type stats struct {
	Attributed, Unattributed              int64
	Attribution                           *float64
	Token, Input, Cached, Written, Output int64
	Requests, Priced                      int64
	Unbound                               int64    // requests without a confirmed subscription
	USD, Hit                              *float64 // estimated USD subtotal, fraction 0..1, nil unknown
}
type point struct {
	At     time.Time
	Total  int64
	Tools  [toolKinds]int64 // the total by tool, on points of the charts
	Others map[string]int64 // of every client that is none of these tools, by its ID
}

// Allowance is one window of a quota, with what is left of it.
type Allowance struct {
	Account, Profile                     string
	Client, Subscription, Status, Origin string   // display names, status is Chinese
	Pool, Length                         string   // pool id, window length such as 5h
	Minutes                              int64    // window length
	Monthly                              bool     // it lasts a calendar month, and not a number of days
	Remaining                            *float64 // percentage 0..100
	Refill                               meter.Reset
	LastCycle                            *index.QuotaCycle
	CycleGroup                           string
	Start                                time.Time
	AsOf, Reset, Exhaust                 time.Time // zero when unknown
	Stale, Risk, Fixed                   bool
	Ended                                bool   // it has started again since it was read
	Key                                  string // nonempty for mutable risk
	PoolName, Note, Via                  string // of Status, its pool and what it adds, and the origin by its code
}

// at is the page that the reader is on, whose figures may still be missing.
func (v *Screen) at() Selection {
	if v.Going != nil {
		return *v.Going
	}
	return v.Select
}

// withoutRefresh is the screen where no refresh runs and none can be asked for.
func (v *Screen) withoutRefresh() *Screen {
	w := *v
	w.Refreshing, w.Refresh = false, nil
	return &w
}

// Screen is all that a page shows, taken from one reading of the index.
type Screen struct {
	Catalog              meter.Catalog    // how clients and subscriptions are named; the built-in one when empty
	Models               []index.ModelRow // the largest first on the view of a subscription
	Line                 timeline         // of the charts beside the figures
	Hours                []index.Group    // range readings for the subscription heatmap
	Usage                []point          // along the line
	ModelDays            []modelDay
	SpeedDays            []index.SpeedDay
	Expected             *index.ExpectedValue
	Cycle                *index.QuotaCycle
	Ledger               []index.LedgerEntry
	Profiles             []index.Source
	Found                []index.Found // the subscriptions that this computer shows signs of
	Fresh                []string      // those that the owner has not met yet, with a check that is off
	Now                  time.Time
	Quota                []quota.State
	QuotaOffers          []index.QuotaOfferView // the checks that adapters bring, on or off
	Settings             meter.Preferences
	GoKeys               []string                   // variables that hold a key for OpenCode Go
	QuotaAction          func(...index.QuotaAction) // all that one press on a switch asks for
	SaveNotices          func(func(*meter.Notices))
	AtLogin              bool       // the app starts when the user logs in
	SetAtLogin           func(bool) // nil where the app cannot
	Refreshing           bool       // a refresh that the user asked for is under way
	Refresh              func()     // reads the logs and asks for the quotas anew
	Aliases              map[string]string
	Routes               []index.Route
	Select               Selection
	Going                *Selection // the page whose figures are on their way
	Checked, From, Until time.Time
	Notice               string // gaps in the records, in words
	Broken               string // settings that could not be read or kept, in words
	Total, Previous      stats
	Days                 []point // every day on record and at least 84, today last
	Windows              []Allowance
	Observations         []index.ObservationView // what is left where no window counts it
	Weekly               *index.Weekly
}
