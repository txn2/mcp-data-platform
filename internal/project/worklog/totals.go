package worklog

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logview"
)

// Amount is a sum of a field as every surface shows it. sum is a decimal
// number as it is stored: an amount of money in the currency's minor units.
func (s *Service) Amount(ctx context.Context, f *attribute.Attribute, sum, currency string) logview.Amount {
	v := s.Fields.Show(ctx, attribute.Who{}, f, attribute.Entry{Number: plain(sum), Currency: currency})
	return logview.Amount{Field: f.Key, Label: f.Label, Type: f.Type, Text: v.Text, Value: number(v.Value, plain(sum)), Currency: currency}
}

// plain is a decimal number without the zeros a sum ends in: 15.0 is 15.
func plain(n string) string {
	if !strings.Contains(n, ".") {
		return cmp.Or(n, "0")
	}
	return strings.TrimSuffix(strings.TrimRight(n, "0"), ".")
}

const floatBits = 64

// number is a shown value as a number: whole units of an amount of money, and
// what is stored for everything else.
func number(shown any, stored string) float64 {
	if m, ok := shown.(attribute.Amount); ok {
		stored = m.Amount.String()
	}
	n, _ := strconv.ParseFloat(stored, floatBits)
	return n
}

// rat is a stored decimal number.
func rat(n string) *big.Rat {
	out, ok := new(big.Rat).SetString(n)
	if !ok {
		return new(big.Rat)
	}
	return out
}

// decimals is how many digits after the point a number is kept with.
const decimals = 9

// Decimal is a sum as a number is stored.
func Decimal(n *big.Rat) string { return plain(n.FloatString(decimals)) }

// tally is what the entries of one log hold, of one item, day or all.
type tally struct {
	count int
	// partial is a tally of a project the reader does not lead, of which a
	// field for Leads only says nothing.
	partial bool
	// sums is by field and then by currency.
	sums map[string]map[string]*big.Rat
}

func (t *tally) add(field, currency string, n *big.Rat) {
	of := t.sums[field]
	if of == nil {
		of = map[string]*big.Rat{}
		t.sums[field] = of
	}
	if of[currency] == nil {
		of[currency] = new(big.Rat)
	}
	of[currency].Add(of[currency], n)
}

// tallies are by what they are of, and then by the log's id.
type tallies map[string]map[string]*tally

func (t tallies) of(key, log string) *tally {
	if t[key] == nil {
		t[key] = map[string]*tally{}
	}
	if t[key][log] == nil {
		t[key][log] = &tally{sums: map[string]map[string]*big.Rat{}}
	}
	return t[key][log]
}

// tallySQL counts and adds up what a filter keeps, by key, log and project. Each
// field that adds up is in the list last. The values are read by their entry, one
// entry at a time, whatever the planner knows of the table: as a plain join it
// compared every entry with every value of a field until the table was next
// analyzed, which is after an import.
func tallySQL(key string, k Kept) string {
	fields := k.last()
	return `
	WITH kept AS MATERIALIZED (SELECT e.id, e.log_id, ` + ProjectOf + ` AS project_id, ` + key + ` AS key` + k.Rows() + `)
	SELECT k.key, k.log_id, k.project_id, '', '', COUNT(*)::text FROM kept k GROUP BY k.key, k.log_id, k.project_id
	UNION ALL
	SELECT k.key, k.log_id, k.project_id, v.attribute_id, v.currency, SUM(v.number_value)::text
	  FROM kept k CROSS JOIN LATERAL (
	       SELECT i.attribute_id, i.currency, i.number_value FROM item_attribute_values i
	        WHERE i.item_kind = 'log_entry' AND i.item_id = k.id AND i.number_value IS NOT NULL AND i.attribute_id || '' = ANY(` + fields + `) OFFSET 0) v
	 GROUP BY k.key, k.log_id, k.project_id, v.attribute_id, v.currency`
}

// last is the placeholder of the value added last.
func (k Kept) last() string { return "$" + strconv.Itoa(len(k.Args)) }

// the keys a tally is by.
const (
	keyAll  = `''`
	keyItem = `e.item_id`
	keyDay  = `to_char(e.day, 'YYYY-MM-DD')`
)

// tally adds up what a filter keeps by key, an expression over e and w. A figure
// that takes in a project whose Leads-only fields the reader does not read has
// none of them, so that none is a part shown as the whole.
func (s *Service) tally(ctx context.Context, r *Reader, k Kept, key string) (tallies, error) {
	summed := []string{}
	for i := range r.Logs {
		for j := range r.Logs[i].Fields {
			if f := &r.Logs[i].Fields[j]; logdef.Adds(f) {
				summed = append(summed, f.ID)
			}
		}
	}
	k.Arg(pq.Array(summed))
	out := tallies{}
	err := s.each(ctx, "what is recorded", tallySQL(key, k), func(scan scanner) error {
		var key, log, in, field, currency, n string
		if err := scan(&key, &log, &in, &field, &currency, &n); err != nil {
			return err
		}
		t := out.of(key, log)
		if field != "" {
			t.add(field, currency, rat(n))
			return nil
		}
		count, err := strconv.Atoi(n)
		if err != nil {
			return fmt.Errorf("the number of entries: %w", err)
		}
		t.count += count
		t.partial = t.partial || !r.Leads(in)
		return nil
	}, k.Args...)
	return out, err
}

// sums is a tally of one item, day or all as its reader sees it, in the order
// of the logs.
func (s *Service) sums(ctx context.Context, r *Reader, by map[string]*tally) []logview.Logged {
	out := []logview.Logged{}
	for i := range r.Logs {
		if t := by[r.Logs[i].ID]; t != nil {
			out = append(out, s.sum(ctx, &r.Logs[i], t))
		}
	}
	return out
}

func (s *Service) sum(ctx context.Context, l *logdef.Log, t *tally) logview.Logged {
	out := logview.Logged{Log: l.Key, Label: l.Label, Count: t.count, Totals: []logview.Amount{}}
	for i := range l.Fields {
		f := &l.Fields[i]
		if logdef.ForLeads(f) && t.partial {
			continue
		}
		of := t.sums[f.ID]
		for _, currency := range slices.Sorted(maps.Keys(of)) {
			out.Totals = append(out.Totals, s.Amount(ctx, f, Decimal(of[currency]), currency))
		}
	}
	return out
}

// Totals is what a filter keeps adds up to, by log.
func (s *Service) Totals(ctx context.Context, r *Reader, f Filter) ([]logview.Logged, error) {
	by, err := s.tally(ctx, r, r.Keep(f), keyAll)
	if err != nil {
		return nil, err
	}
	return s.sums(ctx, r, by[""]), nil
}
