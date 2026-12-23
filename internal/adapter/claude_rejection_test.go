package adapter

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestClaudeStructuredLimitEnvelope(t *testing.T) {
	now := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)
	row := fmt.Sprintf(`{"type":"assistant","timestamp":%q,"sessionId":"private","isApiErrorMessage":true,"message":{"model":"<synthetic>"},"quotaLimits":{"status":"rejected","rateLimitType":"five_hour","resetsAt":%d,"overageResetsAt":42}}`, now.Format(time.RFC3339), now.Add(time.Hour).Unix())
	// Credible-looking data in tool output, user input and other error kinds
	// must never become quota observations.
	for _, bad := range []string{
		strings.Replace(row, `"assistant"`, `"user"`, 1),
		strings.Replace(row, `true`, `false`, 1),
		strings.Replace(row, `"rejected"`, `"allowed"`, 1),
		strings.Replace(row, `"resetsAt"`, `"elsewhere"`, 1),
		strings.Replace(row, `"five_hour"`, `"unknown"`, 1),
		strings.Replace(row, fmt.Sprint(now.Add(time.Hour).Unix()), fmt.Sprint(now.Add(time.Hour).UnixMilli()), 1),
		strings.Replace(row, fmt.Sprint(now.Add(time.Hour).Unix()), fmt.Sprint(now.Add(6*time.Hour).Unix()), 1),
		`{"type":"progress","data":{"message":` + row + `}}`,
	} {
		got, e := Claude(t.Context(), strings.NewReader(bad+"\n"), 0, 0)
		if e != nil || len(got.Rejections) != 0 || len(got.Events) != 0 {
			t.Fatal(e, got)
		}
	}
	for _, suffix := range []string{"", "\n"} {
		b, err := Claude(t.Context(), strings.NewReader(row+suffix), 0, 0)
		if err != nil || len(b.Events) != 0 || b.Partial != (suffix == "") || len(b.Rejections) != len(suffix) {
			t.Fatal(b, err)
		}
		if suffix != "" && !b.Rejections[0].Reset.Equal(now.Add(time.Hour)) {
			t.Fatal(b.Rejections)
		}
	}
	// Optional quota fields of an unexpected type must not drop valid charges.
	charged := `{"type":"assistant","timestamp":"2026-12-19T08:00:00Z","isApiErrorMessage":{},"quotaLimits":"bad","message":{"model":"normal","id":"m","usage":{"input_tokens":7,"output_tokens":2}}}`
	b, err := Claude(t.Context(), strings.NewReader(charged+"\n"), 0, 0)
	if err != nil || len(b.Events) != 1 || b.Events[0].Total != 9 || len(b.Rejections) != 0 {
		t.Fatal(b, err)
	}
}
