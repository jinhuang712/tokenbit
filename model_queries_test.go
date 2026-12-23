package main

import (
	"strings"
	"testing"
	"time"
)

func TestModelQueries(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 3, 0, 111222333, time.Local)
	for _, cmd := range []string{"models --group-by total", "models --group-by session", "models --from 2026-01-02T04:00:00.0001Z", "usage --group-by route"} {
		if _, err := parse(strings.Fields(cmd), now); err == nil {
			t.Error("accepted", cmd)
		}
	}
	cli, err := parse(strings.Fields("models --subscription chatgpt --json"), now)
	view := screenRequest(selection{Page: "models", Period: "7d", Subscription: "chatgpt"}, now)
	if err != nil || view.Command != cli.Command || view.Group != cli.Group || view.Subscription != cli.Subscription ||
		!view.From.Equal(midnight(now).AddDate(0, 0, -6)) || !view.Until.Equal(now.Truncate(time.Millisecond)) {
		t.Fatal(view, cli, err)
	}
	cycle := screenRequest(selection{Page: "models", Period: "month"}, now)
	if !cycle.BillingPeriod || cycle.Group != "model" {
		t.Fatal(cycle)
	}
}
