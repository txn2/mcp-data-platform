package webhooklistapi

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/webhook/whadmin"
	"github.com/txn2/mcp-data-platform/internal/webhook/whalert"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whstore"
)

// What state a source is in, the worst first.
const (
	stateFailing   = "failing"
	stateSilent    = "silent"
	stateReceiving = "receiving"
	stateOff       = "off"
)

// Why somebody has to act on a source.
const (
	// problemReading is a mailbox or a database that cannot be read.
	problemReading = "cannot_read"
	// problemFiles are events that were stored and not made into a file.
	problemFiles = "files_not_made"
	// problemRefused is a source that accepts nothing and refuses requests.
	problemRefused = "all_refused"
	// problemSilent is one that is silent for longer than people chose.
	problemSilent = "silent_too_long"
)

// Item is a source in the list and on its own page.
type Item struct {
	Name    string `json:"name" example:"new-orders"`
	Enabled bool   `json:"enabled"`
	// State is failing, silent, receiving or off.
	State string `json:"state" enums:"failing,silent,receiving,off" example:"receiving"`
	// Problem is why somebody has to act, nil when nobody has to. A silent
	// source is a problem only when it refuses what comes, or when it is
	// silent for longer than was chosen for it.
	Problem *Problem `json:"problem"`
	// Kind is http (posted requests), imap (a mailbox), postgres (an
	// application database) or form.
	Kind string `json:"kind" enums:"http,imap,postgres,form" example:"http"`
	// What names what it reads: a mailbox's address, a database's connection
	// and table or channel, or a form's title. Empty for posted requests.
	What       string `json:"what" example:"invoices@example.com"`
	Connection string `json:"connection" example:"warehouse"`
	Table      string `json:"table" example:"webhook_new_orders"`
	// LastEventAt is null for a source that has no events now.
	LastEventAt *time.Time `json:"last_event_at"`
	// Accepted and Refused count the last 24 hours: requests, messages or
	// rows. A sender's check of the address is in neither.
	Accepted int64 `json:"accepted_24h" example:"4210"`
	Refused  int64 `json:"refused_24h" example:"3"`
	// RefusedMost is the most frequent reason of those refusals.
	RefusedMost *whstore.RefusedMost `json:"refused_most"`
	// AnsweredMS is how long 99 of 100 requests of the last 24 hours waited
	// at most, null for a source nobody posts to, or that nobody posted to.
	AnsweredMS *int64 `json:"answered_ms" example:"180"`
	// SilentAfterMinutes is after how long people are told that it is silent,
	// 0 for never, and SilentOwn whether that was chosen for this source.
	SilentAfterMinutes int  `json:"silent_after_minutes" example:"60"`
	SilentOwn          bool `json:"silent_own"`
	// Events and Bytes are what it holds. An event sent twice may count twice
	// until its file is made.
	Events int64 `json:"events" example:"182000"`
	Bytes  int64 `json:"bytes" example:"52428800"`
	// Automations are started by its events.
	Automations []Automation `json:"automations"`
	// Form is the form a form's source belongs to.
	Form *Form `json:"form,omitempty"`
	// WaitsFor is the person who has not entered the mailbox's password yet.
	WaitsFor  string        `json:"waits_for,omitempty" example:"lee@example.com"`
	Projects  []project.Ref `json:"projects"`
	CreatedBy string        `json:"created_by,omitempty" example:"dana@example.com"`
	CreatedAt time.Time     `json:"created_at"`
	UpdatedAt time.Time     `json:"updated_at"`
	// Version goes in the If-Match header of a change made from this answer.
	Version string `json:"version"`

	// projectValues is what the project filter compares.
	projectValues []string
}

// Problem is why somebody has to act on a source.
type Problem struct {
	Kind string `json:"kind" enums:"cannot_read,files_not_made,all_refused,silent_too_long" example:"all_refused"`
	// Note is the server's own word for it: text to show as it is.
	Note string `json:"note,omitempty" example:"the signature does not match"`
	// Count is how many files or requests it is about.
	Count int64 `json:"count,omitempty" example:"12"`
	// Since is when it was first or last seen, null when that is not known.
	Since *time.Time `json:"since"`
}

// Automation is one that a source's events start.
type Automation struct {
	ID      string `json:"id"`
	Name    string `json:"name" example:"Import new orders"`
	Enabled bool   `json:"enabled"`
	// Environment is where it runs.
	Environment string `json:"environment,omitempty" example:"production"`
}

// Form is the form whose answers a source keeps.
type Form struct {
	// Title is the automation's name, which the form belongs to.
	Title    string `json:"title" example:"Holiday opening hours"`
	ScriptID string `json:"script_id"`
	Endpoint string `json:"endpoint" example:"holiday-hours"`
	// Gone is set when the automation was deleted.
	Gone bool `json:"gone,omitempty"`
}

// read is what the items are made of, each read once for all of them.
type read struct {
	facts   map[string]whstore.Facts
	rules   whalert.Settings
	started map[string][]Automation
	forms   map[string]form
	trouble map[string]trouble
	rows    map[string]linkfilter.Row
	now     time.Time
}

// trouble is why a mailbox or a database could not be read the last time.
type trouble struct {
	note string
	at   *time.Time
}

// items is every source, or the one named.
func (h *handler) items(ctx context.Context, only string) ([]Item, error) {
	sources, err := h.cfg.Service.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the sources: %w", err)
	}
	if only != "" {
		sources = slices.DeleteFunc(sources, func(s whsource.Source) bool { return s.Name != only })
	}
	in, err := h.read(ctx, sources, only)
	if err != nil {
		return nil, err
	}
	items := make([]Item, 0, len(sources))
	for _, src := range sources {
		items = append(items, in.item(src.WithDefaults()))
	}
	return items, nil
}

func (h *handler) read(ctx context.Context, sources []whsource.Source, only string) (*read, error) {
	in := &read{now: h.cfg.Now().UTC()}
	names := make([]string, 0, len(sources))
	for _, s := range sources {
		names = append(names, s.Name)
	}
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { in.facts, err = h.cfg.Facts.Facts(gctx, only, in.now); return err })
	g.Go(func() error {
		view, err := whalert.Read(gctx, h.cfg.Rules)
		in.rules = view.Settings
		return err
	})
	g.Go(func() (err error) { in.started, err = started(gctx, h.cfg.DB, names); return err })
	g.Go(func() (err error) { in.forms, err = forms(gctx, h.cfg.DB, sources); return err })
	g.Go(func() (err error) { in.trouble, err = troubles(gctx, h.cfg.DB); return err })
	g.Go(func() (err error) { in.rows, err = linkfilter.Rows(gctx, project.KindWebhookSource, names); return err })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading what sources receive: %w", err)
	}
	return in, nil
}

func (in *read) item(src whsource.Source) Item {
	f := in.facts[src.Name]
	rules := in.rules.RulesFor(src.Name)
	_, own := in.rules.Sources[src.Name]
	out := Item{
		Name: src.Name, Enabled: src.Enabled, Kind: src.Config.Input, What: what(src, in.forms),
		Connection: src.Connection, Table: src.TableName(), LastEventAt: f.LastSegmentAt,
		Accepted: f.LastDay[outcomeAccepted], Refused: refusedOf(f.LastDay), RefusedMost: f.Refused,
		Events: f.Storage.Events, Bytes: f.Storage.RawBytes + f.Storage.CompactedBytes,
		SilentOwn:   own && in.rules.Sources[src.Name].SilentAfterMinutes != nil,
		Automations: in.started[src.Name], Projects: in.rows[src.Name].Projects,
		CreatedBy: src.CreatedBy, CreatedAt: src.CreatedAt, UpdatedAt: src.UpdatedAt, Version: whadmin.Version(src),
	}
	if rules.SilentAfterMinutes != nil {
		out.SilentAfterMinutes = *rules.SilentAfterMinutes
	}
	if out.Automations == nil {
		out.Automations = []Automation{}
	}
	if out.Projects == nil {
		out.Projects = []project.Ref{}
	}
	if src.Config.Input == whsource.InputHTTP && f.AckLastDay.Count > 0 {
		out.AnsweredMS = &f.AckLastDay.P99MS
	}
	if form := src.Config.Form; src.IsForm() && form != nil {
		now, there := in.forms[form.ScriptID]
		out.Form = &Form{Title: now.title, ScriptID: form.ScriptID, Endpoint: cmp.Or(now.endpoint, form.Endpoint), Gone: !there}
	}
	if src.WaitsForPassword() {
		out.WaitsFor = src.Auth.SecretSetter
	}
	in.judge(&out, f)
	return out
}

// judge says what state the source is in and whether somebody has to act.
func (in *read) judge(out *Item, f whstore.Facts) {
	quiet := in.quiet(*out)
	switch bad, isBad := in.trouble[out.Name]; {
	case !out.Enabled:
		out.State = stateOff
	case isBad:
		out.State, out.Problem = stateFailing, &Problem{Kind: problemReading, Note: bad.note, Since: bad.at}
	case f.Failing > 0:
		out.State, out.Problem = stateFailing, &Problem{Kind: problemFiles, Note: f.LastError, Count: int64(f.Failing)}
	case quiet && out.Accepted == 0 && out.Refused > 0:
		out.State, out.Problem = stateSilent, allRefused(out)
	case in.pastLimit(*out):
		out.State, out.Problem = stateSilent, &Problem{Kind: problemSilent, Since: out.LastEventAt}
	case quiet:
		out.State = stateSilent
	default:
		out.State = stateReceiving
	}
}

// allRefused is the problem of a source that accepts nothing.
func allRefused(i *Item) *Problem {
	p := &Problem{Kind: problemRefused, Count: i.Refused}
	if most := i.RefusedMost; most != nil {
		p.Note, p.Since = most.Reason, &most.At
	}
	return p
}

func (in *read) quiet(i Item) bool {
	return i.LastEventAt == nil || in.now.Sub(*i.LastEventAt) > whadmin.SilentAfter
}

// pastLimit is whether people were told that it is silent. Nobody is about a
// source that never received an event.
func (in *read) pastLimit(i Item) bool {
	return i.SilentAfterMinutes > 0 && i.LastEventAt != nil && in.now.Sub(*i.LastEventAt) > time.Duration(i.SilentAfterMinutes)*time.Minute
}

// The outcomes that are no refusal.
const (
	outcomeAccepted   = "accepted"
	outcomeSetupCheck = "setup_check"
)

func refusedOf(counts map[string]int64) int64 {
	var n int64
	for outcome, c := range counts {
		if outcome != outcomeAccepted && outcome != outcomeSetupCheck {
			n += c
		}
	}
	return n
}

// what names what a source reads.
func what(src whsource.Source, forms map[string]form) string {
	c := src.Config
	switch {
	case src.IsIMAP():
		return src.Auth.Username
	case src.IsPostgres() && c.Postgres != nil:
		return c.Postgres.Connection + ": " + cmp.Or(c.Postgres.Table, strings.Join(c.Postgres.Channels, ", "))
	case src.IsForm() && c.Form != nil:
		return cmp.Or(forms[c.Form.ScriptID].title, c.Form.Endpoint)
	}
	return ""
}

// text is what the search looks through.
func (i Item) text() []string {
	return slices.Concat(
		[]string{i.Name, i.What, i.Connection, i.Table, i.CreatedBy, kindWords[i.Kind], stateWords[i.State]},
		namesOf(i.Automations, func(a Automation) string { return a.Name }),
		namesOf(i.Projects, func(p project.Ref) string { return p.Name }),
	)
}

func namesOf[T any](list []T, name func(T) string) []string {
	out := make([]string, 0, len(list))
	for _, one := range list {
		out = append(out, name(one))
	}
	return out
}

var (
	kindWords = map[string]string{
		whsource.InputHTTP: "Posted requests", whsource.InputIMAP: "Mailbox", whsource.InputPostgres: "Application database", whsource.InputForm: "Form",
	}
	stateWords = map[string]string{stateFailing: "Failing", stateSilent: "Silent", stateReceiving: "Receiving", stateOff: "Turned off"}
	stateRank  = map[string]int{stateFailing: 1, stateSilent: 3, stateReceiving: 4, stateOff: 5}
)

// rank puts what somebody has to act on first.
func (i Item) rank() int {
	if i.Problem != nil {
		return min(stateRank[i.State], 2)
	}
	return stateRank[i.State]
}

// started are the automations each of the named sources starts.
func started(ctx context.Context, db *sql.DB, names []string) (map[string][]Automation, error) {
	out := map[string][]Automation{}
	err := each(ctx, db, func(scan func(...any) error) error {
		var (
			source string
			a      Automation
		)
		if err := scan(&source, &a.ID, &a.Name, &a.Enabled, &a.Environment); err != nil {
			return err
		}
		out[source] = append(out[source], a)
		return nil
	}, `SELECT h.source, s.id::text, COALESCE(NULLIF(s.display_name, ''), s.name), h.enabled, h.environment
	      FROM script_webhook_handlers h JOIN scripts s ON s.id = h.script_id
	     WHERE h.source = ANY(string_to_array($1, ',')) ORDER BY h.source, 3, h.id`, strings.Join(names, ","))
	if err != nil {
		return nil, fmt.Errorf("reading the automations of sources: %w", err)
	}
	return out, nil
}

// form is what an automation calls its form now, and the endpoint it is on.
type form struct{ title, endpoint string }

// forms are the automations whose forms the sources keep.
func forms(ctx context.Context, db *sql.DB, sources []whsource.Source) (map[string]form, error) {
	var ids []string
	for _, s := range sources {
		if s.IsForm() && s.Config.Form != nil {
			ids = append(ids, s.Config.Form.ScriptID)
		}
	}
	out := map[string]form{}
	if len(ids) == 0 {
		return out, nil
	}
	err := each(ctx, db, func(scan func(...any) error) error {
		var (
			id string
			f  form
		)
		if err := scan(&id, &f.title, &f.endpoint); err != nil {
			return err
		}
		out[id] = f
		return nil
	}, `SELECT s.id::text, COALESCE(NULLIF(s.display_name, ''), s.name),
	       COALESCE((SELECT e.name FROM script_endpoints e WHERE e.script_id = s.id ORDER BY e.created_at LIMIT 1), '')
	      FROM scripts s WHERE s.id::text = ANY(string_to_array($1, ','))`, strings.Join(ids, ","))
	if err != nil {
		return nil, fmt.Errorf("reading the automations of forms: %w", err)
	}
	return out, nil
}

// troubles are the mailboxes and databases whose last read failed.
func troubles(ctx context.Context, db *sql.DB) (map[string]trouble, error) {
	out := map[string]trouble{}
	err := each(ctx, db, func(scan func(...any) error) error {
		var (
			source string
			t      trouble
		)
		if err := scan(&source, &t.note, &t.at); err != nil {
			return err
		}
		if _, ok := out[source]; !ok {
			out[source] = t
		}
		return nil
	}, `SELECT source, last_error, last_polled_at FROM webhook_imap_marks WHERE last_error <> ''
	    UNION ALL
	    SELECT source, last_error, last_error_at FROM webhook_pg_listeners WHERE last_error <> ''
	    ORDER BY 1, 3`)
	if err != nil {
		return nil, fmt.Errorf("reading what mailboxes and databases failed with: %w", err)
	}
	return out, nil
}

func each(ctx context.Context, db *sql.DB, row func(scan func(...any) error) error, query string, args ...any) error {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("asking the database: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := row(rows.Scan); err != nil {
			return fmt.Errorf("reading a row: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading the rows: %w", err)
	}
	return nil
}
