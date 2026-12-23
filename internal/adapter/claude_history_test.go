package adapter

import (
	"errors"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

func TestClaudeHistory(t *testing.T) {
	samples, err := ClaudeHistory(strings.NewReader(`{
		"version": 2,
		"samples": [
			{"t": 1797622810104, "org": "A1234567-1234-4321-8123-123456789abc", "u": {"fh": 0, "sd": 27.5, "xu": 13}},
			{"t": 1797622810105, "org": "a1234567-1234-4321-8123-123456789abc", "u": {"fh": 100, "sd": null}},
			{"t": 1797622810106, "org": "b1234567-1234-4321-8123-123456789abc", "u": {"sd": 3.5}},
			{"t": 1797622810107, "org": null, "u": {"fh": 75}},
			{"t": 1797622810108, "u": {"fh": 80}},
			{"t": 1797622810109, "org": "b1234567-1234-4321-8123-123456789abc", "u": {"xu": {"kind": "ignored"}}}
		]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	first := "org-" + meter.Hash("a1234567-1234-4321-8123-123456789abc")
	second := "org-" + meter.Hash("b1234567-1234-4321-8123-123456789abc")
	want := []struct {
		account string
		period  string
		minutes int64
		at      int64
		used    float64
	}{
		{first, "5h", 300, 1797622810104, 0},
		{first, "weekly", 10080, 1797622810104, 27.5},
		{first, "5h", 300, 1797622810105, 100},
		{second, "weekly", 10080, 1797622810106, 3.5},
	}
	if len(samples) != len(want) {
		t.Fatalf("got %d samples, want %d", len(samples), len(want))
	}
	for i, got := range samples {
		w := want[i]
		if !got.Valid() || got.Client != "claude-desktop" || got.Subscription != "claude" ||
			got.Pool != "claude" || got.Origin != "claude_history" || got.Profile != "" ||
			got.Account != w.account || got.Period != w.period || got.Minutes != w.minutes ||
			got.AsOf.Location() != time.UTC || got.AsOf.UnixMilli() != w.at || *got.Used != w.used ||
			!got.Reset.IsZero() || got.Fixed {
			t.Errorf("sample %d has unexpected fields: %+v", i, got)
		}
	}
}

func TestClaudeHistoryRejectsInvalidSnapshot(t *testing.T) {
	const org = `"org":"a1234567-1234-4321-8123-123456789abc"`
	const good = `{"t":1797622810104,` + org + `,"u":{"fh":20}}`
	for _, tc := range []struct {
		name string
		json string
	}{
		{"unsupported version", `{"version":1,"samples":[]}`},
		{"absent samples", `{"version":2}`},
		{"null samples", `{"version":2,"samples":null}`},
		{"invalid samples", `{"version":2,"samples":{}}`},
		{"truncated", `{"version":2,"samples":[` + good},
		{"trailing data", `{"version":2,"samples":[` + good + `]} null`},
		{"missing usage", `{"version":2,"samples":[{"t":1797622810104,` + org + `}]}`},
		{"wrong usage type", `{"version":2,"samples":[{"t":1797622810104,` + org + `,"u":3}]}`},
		{"unsafe organization", `{"version":2,"samples":[{"t":1797622810104,"org":"private-input","u":{"fh":27}}]}`},
		{"invalid timestamp", `{"version":2,"samples":[{"t":9223372036854775807,` + org + `,"u":{"fh":80}}]}`},
		{"missing timestamp", `{"version":2,"samples":[{` + org + `,"u":{"fh":80}}]}`},
		{"negative percentage", `{"version":2,"samples":[{"t":1797622810104,` + org + `,"u":{"fh":-0.1}}]}`},
		{"partially valid snapshot", `{"version":2,"samples":[` + good + `,{"t":1797622810105,` + org + `,"u":{"sd":100.1}}]}`},
		{"wrong percentage type", `{"version":2,"samples":[{"t":1797622810104,` + org + `,"u":{"sd":"private-input"}}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			samples, err := ClaudeHistory(strings.NewReader(tc.json))
			if err == nil || len(samples) != 0 {
				t.Fatalf("unexpected invalid snapshot result: %v, %v", samples, err)
			}
			if strings.Contains(err.Error(), "private-input") || strings.Contains(err.Error(), "a1234567") {
				t.Fatalf("error leaked a raw value: %v", err)
			}
		})
	}
}

func TestClaudeHistoryReadFailures(t *testing.T) {
	const document = `{"version":2,"samples":[]}`
	atLimit := document + strings.Repeat(" ", maxClaudeHistoryBytes-len(document))
	if samples, err := ClaudeHistory(strings.NewReader(atLimit)); len(samples) != 0 || err != nil {
		t.Fatalf("empty history at size limit: %v, %v", samples, err)
	}
	if samples, err := ClaudeHistory(strings.NewReader(atLimit + " ")); len(samples) != 0 || err == nil {
		t.Fatalf("oversized history: %v, %v", samples, err)
	}
	if samples, err := ClaudeHistory(iotest.ErrReader(errors.New("private-input"))); len(samples) != 0 || err == nil || strings.Contains(err.Error(), "private-input") {
		t.Fatalf("reader failure: %v, %v", samples, err)
	}
}
