package desktop

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/pages"
)

func TestTheWriterRestsWhileNobodyLooks(t *testing.T) {
	dir := t.TempDir()
	writer, err := index.Open(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = writer.Close() }()
	reader, err := index.Open(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	hidden := make(chan bool, 1)
	d := newLoop(writer, reader, channels{visibility: hidden})
	look := func(away bool) {
		hidden <- away
		if query, err := d.stepEvent(t.Context()); err != nil || query == away {
			t.Fatal("a window out of sight needs no figures", query, err)
		}
	}

	// The first reading is under way: the loop goes on, and the last word counts.
	ctx, stop := context.WithCancel(t.Context())
	read, done := make(chan struct{}), make(chan struct{})
	go func() { defer close(done); d.rest.follow(ctx, read) }()
	look(true)
	look(false)
	look(true)
	if len(d.rest.turns) != 1 {
		t.Fatal("the writer rests before it has read everything")
	}
	close(read)
	for len(d.rest.turns) > 0 {
		time.Sleep(time.Millisecond)
	}
	stop()
	<-done
}

func TestTheSettingsDoNotWaitForAWrite(t *testing.T) {
	dir := t.TempDir()
	writer, err := index.Open(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = writer.Close() }()
	reader, err := index.Open(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	d := newLoop(writer, reader, channels{})
	d.sel, d.report.Found = pages.Selection{Page: "config"}, []index.Found{{Subscription: "opencode-go"}}
	ctx, stop := context.WithCancel(t.Context())
	served := make(chan struct{})
	go func() { defer close(served); serve(ctx, writer, d.seen) }()
	defer func() { stop(); <-served }()

	other, err := sql.Open("sqlite", filepath.Join(dir, "usage-v3.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Close() }()
	other.SetMaxOpenConns(1)
	if _, err = other.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	met := make(chan struct{})
	go func() { defer close(met); d.meet() }()
	select {
	case <-met:
	case <-time.After(2 * time.Second):
		t.Fatal("the page waits for a write that is under way")
	}
	if !slices.Equal(d.fresh, []string{"opencode-go"}) {
		t.Fatal("the page marks what is new", d.fresh)
	}
	d.sel.Page = ""
	if d.meet(); len(d.fresh) != 0 {
		t.Fatal("the mark goes with the page, before the index knows", d.fresh)
	}
	if _, err = other.ExecContext(ctx, "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	for seen := 0; seen == 0; time.Sleep(5 * time.Millisecond) {
		if err = other.QueryRowContext(ctx, "SELECT count(*) FROM metadata WHERE key='seen_subscriptions' AND value LIKE '%opencode-go%'").Scan(&seen); err != nil {
			t.Fatal("the index never learns of it:", err)
		}
	}
}
