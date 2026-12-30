package adapter

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

func claudeRouteLine(provider, credential string) string {
	return fmt.Sprintf(`{"type":"api-request-route","provider":%q,"credential":%q}`+"\n", provider, credential)
}

func claudeAnswer(id string, second int) string {
	return fmt.Sprintf(`{"type":"assistant","sessionId":"s","timestamp":"2026-12-19T12:00:%02dZ","message":{"id":%q,"model":"deepseek-v4.1-flash","usage":{"input_tokens":5,"output_tokens":1}}}`+"\n", second, id)
}

func claudeRefusal(second int) string {
	at := time.Date(2026, 12, 19, 12, 0, second, 0, time.UTC)
	return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"sessionId":"s","isApiErrorMessage":true,"message":{"model":"<synthetic>"},"quotaLimits":{"status":"rejected","rateLimitType":"five_hour","resetsAt":%d}}`+"\n", at.Format(time.RFC3339), at.Add(time.Hour).Unix())
}

func routeOf(e meter.Event) ClaudeRoute { return ClaudeRoute{e.Provider, e.Connection} }

func TestClaudeRouteNames(t *testing.T) {
	api, own := ClaudeRoute{"anthropic", "anthropic-api"}, ClaudeRoute{"anthropic", "anthropic-other"}
	for _, c := range []struct {
		provider, credential string
		want                 ClaudeRoute
	}{
		{"", "", ClaudeLogin}, {"unrecorded", "unrecorded", ClaudeLogin}, {"", "login", ClaudeLogin}, {"Unrecorded", "none", ClaudeLogin},
		{"anthropic", "", ClaudeLogin}, {"Anthropic", "Login", ClaudeLogin}, {"anthropic", "none", ClaudeLogin}, {"anthropic", "unrecorded", ClaudeLogin},
		{"anthropic", "key", api}, {"anthropic", "apiKey", api}, {"ANTHROPIC", "api_key", api}, {"anthropic", "API-Key", api},
		{"anthropic", "helper", own},
		{"customEndpoint", "key", claudeCustom}, {"custom-endpoint", "login", claudeCustom}, {"CUSTOM_ENDPOINT", "", claudeCustom}, {"custom", "x", claudeCustom},
		{"bedrock", "", claudeBedrock}, {"amazon-bedrock", "", claudeBedrock}, {"AWS-Bedrock", "key", claudeBedrock},
		{"vertex", "", claudeVertex}, {"google-vertex", "", claudeVertex}, {"vertex-ai", "", claudeVertex},
		{"foundry", "", claudeFoundry}, {"azure-foundry", "", claudeFoundry}, {"Azure", "", claudeFoundry},
		{"somebody", "login", ClaudeOther}, {"", "key", ClaudeOther}, {"unrecorded", "key", ClaudeOther}, {"", "helper", ClaudeOther},
	} {
		batch, state, err := ClaudeWithRoute(t.Context(), strings.NewReader(claudeRouteLine(c.provider, c.credential)+claudeAnswer("a", 1)), 0, 0, ClaudeState{})
		if err != nil || len(batch.Events) != 1 || len(batch.Gaps) != 0 {
			t.Fatal(batch, err)
		}
		if got := routeOf(batch.Events[0]); got != c.want || state.Route != c.want || state.Summary != (ClaudeRouteSummary{Route: c.want}) {
			t.Errorf("%s/%s: %+v, state %+v, want %+v", c.provider, c.credential, got, state, c.want)
		}
	}
}

func TestClaudeRouteKeepsNoWordOfTheLog(t *testing.T) {
	const address, helper = "https://private.example/v1", "private-helper"
	input := claudeRouteLine(address, helper) + claudeAnswer("a", 1) + claudeRouteLine("anthropic", helper) + claudeAnswer("b", 2) + claudeRouteLine("customEndpoint", address) + claudeAnswer("c", 3)
	batch, state, err := ClaudeWithRoute(t.Context(), strings.NewReader(input), 0, 0, ClaudeState{})
	if err != nil || len(batch.Events) != 3 {
		t.Fatal(batch, err)
	}
	past, err := ScanClaudePrefix(t.Context(), strings.NewReader(input), ClaudeRoute{})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal([]any{batch, state, past})
	if err != nil || strings.Contains(string(data), "private") {
		t.Fatalf("a word of the log got out: %s %v", data, err)
	}
	if got := routeOf(batch.Events[0]); got != ClaudeOther {
		t.Fatal(got)
	}
}

func TestClaudeRouteSwitchesInOrderAndAcrossReads(t *testing.T) {
	rows := []string{
		claudeAnswer("before", 1), claudeRouteLine("customEndpoint", "key"), claudeAnswer("custom", 2),
		`{"type":"api-request-route","provider":{"odd":1},"credential":null}` + "\n", claudeAnswer("odd", 3),
		`{"type":"user","message":{"content":"api-request-route"}}` + "\n", claudeAnswer("quoted", 4),
		claudeRouteLine("anthropic", "login"), claudeAnswer("after", 5),
	}
	want := []ClaudeRoute{ClaudeLogin, claudeCustom, ClaudeOther, ClaudeOther, ClaudeLogin}
	check := func(what string, events []meter.Event, state ClaudeState) {
		t.Helper()
		for i, e := range events {
			if routeOf(e) != want[i] {
				t.Errorf("%s: answer %d went %+v, want %+v", what, i, routeOf(e), want[i])
			}
		}
		if len(events) != len(want) || state.Route != ClaudeLogin || state.Summary != (ClaudeRouteSummary{Multiple: true}) {
			t.Errorf("%s: %d events, %+v", what, len(events), state)
		}
	}
	whole, state, err := ClaudeWithRoute(t.Context(), strings.NewReader(strings.Join(rows, "")), 0, 0, ClaudeState{})
	if err != nil {
		t.Fatal(err)
	}
	check("one read", whole.Events, state)
	// Each row alone, so that a read can also hold nothing but a route.
	var events []meter.Event
	var offset, line int64
	state = ClaudeState{}
	for _, row := range rows {
		part, next, err := ClaudeWithRoute(t.Context(), strings.NewReader(row), offset, line, state)
		if err != nil {
			t.Fatal(err)
		}
		events, offset, line, state = append(events, part.Events...), part.Offset, part.Line, next
	}
	check("row by row", events, state)
	if offset != whole.Offset || line != whole.Line {
		t.Error(offset, line)
	}
	plain, err := Claude(t.Context(), strings.NewReader(rows[0]), 0, 0)
	if err != nil || routeOf(plain.Events[0]) != ClaudeLogin {
		t.Fatal(plain, err)
	}
	seeded, state, err := ClaudeWithRoute(t.Context(), strings.NewReader(rows[0]), 0, 0, ClaudeState{Route: claudeBedrock})
	if err != nil || routeOf(seeded.Events[0]) != claudeBedrock || state.Summary != (ClaudeRouteSummary{Route: claudeBedrock}) {
		t.Fatal(seeded, state, err)
	}
}

func TestClaudeRefusalsCountOnlyThroughTheLogin(t *testing.T) {
	input := claudeRefusal(1) + claudeRouteLine("customEndpoint", "key") + claudeRefusal(2) + claudeRouteLine("anthropic", "key") + claudeRefusal(3) + claudeRouteLine("anthropic", "login") + claudeRefusal(4)
	batch, _, err := ClaudeWithRoute(t.Context(), strings.NewReader(input), 0, 0, ClaudeState{})
	if err != nil {
		t.Fatal(err)
	}
	past, err := ScanClaudePrefix(t.Context(), strings.NewReader(input), ClaudeRoute{})
	if err != nil {
		t.Fatal(err)
	}
	for what, got := range map[string][]meter.LimitRejection{"live": batch.Rejections, "past": past.Rejections} {
		if len(got) != 2 || got[0].AsOf.Second() != 1 || got[1].AsOf.Second() != 4 {
			t.Errorf("%s: %+v", what, got)
		}
	}
	if past, err = ScanClaudePrefix(t.Context(), strings.NewReader(claudeRefusal(1)), claudeCustom); err != nil || past.Rejections != nil {
		t.Fatal("a subagent of a custom endpoint", past, err)
	}
}

func TestClaudePrefixTellsWhetherToReadAgain(t *testing.T) {
	custom, login := claudeRouteLine("customEndpoint", "key"), claudeRouteLine("anthropic", "login")
	for _, c := range []struct {
		name, input string
		want        ClaudeState
		again       bool
	}{
		{"no route", claudeAnswer("a", 1) + claudeRefusal(2), ClaudeState{Route: ClaudeLogin}, false},
		{"login", login + claudeAnswer("a", 1), ClaudeState{ClaudeLogin, ClaudeRouteSummary{Route: ClaudeLogin}}, false},
		{"custom endpoint", custom + custom, ClaudeState{claudeCustom, ClaudeRouteSummary{Route: claudeCustom}}, true},
		{"back to the login", custom + claudeAnswer("a", 1) + login, ClaudeState{ClaudeLogin, ClaudeRouteSummary{Multiple: true}}, true},
		{"key of Anthropic", claudeRouteLine("anthropic", "key"), ClaudeState{ClaudeRoute{"anthropic", "anthropic-api"}, ClaudeRouteSummary{Route: ClaudeRoute{"anthropic", "anthropic-api"}}}, true},
		{"a row cut off", login + strings.TrimSpace(custom), ClaudeState{ClaudeLogin, ClaudeRouteSummary{Route: ClaudeLogin}}, false},
		{"a row that is too long", strings.Replace(custom, "{", `{"x":"`+strings.Repeat("x", chatMaxLine)+`",`, 1), ClaudeState{Route: ClaudeLogin}, false},
	} {
		past, err := ScanClaudePrefix(t.Context(), strings.NewReader(c.input), ClaudeRoute{})
		if err != nil || past.ClaudeState != c.want || past.NeedsReplay != c.again {
			t.Errorf("%s: %+v %v", c.name, past, err)
		}
		batch, state, err := ClaudeWithRoute(t.Context(), strings.NewReader(c.input), 0, 0, ClaudeState{})
		if len(batch.Events) != 0 {
			past.Answer()
		}
		if err != nil || state != past.ClaudeState {
			t.Errorf("%s: a full read says %+v, the scan %+v", c.name, state, past.ClaudeState)
		}
	}
}

func TestMergeClaudeJoinsRoutesWhateverTheUsageSays(t *testing.T) {
	at := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	part := func(route ClaudeRoute, unmeasured bool) meter.Event {
		return meter.Event{Client: "claude", At: at, Revised: at, Provider: route.Provider, Connection: route.Connection, NoUsage: unmeasured}
	}
	for _, unmeasured := range []bool{false, true} {
		for _, c := range []struct {
			name  string
			parts []ClaudeRoute
			want  ClaudeRoute
		}{
			{"one route", []ClaudeRoute{claudeCustom, claudeCustom}, claudeCustom},
			{"named later", []ClaudeRoute{{}, claudeCustom}, claudeCustom},
			{"not named later", []ClaudeRoute{claudeCustom, {}}, claudeCustom},
			{"two routes", []ClaudeRoute{ClaudeLogin, claudeCustom}, claudeConflicting},
			{"two connections", []ClaudeRoute{ClaudeLogin, {"anthropic", "anthropic-api"}}, claudeConflicting},
			{"a conflict stays", []ClaudeRoute{ClaudeLogin, claudeCustom, ClaudeLogin, ClaudeLogin}, claudeConflicting},
			{"a conflict wins", []ClaudeRoute{ClaudeLogin, claudeConflicting}, claudeConflicting},
		} {
			joined := part(c.parts[0], false)
			for _, next := range c.parts[1:] {
				MergeClaude(&joined, part(next, unmeasured))
			}
			if routeOf(joined) != c.want || joined.NoUsage {
				t.Errorf("%s, unmeasured %t: %+v", c.name, unmeasured, joined)
			}
		}
	}
}

func TestClaudeAnswersCountForTheSummary(t *testing.T) {
	custom, login := claudeRouteLine("customEndpoint", "key"), claudeRouteLine("anthropic", "login")
	none, several := ClaudeRouteSummary{}, ClaudeRouteSummary{Multiple: true}
	for _, c := range []struct {
		name  string
		start ClaudeRoute
		rows  []string
		want  ClaudeRouteSummary
	}{
		{"no answer", claudeCustom, []string{claudeRefusal(1), `{"type":"user"}` + "\n"}, none},
		{"an answer without a name", ClaudeRoute{}, []string{claudeAnswer("a", 1)}, ClaudeRouteSummary{Route: ClaudeLogin}},
		{"an answer that started elsewhere", claudeCustom, []string{claudeAnswer("a", 1)}, ClaudeRouteSummary{Route: claudeCustom}},
		{"an answer before the name", ClaudeRoute{}, []string{claudeAnswer("a", 1), custom}, several},
		{"no answer before the name", ClaudeRoute{}, []string{custom, claudeAnswer("a", 1)}, ClaudeRouteSummary{Route: claudeCustom}},
		{"started elsewhere, then the login", claudeCustom, []string{claudeAnswer("a", 1), login, claudeAnswer("b", 2)}, several},
	} {
		_, state, err := ClaudeWithRoute(t.Context(), strings.NewReader(strings.Join(c.rows, "")), 0, 0, ClaudeState{Route: c.start})
		if err != nil || state.Summary != c.want {
			t.Errorf("%s: %+v %v", c.name, state, err)
		}
	}
}
