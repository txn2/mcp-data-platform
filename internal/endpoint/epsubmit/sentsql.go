package epsubmit

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
)

// where is a form's source and its table as SQL names it.
type where struct {
	src   whsource.Source
	table string
}

func (r *Reader) where(ctx context.Context, scriptID string) (where, error) {
	src, err := r.source(ctx, scriptID)
	if err != nil {
		return where{}, err
	}
	tg, err := r.Tables.TargetFor(src.Connection)
	if err != nil {
		return where{}, &UnreachableError{Connection: src.Connection, Err: err}
	}
	return where{src: src, table: quoteIdent(tg.Catalog) + "." + quoteIdent(tg.Schema) + "." + quoteIdent(src.TableName())}, nil
}

func (r *Reader) ask(ctx context.Context, at where, sql string) ([]map[string]any, error) {
	rows, err := r.Query(ctx, at.src.Connection, sql)
	if err != nil {
		return nil, &UnreachableError{Connection: at.src.Connection, Err: err}
	}
	return rows, nil
}

const (
	sealedNames = `coalesce(CAST(json_extract(payload, '$.sensitive') AS array(varchar)), CAST(ARRAY[] AS array(varchar)))`
	encrypted   = `cardinality(` + sealedNames + `) > 0`
	// searched is the answers that are not encrypted, the words of the choices
	// that were taken and the sender, without the names JSON gives them.
	searched = `lower(regexp_replace(concat(` +
		`coalesce(array_join(transform(map_values(map_filter(CAST(json_extract(payload, '$.values') AS map(varchar, json)), ` +
		`(k, v) -> NOT contains(` + sealedNames + `, k))), v -> json_format(v)), ' '), ''), ' ', ` +
		`coalesce(array_join(transform(CAST(json_extract(payload, '$.questions') AS array(json)), q -> ` +
		`coalesce(json_format(json_extract(q, '$.chosen')), '')), ' '), ''), ' ', ` +
		`coalesce(json_extract_scalar(payload, '$.submitter.email'), '')), '"[a-z_]+":', ''))`
)

// condition is the WHERE of what was asked: every word is in an answer or in
// the sender's address or name, and one of the periods holds the time.
func (r *Reader) condition(ctx context.Context, a Asked) (string, error) {
	parts := []string{"TRUE"}
	if len(a.Times) > 0 {
		parts = append(parts, within(a.Times))
	}
	for _, word := range a.Words {
		one, err := r.holding(ctx, word)
		if err != nil {
			return "", err
		}
		parts = append(parts, one)
	}
	return strings.Join(parts, " AND "), nil
}

// within is that one of the periods holds the time.
func within(times []listquery.Period) string {
	either := make([]string, 0, len(times))
	for _, p := range times {
		in := []string{"TRUE"}
		if !p.From.IsZero() {
			in = append(in, "received_at >= "+quoteTime(p.From))
		}
		if !p.To.IsZero() {
			in = append(in, "received_at < "+quoteTime(p.To))
		}
		either = append(either, "("+strings.Join(in, " AND ")+")")
	}
	return "(" + strings.Join(either, " OR ") + ")"
}

// holding is that the word is in an answer, or in the sender's address or name.
func (r *Reader) holding(ctx context.Context, word string) (string, error) {
	inAnswer := "strpos(" + searched + ", " + quoteText(asJSON(strings.ToLower(word))) + ") > 0"
	if r.People == nil {
		return inAnswer, nil
	}
	people, err := r.People(ctx, word)
	if err != nil {
		return "", fmt.Errorf("looking for people: %w", err)
	}
	if len(people) == 0 {
		return inAnswer, nil
	}
	quoted := make([]string, len(people))
	for i, p := range people {
		quoted[i] = quoteText(strings.ToLower(p))
	}
	return "(" + inAnswer + " OR lower(json_extract_scalar(payload, '$.submitter.email')) IN (" + strings.Join(quoted, ", ") + "))", nil
}

func (a Asked) order() string {
	if a.Oldest {
		return " ORDER BY received_at, event_id"
	}
	return " ORDER BY received_at DESC, event_id DESC"
}

// asJSON is text as it stands inside a JSON string.
func asJSON(text string) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(text) != nil {
		return text
	}
	out := strings.TrimSpace(b.String())
	return out[1 : len(out)-1]
}

func quoteText(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func quoteTime(t time.Time) string {
	return "TIMESTAMP " + quoteText(t.UTC().Format("2006-01-02 15:04:05.000000"))
}
