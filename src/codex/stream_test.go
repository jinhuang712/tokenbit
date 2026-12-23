package codex

import (
	"fmt"
	"strings"
	"testing"
)

func TestDelta(t *testing.T) {
	tokens := func(n int64) *Tokens { return &Tokens{Input: n, Total: n} }
	for _, start := range []bool{true, false} {
		c := Cursor{}
		var sum int64
		for _, pair := range [][2]int64{{10000, 10000}, {12000, 2000}, {12000, 2000}, {10000, 10000}, {12000, 2000}} {
			if !start && c.Previous == nil {
				pair[1] = 20
			}
			if d, ok := c.delta(tokens(pair[0]), tokens(pair[1])); ok {
				sum += d.Total
			}
		}
		if start && sum != 12000 || !start && sum != 2000 || c.Reasons["counter_rollback"] != 1 {
			t.Fatal(start, sum, c)
		}
	}
}
func TestForkAndPartial(t *testing.T) {
	start := `{"type":"session_meta","payload":{"id":"b","forked_from_id":"a","subagent_history_start_ordinal":1}}` + "\n"
	row := func(id string) string {
		return fmt.Sprintf(`{"timestamp":"2026-01-02T12:00:00Z","type":"token_usage_record","payload":{"response_id":"%s","usage":{"input_tokens":4,"output_tokens":1,"total_tokens":5}}}`+"\n", id)
	}
	data := start + row("inherited") + row("ok") + row("other")
	c := Cursor{}
	first, err := c.Read(t.Context(), strings.NewReader(data[:len(data)-2]), nil)
	if err != nil || len(first) != 1 || first[0].Identity != "r:"+Hash("ok") || !c.Partial {
		t.Fatal(err, c)
	}
	next, err := c.Read(t.Context(), strings.NewReader(data[c.Offset:]), nil)
	if err != nil || len(next) != 1 || first[0].Identity == next[0].Identity || c.Partial || int(c.Offset) != len(data) {
		t.Fatal(err, c)
	}
}
