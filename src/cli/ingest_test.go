package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
)

// ingest hands lines over to the adapter "mine".
func ingest(t *testing.T, lines string) *spoken {
	t.Helper()
	s := &spoken{args: []string{"--adapter", "mine"}}
	s.code = runIngest(t.Context(), s.args, strings.NewReader(lines), json.NewEncoder(&s.out), &s.diag)
	return s
}

func TestIngestNeverRepeatsWhatItWasGiven(t *testing.T) {
	data := t.TempDir()
	t.Setenv("TOKENBIT_DATA_DIR", data)
	anAdapter(t, data, "mine")
	const end = `{"type":"done","mode":"incremental","complete":true}`
	for _, line := range []string{
		`{"type":"usage","client":"app","secret-person@example.com":1}`, `{"type":"usage","client":"app","id":{"secret-person":1}}`, `{"type":"secret-person"}`, `secret-person`,
	} {
		s := ingest(t, line+"\n"+end)
		if s.code != exitError || !strings.Contains(s.out.String(), "invalid_protocol") || strings.Contains(s.out.String()+s.diag.String(), "secret") {
			t.Errorf("%s: %d %s %s", line, s.code, s.out.String(), s.diag.String())
		}
	}
	ingest(t, `{"type":"usage","client":"app","id":"1","at":"2026-01-02T03:04:05Z","model":"C:/Users/secret-person/.ssh/id_rsa",`+
		`"connection":"Users/secret-person/private/key","version":"C:/Users/secret-person/v"}`+"\n"+end).answer(t, exitOK).want(t, map[string]any{"events": 1.0})
	files, err := adapter.InboxFiles(data)
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	if text := fileOf(t, filepath.Join(data, adapter.InboxDir, files[0])); bytes.Contains(text, []byte("secret")) {
		t.Fatal(string(text))
	}
}

// Whoever started it without any input can still leave it.
func TestIngestCanBeInterrupted(t *testing.T) {
	data := t.TempDir()
	t.Setenv("TOKENBIT_DATA_DIR", data)
	anAdapter(t, data, "mine")
	in, keep := io.Pipe()
	defer func() { _ = keep.Close() }()
	ctx, stop := context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, stop)
	ended := make(chan struct{})
	s := &spoken{args: []string{"--adapter", "mine"}}
	go func() {
		defer close(ended)
		s.code = runIngest(ctx, s.args, in, json.NewEncoder(&s.out), &s.diag)
	}()
	select {
	case <-ended:
		s.answer(t, exitCanceled).want(t, map[string]any{"error": "canceled"})
	case <-time.After(10 * time.Second):
		t.Fatal("it waits for its input")
	}
}
