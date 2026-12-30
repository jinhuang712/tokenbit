package index

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

func grouped(tx *sql.Tx, f Filter) ([]Group, Summary, error) {
	return groupedContext(context.Background(), tx, f)
}

func groupedQueryParts(group string) (string, string, string, error) {
	key, err := groupedKeyExpr(group)
	if err != nil {
		return "", "", "", err
	}
	dims := "'','','','','','','','','',"
	clause := " GROUP BY bucket ORDER BY max(stamp) DESC,bucket"
	switch group {
	case "route":
		dims = "'','',client,provider,'','',model,'',connection,"
		clause = " GROUP BY model,provider,client,connection ORDER BY max(stamp) DESC,model,provider,client,connection"
	case "session":
		dims = sessionGroupDims
	case "":
		clause = " HAVING count(*)>0"
	}
	return key, dims, clause, nil
}

const sessionGroupDims = `CASE WHEN min(profile)=max(profile) THEN min(profile) ELSE 'multiple' END,` +
	`CASE WHEN min(creator)=max(creator) THEN min(creator) ELSE 'multiple' END,` +
	`CASE WHEN min(client)=max(client) THEN min(client) ELSE 'multiple' END,` +
	`CASE WHEN min(provider)=max(provider) THEN min(provider) ELSE 'multiple' END,` +
	`CASE WHEN min(account)=max(account) THEN min(account) ELSE 'multiple' END,` +
	`CASE WHEN min(project)=max(project) THEN min(project) ELSE 'multiple' END,` +
	`CASE WHEN min(model)=max(model) THEN min(model) ELSE 'multiple' END,` +
	`CASE WHEN min(subscription)=max(subscription) THEN min(subscription) ELSE 'multiple' END,` +
	`CASE WHEN min(connection)=max(connection) THEN min(connection) ELSE 'multiple' END,`

// priceKey is meter.Relabel, in SQL.
const priceKey = "CASE WHEN price GLOB '" + meter.CatalogPrefix + "*' THEN '" + meter.PriceCatalog + "'||substr(price,1+length('" + meter.PriceCatalog + "')) ELSE price END"

func groupedKeyExpr(group string) (string, error) {
	switch group {
	case "":
		return "'all'", nil
	case "route":
		return "model", nil
	case "creator":
		return "coalesce(nullif(creator,''),'unknown')", nil
	case "day", "hour":
		return quarterHour, nil
	case "price":
		return priceKey, nil
	default:
		if !slices.Contains(Groups, group) {
			return "", ErrFilter
		}
		return group, nil
	}
}

// summaryColumns are the sums of a Summary, in the order of its places.
const summaryColumns = `sum(measured),count(*)-sum(measured),sum(input),sum(cached*comparable),sum(written),sum(output),sum(reasoning),sum(total),
 sum(comparable),sum(input*comparable),count(nano),coalesce(sum(nano),0),sum(measured*(subscription='unknown')),
 sum(CASE WHEN measured AND account!='unknown' THEN total ELSE 0 END),
 sum(CASE WHEN measured AND account='unknown' AND account_basis LIKE 'conflicting_%' THEN total ELSE 0 END),
 sum(measured*(account='unknown'))`

// places are where a row of summaryColumns goes.
func (s *Summary) places() []any {
	return []any{
		&s.Count, &s.Activity, &s.Input, &s.Cached, &s.Written, &s.Output, &s.Reasoning, &s.Total,
		&s.Comparable, &s.Denominator, &s.Priced, &s.Nano, &s.Unassigned, &s.Attributed, &s.Ambiguous, &s.UnassignedRequests,
	}
}

func groupedContext(ctx context.Context, tx *sql.Tx, f Filter) ([]Group, Summary, error) {
	var total Summary
	key, dims, groupClause, err := groupedQueryParts(f.Group)
	if err != nil {
		return nil, total, err
	}
	clause, args := f.clause()
	var b strings.Builder
	b.WriteString("SELECT ")
	b.WriteString(key)
	b.WriteString(" AS bucket,")
	b.WriteString(dims)
	b.WriteString("max(stamp)," + summaryColumns + " FROM ledger")
	b.WriteString(clause)
	b.WriteString(groupClause)
	rows, err := tx.QueryContext(ctx, b.String(), args...)
	if err != nil {
		return nil, total, err
	}
	defer func() { _ = rows.Close() }()
	return scanGroupedRows(rows, f.Group)
}

func scanGroupedRows(rows *sql.Rows, group string) ([]Group, Summary, error) {
	var result []Group
	var total Summary
	layout := timeKeyLayout(group)
	for rows.Next() {
		var g Group
		var stamp int64
		into := append([]any{&g.Key, &g.Profile, &g.Creator, &g.Client, &g.Provider, &g.Account, &g.Project, &g.Model, &g.Subscription, &g.Connection, &stamp}, g.places()...)
		if err := rows.Scan(into...); err != nil {
			return nil, total, err
		}
		if group == "session" {
			g.ID = g.Key
		}
		g.Last = time.UnixMilli(stamp).UTC()
		g.finish()
		total.add(g.Summary)
		if layout == "" {
			result = append(result, g)
			continue
		}
		var err error
		if g.Key, err = localKey(g.Key, layout); err != nil {
			return nil, total, err
		}
		result = joinSameKey(result, g)
	}
	total.finish()
	return result, total, rows.Err()
}
