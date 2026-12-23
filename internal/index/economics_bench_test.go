package index

import (
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

// Measure a warm report from a committed ledger, without charging ingestion
// or CLI startup to the query. No harness directories are read.
func BenchmarkEconomics(b *testing.B) {
	db, err := Open(b.TempDir(), true)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { db.Close() })

	start := instant
	end := start.Add(6 * 24 * time.Hour)
	p := meter.Preferences{Bindings: []meter.Binding{{Client: "codex", Connection: "a", Subscription: "chatgpt", Kind: "included", RequestAccount: "personal", From: start}}}
	st := Status{Sources: []Source{{Client: "codex", Profile: "main", Status: "ready"}}}
	const n = 100000
	tx, err := db.db.Begin()
	if err != nil {
		b.Fatal(err)
	}
	_, err = tx.Exec(`WITH RECURSIVE seq(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM seq WHERE i<?)
 INSERT INTO ledger(file,id,session,stamp,client,provider,connection,account,project,model,version,input,cached,written,output,reasoning,total,comparable,measured,subscription,kind,binding,nano,price,profile,creator,request_account,account_basis)
 SELECT 'file',i,'session',?+(i-1)*?,'codex','openai','a','personal','project','gpt','',50,20,0,10,0,60,1,1,'chatgpt','included','local_binding',7600,'unit','main','personal','personal','request_account' FROM seq`, n, start.UnixMilli(), end.Sub(start).Milliseconds()/n)
	if err != nil {
		b.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		b.Fatal(err)
	}
	const g = 20000
	rows := make([]meter.Sample, 0, g)
	for i := 0; i < g; i++ {
		pct := float64(i * 85 / (g - 1))
		rows = append(rows, meter.Sample{Client: "codex", Profile: "main", Subscription: "chatgpt", Account: "personal", Pool: "codex", Minutes: 10080, Fixed: true, AsOf: start.Add(time.Duration(i) * (end.Sub(start) / g)), Reset: start.Add(7 * 24 * time.Hour), Used: &pct})
	}
	if err = db.commit(b.Context(), []change{{key: "file", windows: rows}}, st, p, true); err != nil {
		b.Fatal(err)
	}

	for _, tc := range []struct {
		name, account, subscription string
		now                         time.Time
	}{
		{"current", "", "", end},
		{"previous", "personal", "chatgpt", end.Add(time.Hour)},
		{"empty", "none", "claude", end},
	} {
		b.Run(tc.name, func(b *testing.B) {
			q := Request{Command: "economics", Now: tc.now, Filter: Filter{Account: tc.account, Subscription: tc.subscription, From: &start, Until: &end}}
			b.ReportAllocs()
			for b.Loop() {
				r, err := db.Query(b.Context(), q)
				if err != nil {
					b.Fatal(err)
				}
				if tc.name == "empty" {
					if r.Totals.Count != 0 || len(r.Economics.Pools) != 0 {
						b.Fatal("unexpected account data")
					}
					continue
				}
				s := r.Economics.Pools[0].Segments[0]
				if r.Totals.Total != n*60 || s.Usage.Total != r.Totals.Total || s.Samples != g || s.Calibration.Count != n-n/g || s.CapacityTokens == nil {
					b.Fatal("mismatched benchmark totals")
				}
			}
		})
	}
}
