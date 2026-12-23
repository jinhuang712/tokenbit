package main

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

type priceDoc struct {
	Error  string            `json:"error"`
	Local  []pricePerMillion `json:"local"`
	Built  []pricePerMillion `json:"built_in"`
	Before []pricePerMillion `json:"before"`
	After  []pricePerMillion `json:"after"`
}

func priceCLI(t *testing.T, line string) (priceDoc, int) {
	t.Helper()
	var out bytes.Buffer
	code := runQuery(t.Context(), strings.Fields(line), &out, io.Discard)
	var doc priceDoc
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(line, err, out.String())
	}
	return doc, code
}

func TestPriceCommand(t *testing.T) {
	t.Setenv("TOKENBIT_DATA_DIR", t.TempDir())
	doc, code := priceCLI(t, "price set --model new-model --input 1.5 --output 7.5 --cache-read 0.075 --from 2026-12-01")
	if code != exitOK || len(doc.Before) != 0 || len(doc.After) != 1 || doc.After[0].Input != 1.5 || *doc.After[0].Read != .075 || doc.After[0].Write != nil {
		t.Fatal(doc, code)
	}
	doc, code = priceCLI(t, "price set --json --model new-model --input 3 --output 15 --above-input 100000 --from 2026-12-01")
	if code != exitOK || len(doc.Before) != 1 || len(doc.After) != 2 || doc.After[1].Above != 100000 {
		t.Fatal(doc, code)
	}
	if doc, _ = priceCLI(t, "price list --model new-model"); len(doc.Local) != 2 || len(doc.Built) != 0 {
		t.Fatal(doc)
	}
	if doc, _ = priceCLI(t, "price"); len(doc.Local) != 2 || len(doc.Built) == 0 {
		t.Fatal(doc)
	}
	if doc, code = priceCLI(t, "price remove --model new-model"); code != exitOK || len(doc.Before) != 2 || len(doc.After) != 0 {
		t.Fatal(doc, code)
	}
}

func TestPriceCommandRejects(t *testing.T) {
	t.Setenv("TOKENBIT_DATA_DIR", t.TempDir())
	for _, line := range []string{
		"price drop", "price set", "price remove", "price list --input 1",
		"price set --model m --input 1 --output 2",
		"price set --model m --input 0 --output 2 --from 2026-12-01",
		"price set --model m --input NaN --output 2 --from 2026-12-01",
		"price set --model m --input 0.0001 --output 2 --from 2026-12-01",
		"price set --model m --input 1 --output 2 --from 2026-12-01 --until 2026-12-01",
		"price set --model m --input 1 --output 2 --from 2026-12-01 --above-input -1",
		"price remove --model m",
	} {
		if doc, code := priceCLI(t, line); code != exitInvalidArg || doc.Error != "invalid_arguments" {
			t.Errorf("%s: %d %s", line, code, doc.Error)
		}
	}
	if doc, _ := priceCLI(t, "price"); len(doc.Local) != 0 {
		t.Fatal("a rejected command left a price", doc.Local)
	}
	if _, code := priceCLI(t, "price --help"); code != exitOK {
		t.Fatal("no help")
	}
}
