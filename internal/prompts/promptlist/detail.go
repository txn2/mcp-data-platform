package promptlist

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/timewords"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
)

// Detail is a prompt on its page (#3428).
type Detail struct {
	Row
	Content string `json:"content" example:"Sum up the sales of last week for {{district}}."`
	// Version is the one in use.
	Version int `json:"version" example:"4"`
	// Waiting is a new text that waits for an administrator.
	Waiting *Waiting `json:"waiting,omitempty"`
	// Refusal is the last refusal of a request, to the owner and an
	// administrator only.
	Refusal *Refusal `json:"refusal,omitempty"`
	// Replacement is the prompt that took its place, when the caller can open it.
	Replacement *Link `json:"replacement,omitempty"`
	// Automations are those its text sends an assistant to, and
	// HiddenAutomations how many more there are for a caller without that
	// section of the portal.
	Automations       []Automation `json:"automations"`
	HiddenAutomations int          `json:"hidden_automations" example:"0"`
	// BlockedFiles are the attached files that not everyone could open if the
	// request that waits were approved.
	BlockedFiles []string `json:"blocked_files,omitempty" example:"My notes about sales.md"`
	Can          Can      `json:"can"`
}

// Waiting is a version that is not in use yet. Its text and its note are an
// administrator's to read until it is approved.
type Waiting struct {
	Version   int               `json:"version" example:"5"`
	Author    string            `json:"author" example:"sam@example.com"`
	CreatedAt time.Time         `json:"created_at"`
	Note      string            `json:"note,omitempty" example:"Names five stores"`
	Content   string            `json:"content,omitempty"`
	Arguments []prompt.Argument `json:"arguments,omitempty"`
}

// Refusal is an administrator's no.
type Refusal struct {
	By     string    `json:"by" example:"alex@example.com"`
	At     time.Time `json:"at"`
	Reason string    `json:"reason" example:"Name the table it reads, then ask again."`
}

// Link is another prompt.
type Link struct {
	ID          string `json:"id"`
	Name        string `json:"name" example:"returns-by-reason"`
	DisplayName string `json:"display_name" example:"Returns by reason"`
}

// Automation is one a prompt refers to.
type Automation struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty" example:"Nightly store report"`
	// Missing is an automation that was deleted.
	Missing bool `json:"missing,omitempty"`
	// Schedules are when it starts by itself.
	Schedules []Schedule `json:"schedules"`
}

// Schedule is one schedule of an automation.
type Schedule struct {
	Cron     string `json:"cron" example:"0 2 * * *"`
	Timezone string `json:"timezone" example:"America/Los_Angeles"`
	// Text is the schedule in words, empty for one that cannot be read.
	Text string `json:"text" example:"Every day at 2:00 AM, Los Angeles time"`
}

// Can is what the caller may do with a prompt.
type Can struct {
	// Edit covers its text, its files and its collection.
	Edit bool `json:"edit"`
	// Share is for its owner.
	Share bool `json:"share"`
	// Offer asks for it to be given to others, and TakeBack ends that request.
	Offer    bool `json:"offer"`
	TakeBack bool `json:"take_back"`
	// Decide is an administrator's, while something waits.
	Decide bool `json:"decide"`
	// History shows its versions.
	History bool `json:"history"`
}

func (r *Row) can(v Viewer) Can {
	asked := r.Request != nil
	return Can{
		Edit: r.MayChange, Share: r.Mine, Offer: r.offerable() && !asked,
		TakeBack: r.Mine && r.Scope == prompt.ScopePersonal && asked, Decide: v.Everything && asked,
		History: !r.System && (r.Mine || v.Everything || r.Scope != prompt.ScopePersonal),
	}
}

// offerable is a prompt of the caller's own that is in use and not yet in the
// library.
func (r *Row) offerable() bool {
	return r.Mine && r.Scope == prompt.ScopePersonal && (r.Status == prompt.StatusDraft || r.Status == prompt.StatusApproved)
}

const detailQuery = `
SELECT p.content, p.version, p.refusal, p.refused_by, p.refused_at,
       COALESCE(p.superseded_by_id::text, ''),
       d.version, d.author, d.created_at, d.note, d.content, d.arguments
  FROM prompts p
  LEFT JOIN LATERAL (SELECT * FROM prompt_versions w WHERE w.prompt_id = p.id AND w.status = 'draft'
                      ORDER BY w.version DESC LIMIT 1) d ON TRUE
 WHERE p.id::text = $1`

// Detail is the page of a prompt for v, nil when v cannot open it.
func (s *Store) Detail(ctx context.Context, v Viewer, id string) (*Detail, error) {
	row, err := s.Row(ctx, v, id)
	if err != nil || row == nil {
		return nil, err
	}
	out := &Detail{Row: *row, Can: row.can(v)}
	var replacement string
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { replacement, err = s.fill(gctx, v, out); return err })
	g.Go(func() error { return s.automations(gctx, v, out) })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("opening a prompt: %w", err)
	}
	if replacement == "" {
		return out, nil
	}
	next, err := s.Row(ctx, v, replacement)
	if next != nil {
		out.Replacement = &Link{ID: next.ID, Name: next.Name, DisplayName: next.DisplayName}
	} else {
		out.ReplacedBy = "" // the name of a prompt the caller cannot open
	}
	return out, err
}

func (s *Store) fill(ctx context.Context, v Viewer, out *Detail) (replacement string, err error) {
	var refusal, refusedBy string
	var refusedAt, waitsAt *time.Time
	var version sql.NullInt64
	var author, note, content sql.NullString
	var arguments []byte
	err = s.DB.QueryRowContext(ctx, detailQuery, out.ID).Scan(&out.Content, &out.Version, &refusal, &refusedBy, &refusedAt,
		&replacement, &version, &author, &waitsAt, &note, &content, &arguments)
	if err != nil {
		return "", fmt.Errorf("reading the page of a prompt: %w", err)
	}
	if refusedAt != nil && (out.Mine || v.Everything) {
		out.Refusal = &Refusal{By: refusedBy, At: *refusedAt, Reason: refusal}
	}
	if waitsAt == nil {
		return replacement, nil
	}
	out.Waiting = &Waiting{Version: int(version.Int64), Author: author.String, CreatedAt: *waitsAt}
	if !v.Everything {
		return replacement, nil
	}
	out.Waiting.Note, out.Waiting.Content = note.String, content.String
	if err := json.Unmarshal(arguments, &out.Waiting.Arguments); err != nil {
		return "", fmt.Errorf("reading the values of a waiting text: %w", err)
	}
	return replacement, nil
}

// automations names what a prompt refers to. Everyone with that section of the
// portal may read what an automation is (#2027); for others it is a number.
func (s *Store) automations(ctx context.Context, v Viewer, out *Detail) error {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT COALESCE(s.id::text, ''), COALESCE(NULLIF(s.display_name, ''), s.name, ''),
		       COALESCE((SELECT jsonb_agg(jsonb_build_object('cron', w.cron_spec, 'timezone', w.timezone) ORDER BY w.created_at)
		                   FROM script_schedules w WHERE w.script_id = s.id AND w.enabled AND w.next_run_at IS NOT NULL
		                    AND s.enabled AND s.status = 'active'), '[]')
		  FROM prompt_script_attachments a
		  LEFT JOIN scripts s ON 'mcp:script:' || s.id::text = a.script_ref
		 WHERE a.prompt_id = $1 ORDER BY a.position, a.script_ref`, out.ID)
	if err != nil {
		return fmt.Errorf("reading the automations of a prompt: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out.Automations = []Automation{}
	for rows.Next() {
		var a Automation
		var schedules []byte
		if err := rows.Scan(&a.ID, &a.Name, &schedules); err != nil {
			return fmt.Errorf("reading the automations of a prompt: %w", err)
		}
		if a.Missing = a.ID == ""; !a.Missing && !v.OpensAutomations {
			out.HiddenAutomations++
			continue
		}
		if err := json.Unmarshal(schedules, &a.Schedules); err != nil {
			return fmt.Errorf("reading the schedules of an automation: %w", err)
		}
		for i, w := range a.Schedules {
			a.Schedules[i].Text = timewords.Schedule(w.Cron, w.Timezone)
		}
		out.Automations = append(out.Automations, a)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading the automations of a prompt: %w", err)
	}
	return nil
}

// VersionRow is one version of a prompt, without its text.
type VersionRow struct {
	Version   int       `json:"version" example:"4"`
	State     string    `json:"state" enums:"in_use,earlier,waiting,refused,not_used" example:"earlier"`
	Author    string    `json:"author" example:"sam@example.com"`
	CreatedAt time.Time `json:"created_at"`
	// Note is what the version changed.
	Note       string     `json:"note,omitempty" example:"Asks for the length"`
	ApprovedBy string     `json:"approved_by,omitempty" example:"alex@example.com"`
	ApprovedAt *time.Time `json:"approved_at,omitempty"`
	RefusedBy  string     `json:"refused_by,omitempty" example:"alex@example.com"`
	RefusedAt  *time.Time `json:"refused_at,omitempty"`
	Refusal    string     `json:"refusal,omitempty" example:"The table does not exist any more."`
	// Readable is false for a text that is not the caller's to read yet.
	Readable bool `json:"readable"`
}

// VersionText is what one version tells an assistant.
type VersionText struct {
	VersionRow
	Content   string            `json:"content"`
	Arguments []prompt.Argument `json:"arguments"`
}

// ErrNoHistory is for a prompt somebody shared with the caller: they get what
// is in use, and no more.
var ErrNoHistory = errors.New("only the owner of a prompt sees its versions")

const versionsQuery = `
SELECT w.version, w.status, w.version = p.version, w.author, w.created_at, w.note, w.approved_by, w.approved_at,
       w.refused_by, w.refused_at, w.refusal,
       CASE WHEN w.version = $2 THEN w.content ELSE '' END, CASE WHEN w.version = $2 THEN w.arguments ELSE '[]' END
  FROM prompt_versions w JOIN prompts p ON p.id = w.prompt_id
 WHERE p.id::text = $1 AND ($2 = 0 OR w.version = $2)
 ORDER BY w.version DESC`

// Versions is the history of a prompt, the newest first: nil when v cannot open
// it. With a number it is that version and its text.
func (s *Store) Versions(ctx context.Context, v Viewer, id string, number int) ([]VersionText, error) {
	row, err := s.Row(ctx, v, id)
	if err != nil || row == nil {
		return nil, err
	}
	if !row.can(v).History {
		return nil, ErrNoHistory
	}
	rows, err := s.DB.QueryContext(ctx, versionsQuery, row.ID, number)
	if err != nil {
		return nil, fmt.Errorf("reading the versions of a prompt: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []VersionText{}
	for rows.Next() {
		t, shown, err := scanVersion(rows, row.keptBy(v), row.Mine)
		if err != nil {
			return nil, err
		}
		if shown {
			out = append(out, t)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the versions of a prompt: %w", err)
	}
	return out, nil
}

// keptBy reports whether v looks after the prompt: its owner, and an
// administrator once it is in the library.
func (r *Row) keptBy(v Viewer) bool {
	return v.Everything || r.Mine && r.Scope == prompt.ScopePersonal
}

func scanVersion(rows *sql.Rows, keeper, owner bool) (t VersionText, shown bool, err error) {
	var status string
	var current bool
	var arguments []byte
	if err := rows.Scan(&t.Version, &status, &current, &t.Author, &t.CreatedAt, &t.Note, &t.ApprovedBy, &t.ApprovedAt,
		&t.RefusedBy, &t.RefusedAt, &t.Refusal, &t.Content, &arguments); err != nil {
		return t, false, fmt.Errorf("reading the versions of a prompt: %w", err)
	}
	if err := json.Unmarshal(arguments, &t.Arguments); err != nil {
		return t, false, fmt.Errorf("reading the values of a version: %w", err)
	}
	shown = t.shown(status, current, keeper, owner)
	return t, shown, nil
}

// shown puts the state in and leaves out what is not the caller's to read: a
// text nobody was ever given, except to who looks after the prompt.
func (t *VersionText) shown(status string, current, keeper, owner bool) bool {
	t.Readable = true
	switch {
	case current:
		t.State = "in_use"
	case status == prompt.VersionStatusApplied:
		t.State = "earlier"
	case status == prompt.VersionStatusDraft:
		if t.State = "waiting"; !keeper {
			t.Readable, t.Note, t.Content, t.Arguments = false, "", "", []prompt.Argument{}
		}
	case status == prompt.VersionStatusRejected:
		t.State = "refused"
		return keeper || owner
	default:
		t.State = "not_used"
		return keeper || owner
	}
	return true
}
