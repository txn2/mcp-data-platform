// Package sitehistory is everything that happened to a site (#3398): the
// releases and status changes of its environments, which site_deployments
// records, and the changes to its domains, access and settings, which this
// package records.
package sitehistory

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/site"
)

// The kinds of an entry the page filters by, beside the ones of site.Change.
const (
	KindReleases = "releases"
	KindOnline   = "online"
)

// Entry is one thing that happened.
type Entry struct {
	ID   string `json:"id" example:"d1204"`
	Kind string `json:"kind" enums:"releases,online,access,domains,settings"`
	// Action says what was done, such as promote, offline, shared or
	// domain_public.
	Action string `json:"action" example:"promote"`
	// Environments are the ones it is about, none for the whole site.
	Environments []string `json:"environments"`
	FromRelease  int      `json:"from_release,omitempty"`
	ToRelease    int      `json:"to_release,omitempty"`
	// Note is the note of the release that was moved.
	Note string `json:"note,omitempty"`
	// Detail is an offline message, a redirect's target, an environment's old
	// name, a branch and its release, or what a setting was changed to.
	Detail string `json:"detail,omitempty"`
	// Subject is who or what a change of access or of a domain is about: an
	// email, a persona, a project's id or a domain, named by SubjectKind.
	Subject     string `json:"subject,omitempty"`
	SubjectKind string `json:"subject_kind,omitempty" enums:"person,persona,team,domain"`
	// SubjectName is a project's name, absent for one the reader cannot see.
	SubjectName string `json:"subject_name,omitempty"`
	By          string `json:"by" example:"jane@example.com"`
	// ByAgent is an assistant's change, and ApprovedBy who approved it, absent
	// when it needed no approval.
	ByAgent    bool   `json:"by_agent"`
	ApprovedBy string `json:"approved_by,omitempty"`
	// Removed is an entry of an environment the site no longer has.
	Removed bool      `json:"removed"`
	At      time.Time `json:"at"`
}

// List is one page of a site's history.
type List struct {
	Items []Entry `json:"items"`
	listquery.Counts
}

// Reader is who asks: a manager sees everything, and anyone else what happened
// in the environments they can open, without who was given access.
type Reader struct {
	Manages      bool
	Environments []string
}

// Store reads and records.
type Store struct{ DB *sql.DB }

// Record writes a change down. The change itself is made by then, so a failure
// is logged and not answered.
func (s *Store) Record(ctx context.Context, c site.Change) {
	envs := c.Environments
	if envs == nil {
		envs = []string{}
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO site_changes (site_id, kind, action, environments, subject, subject_kind, detail, actor, decided_by, by_agent)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		c.SiteID, c.Kind, c.Action, pq.Array(envs), c.Subject, c.SubjectKind, c.Detail, c.Actor, c.DecidedBy, producedby.ByAgent(ctx))
	if err != nil {
		slog.ErrorContext(ctx, "sites: recording a change in the history", "action", c.Action, "error", logsan.SanitizeForLog(err.Error()))
	}
}

// from is both sources as one table. A release's note is read beside its move,
// and who approved an assistant's change from the request it waited on: the
// row itself keeps only how it was decided.
const from = `(
	SELECT 'd' || d.id AS id, d.site_id,
	       CASE WHEN d.action IN ('offline', 'online', 'redirect') THEN 'online' WHEN d.action = 'rename' THEN 'settings' ELSE 'releases' END AS kind,
	       d.action, ARRAY[d.environment] AS environments, d.from_release, d.to_release,
	       CASE WHEN d.action IN ('offline', 'online', 'redirect', 'rename') THEN '' ELSE COALESCE(r.note, '') END AS note,
	       d.detail, '' AS subject, '' AS subject_kind, d.actor,
	       CASE d.decided_by WHEN 'elicitation' THEN d.actor WHEN 'approval' THEN COALESCE((
	           SELECT q.decided_by FROM approval_requests q
	            WHERE q.site_release_id = r.id AND q.target = d.environment AND q.status = 'approved' AND q.decided_at <= d.created_at
	            ORDER BY q.decided_at DESC LIMIT 1), '') ELSE '' END AS approver,
	       d.by_agent, d.removed_at IS NOT NULL AS removed, d.created_at
	  FROM site_deployments d LEFT JOIN site_releases r ON r.site_id = d.site_id AND r.number = d.to_release
	UNION ALL
	SELECT 'c' || c.id, c.site_id, c.kind, c.action, c.environments, 0, 0, '', c.detail, c.subject, c.subject_kind, c.actor,
	       CASE c.decided_by WHEN 'elicitation' THEN c.actor WHEN 'approval' THEN COALESCE((
	           SELECT q.decided_by FROM approval_requests q
	            WHERE q.site_id = c.site_id AND q.target = c.subject AND q.status = 'approved' AND q.decided_at <= c.created_at
	            ORDER BY q.decided_at DESC LIMIT 1), '') ELSE '' END,
	       c.by_agent,
	       c.environments <> '{}' AND NOT EXISTS (SELECT 1 FROM site_environments e WHERE e.site_id = c.site_id AND e.name = ANY(c.environments)),
	       c.created_at
	  FROM site_changes c) h`

// reach is the entries the reader may see. An entry that names an environment
// they cannot open is left out whole, a domain's move between two included.
func reach(siteID string, who Reader) sq.Sqlizer {
	if who.Manages {
		return sq.Eq{"h.site_id": siteID}
	}
	envs := who.Environments
	if envs == nil {
		envs = []string{}
	}
	return sq.And{
		sq.Eq{"h.site_id": siteID},
		sq.NotEq{"h.kind": site.ChangeAccess},
		sq.Expr("NOT h.removed"),
		sq.Expr("h.environments <@ ?::text[]", pq.Array(envs)),
	}
}

func list(siteID string, who Reader) listquery.SQL {
	return listquery.SQL{
		From: from, Reach: reach(siteID, who),
		Filters: map[string]listquery.Filter{
			"environment": {Column: "h.environments", Array: true},
			"kind":        {Column: "h.kind"},
			"person":      {Column: "array_remove(ARRAY[lower(h.actor), lower(h.approver)], '')", Array: true},
			"at":          {Time: "h.created_at"},
		},
		Sorts:   map[string]string{"at": "h.created_at"},
		Default: "h.created_at DESC", Tie: "h.id DESC",
	}
}

// Fields are the filters and orders of a history.
func Fields() listquery.Fields { return list("", Reader{}).Fields() }

// List is one page of the history of a site as the reader may see it.
func (s *Store) List(ctx context.Context, siteID string, who Reader, req listquery.Request) (*List, error) {
	l, out := list(siteID, who), &List{Items: []Entry{}}
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		out.Items, err = s.rows(gctx, l, req)
		return err
	})
	g.Go(func() error {
		counts, err := l.Count(gctx, s.DB, req)
		if err != nil {
			return fmt.Errorf("counting: %w", err)
		}
		out.Counts = counts
		return nil
	})
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the history: %w", err)
	}
	return out, nil
}

func (s *Store) rows(ctx context.Context, l listquery.SQL, req listquery.Request) ([]Entry, error) {
	q, err := l.Rows(req, "h.id", "h.kind", "h.action", "h.environments", "h.from_release", "h.to_release", "h.note", "h.detail",
		"h.subject", "h.subject_kind", "h.actor", "h.by_agent", "h.approver", "h.removed", "h.created_at")
	if err != nil {
		return nil, fmt.Errorf("asking for the history: %w", err)
	}
	rows, err := q.RunWith(s.DB).QueryContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("querying the history: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Entry{}
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.Kind, &e.Action, pq.Array(&e.Environments), &e.FromRelease, &e.ToRelease, &e.Note, &e.Detail,
			&e.Subject, &e.SubjectKind, &e.By, &e.ByAgent, &e.ApprovedBy, &e.Removed, &e.At); err != nil {
			return nil, fmt.Errorf("reading an entry: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the entries: %w", err)
	}
	return out, nil
}

// LastSetting is who last changed a site's description, owner or main address,
// and when; empty when nobody did since History records it.
func (s *Store) LastSetting(ctx context.Context, siteID string) (by string, at time.Time) {
	return s.last(ctx, siteID, site.ActionDescription, site.ActionOwner, site.ActionMainAddress)
}

// LastFolders is who last changed the folders a site shows, and when.
func (s *Store) LastFolders(ctx context.Context, siteID string) (by string, at time.Time) {
	return s.last(ctx, siteID, site.ActionFolders)
}

func (s *Store) last(ctx context.Context, siteID string, actions ...string) (by string, at time.Time) {
	err := s.DB.QueryRowContext(ctx, `
		SELECT actor, created_at FROM site_changes
		 WHERE site_id = $1 AND action = ANY($2) ORDER BY created_at DESC LIMIT 1`,
		siteID, pq.Array(actions)).Scan(&by, &at)
	if err != nil {
		return "", time.Time{}
	}
	return by, at
}
