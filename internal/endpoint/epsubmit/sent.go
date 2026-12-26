package epsubmit

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epcollect"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// What people sent, as the portal's Submissions show it (#3415): searched,
// one by one, and the encrypted answers only when somebody asks for them.

// ErrNoSubmission is a submission that is not in the form's table.
var ErrNoSubmission = errors.New("this submission does not exist")

// UnreachableError is a storage that did not answer.
type UnreachableError struct {
	Connection string
	Err        error
}

func (e *UnreachableError) Error() string { return "reading " + e.Connection + ": " + e.Err.Error() }
func (e *UnreachableError) Unwrap() error { return e.Err }

// Asked is which submissions to read. Times are periods, each one enough.
type Asked struct {
	Words   []string
	Times   []listquery.Period
	Oldest  bool
	Page    int
	PerPage int
}

// Question is one question of the form as people read it.
type Question struct {
	Name      string `json:"name" example:"opens_at"`
	Label     string `json:"label" example:"Opens at"`
	Type      string `json:"type,omitempty" example:"text"`
	Encrypted bool   `json:"encrypted,omitempty"`
	// Now means the form asks it now; FromVersion and ToVersion are the first
	// and the last version of the form whose submissions hold it.
	Now         bool `json:"now"`
	FromVersion int  `json:"from_version" example:"4"`
	ToVersion   int  `json:"to_version" example:"9"`
}

// Form is what the page says around the list.
type Form struct {
	Questions []Question `json:"questions"`
	// KeptDays is after how many days a submission is deleted, 0 for never.
	KeptDays   int    `json:"kept_days" example:"400"`
	Table      string `json:"table" example:"webhook_form_holiday_hours"`
	Connection string `json:"connection" example:"store-database"`
	Total      int    `json:"total" example:"37"`
}

// Sent is one submission. Its encrypted answers are named, never given.
type Sent struct {
	ID         string    `json:"id" example:"4f1c"`
	ReceivedAt time.Time `json:"received_at"`
	// Version is the version of the form it was sent with.
	Version int `json:"version" example:"4"`
	// By is the address of the person, empty when nobody was signed in.
	By string `json:"by,omitempty" example:"sam@example.com"`
	// Asked is the names of the questions the form had then.
	Asked   []string       `json:"asked"`
	Answers map[string]any `json:"answers"`
	// Encrypted is the names of the answers that are encrypted.
	Encrypted []string `json:"encrypted"`
}

// SentList is a page of submissions.
type SentList struct {
	Items   []Sent `json:"items"`
	Total   int    `json:"total" example:"12"`
	All     int    `json:"all" example:"37"`
	Page    int    `json:"page" example:"1"`
	PerPage int    `json:"per_page" example:"50"`
	// Encrypted is that some answers are encrypted, which a search leaves out.
	Encrypted bool `json:"encrypted"`
}

// List is a page of a form's submissions.
func (r *Reader) List(ctx context.Context, scriptID string, a Asked) (SentList, error) {
	at, err := r.where(ctx, scriptID)
	if err != nil {
		return SentList{}, err
	}
	cond, err := r.condition(ctx, a)
	if err != nil {
		return SentList{}, err
	}
	out := SentList{Items: []Sent{}, Page: a.Page, PerPage: a.PerPage}
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		rows, err := r.ask(gctx, at, "SELECT event_id, received_at, payload FROM "+at.table+" WHERE "+cond+a.order()+
			fmt.Sprintf(" OFFSET %d LIMIT %d", (a.Page-1)*a.PerPage, a.PerPage))
		if err != nil {
			return err
		}
		for _, row := range rows {
			one, _, err := sentOf(row)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, one)
		}
		return nil
	})
	g.Go(func() error {
		rows, err := r.ask(gctx, at, "SELECT count(*) AS n, count_if("+cond+") AS fits, count_if("+encrypted+") AS sealed FROM "+at.table)
		if err == nil && len(rows) == 1 {
			out.All, out.Total, out.Encrypted = whole(rows[0]["n"]), whole(rows[0]["fits"]), whole(rows[0]["sealed"]) > 0
		}
		return err
	})
	if err := g.Wait(); err != nil {
		return SentList{}, fmt.Errorf("reading the submissions: %w", err)
	}
	return out, nil
}

// One is a submission and its place among those asked for.
func (r *Reader) One(ctx context.Context, scriptID, id string, a Asked) (Sent, listquery.Place, error) {
	var (
		one   Sent
		place listquery.Place
	)
	at, err := r.where(ctx, scriptID)
	if err != nil {
		return one, place, err
	}
	cond, err := r.condition(ctx, a)
	if err != nil {
		return one, place, err
	}
	is := " WHERE event_id = " + quoteText(id)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		row, err := r.row(gctx, at, id)
		if err == nil {
			one, _, err = sentOf(row)
		}
		if err == nil {
			err = r.markGone(gctx, one.Answers)
		}
		return err
	})
	g.Go(func() error {
		over := " OVER (" + strings.TrimSpace(a.order()) + ")"
		rows, err := r.ask(gctx, at, "SELECT * FROM (SELECT event_id, lag(event_id)"+over+" AS previous_id, lead(event_id)"+over+
			" AS next_id, row_number()"+over+" AS n, count(*) OVER () AS fits FROM "+at.table+" WHERE "+cond+")"+is)
		if err == nil && len(rows) > 0 {
			place = listquery.Place{
				Previous: text(rows[0]["previous_id"]), Next: text(rows[0]["next_id"]),
				Position: whole(rows[0]["n"]), Total: whole(rows[0]["fits"]),
			}
		}
		return err
	})
	if err := g.Wait(); err != nil {
		return Sent{}, place, fmt.Errorf("reading the submission: %w", err)
	}
	return one, place, nil
}

// Latest is the values of the newest submission as the form sends them,
// without its encrypted answers and its files; nil when there is none.
func (r *Reader) Latest(ctx context.Context, scriptID string) (map[string]any, error) {
	rows, err := r.newest(ctx, scriptID)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	one, values, err := sentOf(rows[0])
	if err != nil {
		return nil, err
	}
	for _, name := range one.Encrypted {
		delete(values, name)
	}
	maps.DeleteFunc(values, func(_ string, v any) bool { return holdsFiles(v) })
	return values, nil
}

// newest is the row of the newest submission, none for a form without one or
// that was never published.
func (r *Reader) newest(ctx context.Context, scriptID string) ([]map[string]any, error) {
	at, err := r.where(ctx, scriptID)
	if errors.Is(err, ErrNoForm) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return r.ask(ctx, at, "SELECT event_id, received_at, payload FROM "+at.table+Asked{}.order()+" LIMIT 1")
}

// holdsFiles reports whether an answer is files.
func holdsFiles(v any) bool {
	list, _ := v.([]any)
	if len(list) == 0 {
		return false
	}
	_, isFile := list[0].(map[string]any)
	return isFile
}

func (r *Reader) row(ctx context.Context, at where, id string) (map[string]any, error) {
	rows, err := r.ask(ctx, at, "SELECT event_id, received_at, payload FROM "+at.table+" WHERE event_id = "+quoteText(id)+" LIMIT 1")
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNoSubmission
	}
	return rows[0], nil
}

// Why an encrypted answer cannot be read.
const (
	// UnreadableKey is a missing key, and UnreadableEarlier an answer an
	// earlier release encrypted in a way that is not opened any more.
	UnreadableKey     = "key_missing"
	UnreadableEarlier = "earlier_release"
)

// Shown is encrypted answers somebody asked to see.
type Shown struct {
	Answers map[string]any `json:"answers"`
	// Unreadable is why each other answer cannot be read: key_missing or
	// earlier_release.
	Unreadable map[string]string `json:"unreadable"`
}

// Show opens encrypted answers of a submission, all of them when names is
// empty, and records who asked.
func (r *Reader) Show(ctx context.Context, scriptID, id string, names []string, who Viewer) (Shown, error) {
	at, err := r.where(ctx, scriptID)
	if err != nil {
		return Shown{}, err
	}
	row, err := r.row(ctx, at, id)
	if err != nil {
		return Shown{}, err
	}
	one, values, err := sentOf(row)
	if err != nil {
		return Shown{}, err
	}
	out := r.open(at.src.Name, one.Encrypted, values, names)
	opened := make([]string, 0, len(out.Answers))
	for name := range out.Answers {
		opened = append(opened, name)
	}
	if len(opened) > 0 {
		slices.Sort(opened)
		r.audit(ctx, who, at.src, Page{Form: at.src.Config.Form.Endpoint, Sensitive: opened, Submissions: []Submission{{ID: id}}})
	}
	return out, nil
}

// open is the encrypted answers among names, each read on its own so that one
// that cannot be read does not hide the others.
func (r *Reader) open(source string, sealed []string, values map[string]any, names []string) Shown {
	out := Shown{Answers: map[string]any{}, Unreadable: map[string]string{}}
	for _, name := range sealed {
		if len(names) > 0 && !slices.Contains(names, name) {
			continue
		}
		got, err := epcollect.RevealStored(r.Sealer, source, map[string]any{name: values[name]}, []string{name})
		switch {
		case err != nil:
			out.Unreadable[name] = UnreadableKey
		case got[name] == epcollect.SealedUnbound:
			out.Unreadable[name] = UnreadableEarlier
		default:
			out.Answers[name] = got[name]
		}
	}
	return out
}

// Form is the questions of the form and how long submissions are kept.
func (r *Reader) Form(ctx context.Context, scriptID string) (Form, error) {
	at, err := r.where(ctx, scriptID)
	if err != nil {
		return Form{}, err
	}
	out := Form{Questions: []Question{}, Table: at.src.TableName(), Connection: at.src.Connection}
	if days := at.src.Config.CompactedRetentionDays; days != nil {
		out.KeptDays = *days
	}
	var rows []map[string]any
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		rows, err = r.ask(gctx, at, `SELECT f AS name, min(v) AS first_version, max(v) AS last_version, max(sent_at) AS last_at, `+
			`max_by(q, sent_at) AS questions, max_by(json_format(CAST(fs AS json)), sent_at) AS fields, max_by(contains(s, f), sent_at) AS sealed `+
			`FROM (SELECT received_at AS sent_at, coalesce(CAST(json_extract_scalar(payload, '$.version') AS integer), 0) AS v, `+
			`json_format(json_extract(payload, '$.questions')) AS q, CAST(json_extract(payload, '$.fields') AS array(varchar)) AS fs, `+
			sealedNames+` AS s FROM `+at.table+`) CROSS JOIN UNNEST(fs) AS u(f) GROUP BY f`)
		return err
	})
	g.Go(func() error {
		// No question need be in every submission, so they are counted themselves.
		counted, err := r.ask(gctx, at, "SELECT count(*) AS n FROM "+at.table)
		if err == nil && len(counted) == 1 {
			out.Total = whole(counted[0]["n"])
		}
		return err
	})
	if err := g.Wait(); err != nil {
		return Form{}, fmt.Errorf("reading the form: %w", err)
	}
	newest, fields := time.Time{}, []string{}
	for _, row := range rows {
		if t := timeOf(row["last_at"]); t.After(newest) {
			newest = t
			fields = fields[:0]
			_ = json.Unmarshal([]byte(text(row["fields"])), &fields) // Trino wrote it from an array of text
		}
	}
	for _, row := range rows {
		out.Questions = append(out.Questions, questionOf(row, fields))
	}
	slices.SortFunc(out.Questions, func(a, b Question) int {
		return cmp.Or(orderIn(fields, a.Name)-orderIn(fields, b.Name), cmp.Compare(a.Label, b.Label))
	})
	return out, nil
}

func orderIn(fields []string, name string) int {
	if i := slices.Index(fields, name); i >= 0 {
		return i
	}
	return len(fields)
}

func questionOf(row map[string]any, now []string) Question {
	name := text(row["name"])
	sealed, _ := row["sealed"].(bool)
	q := Question{
		Name: name, Label: readable(name), Encrypted: sealed, Now: slices.Contains(now, name),
		FromVersion: whole(row["first_version"]), ToVersion: whole(row["last_version"]),
	}
	var kept []epcollect.Question
	_ = json.Unmarshal([]byte(text(row["questions"])), &kept) // absent in submissions of earlier releases
	for _, k := range kept {
		if k.Name == name {
			q.Label, q.Type = k.Label, k.Type
		}
	}
	return q
}

// readable is a field's name as words, for submissions that keep no question.
func readable(name string) string {
	words := strings.TrimSpace(strings.ReplaceAll(name, "_", " "))
	if words == "" {
		return name
	}
	return strings.ToUpper(words[:1]) + words[1:]
}

// sentOf reads a stored submission: what may be shown, and every value as it
// is stored.
func sentOf(row map[string]any) (Sent, map[string]any, error) {
	var payload struct {
		Version   any                  `json:"version"`
		Values    map[string]any       `json:"values"`
		Fields    []string             `json:"fields"`
		Sensitive []string             `json:"sensitive"`
		Submitter *epcollect.Submitter `json:"submitter"`
		Questions []epcollect.Question `json:"questions"`
	}
	id := text(row["event_id"])
	if err := json.Unmarshal([]byte(text(row["payload"])), &payload); err != nil {
		return Sent{}, nil, fmt.Errorf("reading submission %s: %w", id, err)
	}
	out := Sent{
		ID: id, ReceivedAt: timeOf(row["received_at"]), Version: whole(payload.Version), Asked: []string{}, Answers: map[string]any{}, Encrypted: []string{},
	}
	out.Asked = appendNew(out.Asked, payload.Fields...)
	if payload.Submitter != nil {
		out.By = payload.Submitter.Email
	}
	words := map[string]map[string]string{}
	for _, q := range payload.Questions {
		words[q.Name] = q.Chosen
	}
	for name, v := range payload.Values {
		if slices.Contains(payload.Sensitive, name) {
			out.Encrypted = append(out.Encrypted, name)
			continue
		}
		out.Answers[name] = inWords(v, words[name])
	}
	slices.Sort(out.Encrypted)
	return out, payload.Values, nil
}

// inWords is a choice as the form showed it, and any other answer as it is.
func inWords(v any, chosen map[string]string) any {
	if len(chosen) == 0 {
		return v
	}
	switch t := v.(type) {
	case string:
		return cmp.Or(chosen[t], t)
	case []any:
		out := make([]any, len(t))
		for i, one := range t {
			out[i] = one
			if s, ok := one.(string); ok {
				out[i] = cmp.Or(chosen[s], s)
			}
		}
		return out
	}
	return v
}

// markGone says of each file among the answers whether it was deleted.
func (r *Reader) markGone(ctx context.Context, answers map[string]any) error {
	files := filesIn(answers)
	if len(files) == 0 || r.Files == nil {
		return nil
	}
	there, err := r.Files(ctx, slices.Collect(maps.Keys(files)))
	if err != nil {
		return fmt.Errorf("looking for the files: %w", err)
	}
	for id, list := range files {
		for _, f := range list {
			f["deleted"] = !there[id]
		}
	}
	return nil
}

// filesIn is the files among the answers, by the id of what they are saved as.
func filesIn(answers map[string]any) map[string][]map[string]any {
	files := map[string][]map[string]any{}
	for _, v := range answers {
		list, _ := v.([]any)
		for _, one := range list {
			f, _ := one.(map[string]any)
			if id, ok := f[epform.FileKeyResourceID].(string); ok && id != "" {
				files[id] = append(files[id], f)
			}
		}
	}
	return files
}

// whole reads a count or a version, whichever type it came as.
func whole(v any) int {
	switch t := v.(type) {
	case int:
		return t
	case int32:
		return int(t)
	case int64:
		return int(t)
	case float64:
		return int(t)
	}
	n, _ := strconv.Atoi(text(v))
	return n
}
