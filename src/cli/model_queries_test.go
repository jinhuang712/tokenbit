package cli

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/pages"
)

func TestModelQueries(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 3, 0, 111222333, time.Local)
	for _, cmd := range []string{"models --group-by total", "models --group-by session", "models --from 2026-01-02T04:00:00.0001Z", "usage --group-by route"} {
		if _, err := parse(strings.Fields(cmd), now); err == nil {
			t.Error("accepted", cmd)
		}
	}
	cli, err := parse(strings.Fields("models --subscription chatgpt --json"), now)
	view := pages.Request(pages.Selection{Page: "models", Period: "7d", Subscription: "chatgpt"}, now)
	if err != nil || view.Command != cli.Command || view.Group != cli.Group || view.Subscription != cli.Subscription ||
		!view.From.Equal(index.Midnight(now).AddDate(0, 0, -6)) || !view.Until.Equal(now.Truncate(time.Millisecond)) {
		t.Fatal(view, cli, err)
	}
	billing := pages.Request(pages.Selection{Page: "models", Period: "month"}, now)
	if !billing.BillingPeriod || billing.Group != "model" {
		t.Fatal(billing)
	}
}

func TestGoPlanNamesItsSubscription(t *testing.T) {
	q, err := parse(strings.Fields("economics --account work --go-plan go-plus --go-model glm-5.3"), time.Now())
	if err != nil || q.Subscription != "opencode-go" || !slices.Contains(meter.GoModels(q.GoPlan), "glm-5.3") {
		t.Fatal(q, err)
	}
}
