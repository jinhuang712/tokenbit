package main

import (
	"os"
	"regexp"
	"testing"
)

// The codes are spread over the readers of every client, so a new one would
// otherwise go unnoticed until a person reads that something failed.
func TestEveryQuotaCodeHasWords(t *testing.T) {
	known := map[string]bool{}
	for _, message := range quotaMessages {
		if known[message.key] {
			t.Error("twice:", message.key)
		}
		known[message.key] = true
	}
	code := regexp.MustCompile(`(?:Result\{(?:Subject: \w+, )?Code: |return "", )"([a-z_]+)"`)
	files, err := os.ReadDir("internal/quota")
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, f := range files {
		data, err := os.ReadFile("internal/quota/" + f.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range code.FindAllStringSubmatch(string(data), -1) {
			found++
			if !known[m[1]] {
				t.Errorf("%s returns %s", f.Name(), m[1])
			}
		}
	}
	if found < 10 {
		t.Fatal("the codes are written in another way now")
	}
}
