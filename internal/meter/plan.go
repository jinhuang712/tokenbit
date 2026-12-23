package meter

import "maps"

// No service reports which plan a subscription is on, and only OpenCode Go
// publishes limits in dollars, so its plan is the one worth recording.
const planSubscription = "opencode-go"

// GoWeeklyPart is the part of a monthly Go limit that one week may use.
const GoWeeklyPart = .5

// ValidPlan reports a plan whose limits are known.
func ValidPlan(subscription, plan string) bool {
	return subscription == planSubscription && goAllowancePlan(plan) >= 0
}

// GoMonthlyLimit is the published monthly USD of a plan spent on one model.
func GoMonthlyLimit(plan, model string) (float64, bool) {
	p := goAllowancePlan(plan)
	limits, ok := goMonthlyUSD[model]
	if p < 0 || !ok {
		return 0, false
	}
	return limits[p], true
}

// SetPlan records the plan of a subscription and returns the plans from
// before and after. An empty plan removes it.
func SetPlan(dir, subscription, plan string) (before, after map[string]string, err error) {
	if subscription != planSubscription || plan != "" && !ValidPlan(subscription, plan) {
		return nil, nil, ErrSettings
	}
	err = editPreferences(dir, func(p *Preferences) error {
		before, after = maps.Clone(p.Plans), maps.Clone(p.Plans)
		if after == nil {
			after = map[string]string{}
		}
		if plan == "" {
			delete(after, subscription)
		} else {
			after[subscription] = plan
		}
		p.Plans = after
		return nil
	})
	return before, after, err
}
