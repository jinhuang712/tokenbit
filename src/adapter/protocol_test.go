package adapter

import (
	"errors"
	"strings"
	"testing"
)

const usageEnd = `{"type":"done","mode":"incremental","complete":true}` + "\n"

func TestAnAnswerCountsOnlyWhole(t *testing.T) {
	line := `{"type":"usage","id":"a","at":"2026-01-02T03:04:05Z","input_tokens":10,"output_tokens":2}` + "\n"
	got, err := decodeUsage(acmeManifest(), []byte(line+"\n"+usageEnd))
	if err != nil || len(got.Events) != 1 || got.Events[0].Total != 12 || !got.Complete {
		t.Fatalf("%+v %v", got, err)
	}
	for name, data := range map[string]string{
		"nothing": "", "no end": line, "cut off": line + usageEnd[:20], "something after the end": usageEnd + line, "two ends": usageEnd + usageEnd,
		"no JSON": "hello me@example.com\n" + usageEnd, "a list": "[]\n" + usageEnd, "no type": "{}\n" + usageEnd,
		"a type of another request": `{"type":"profile"}` + "\n" + usageEnd,
		"an unknown field":          strings.Replace(line, `"id"`, `"prompt":"x","id"`, 1) + usageEnd,
		"text for a figure":         strings.Replace(line, "10", `"me@example.com"`, 1) + usageEnd,
		"an endless line":           `{"type":"usage","id":"` + strings.Repeat("x", maxLine) + `"}` + "\n" + usageEnd,
	} {
		_, err := decodeUsage(acmeManifest(), []byte(data))
		if !errors.Is(err, ErrProtocol) || strings.Contains(err.Error(), "example") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestLinesGoByTheNamesOfTheManifest(t *testing.T) {
	got, err := decodeDiscovery(acmeManifest(), []byte(`{"type":"connection","client":"codex","connection":"c","provider":"cloud"}
{"type":"connection","builtin_client":"opencode","connection":"c","provider":"anthropic"}
{"type":"connection","client":"app","builtin_client":"opencode","connection":"c"}
{"type":"done"}`))
	if err != nil || len(got.Connections) != 3 {
		t.Fatal(got, err)
	}
	c := got.Connections
	if c[0].Client != "ext.acme.codex" || c[0].Provider != "ext.acme.cloud" || c[1].Client != "opencode" || c[1].Provider != "anthropic" {
		t.Fatalf("%+v", c)
	}
	if NewSanitizer(acmeManifest()).about(c[2].Client) {
		t.Fatal("a line about two clients at once")
	}
}
