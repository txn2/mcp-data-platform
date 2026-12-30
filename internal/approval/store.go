package approval

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
)

// DefaultLimit and MaxLimit bound one page of a listing.
const (
	DefaultLimit = 100
	MaxLimit     = 500
)

// uniqueViolation is PostgreSQL's SQLSTATE for a unique index refusing a row.
const uniqueViolation = "23505"

// Filter narrows a listing.
type Filter struct {
	// IDs are the requests to read, nil for every one.
	IDs []string
	// Status is one status, empty for every one.
	Status string
	// Requester is one requester's requests, empty for everyone's.
	Requester string
	// ScriptID is one script's requests, empty for every script's.
	ScriptID string
	// SiteReleaseID is one site release's requests, empty for every one's.
	SiteReleaseID string
	// SiteID is one site's environment requests, empty for every site's.
	SiteID string
	// Site is one site's requests, by name: its releases', its environments'
	// and its applications'. Empty for every site's.
	Site string
	// SubjectID is one application's or one script's requests, by its id.
	SubjectID string
	// Approver and ApproverPersona widen a requester's listing to the calls,
	// plans and file versions that name them, by address or persona, and to the
	// file versions their own scripts need.
	Approver        string
	ApproverPersona string
	// Kind is one of Kinds, empty for every kind; Purpose one purpose.
	Kind    string
	Purpose string
	// DecidedSince, when set, lists only the requests decided at or after it,
	// most recently decided first: the Approvals page's recent decisions when
	// nothing is pending (#2725).
	DecidedSince time.Time
	// Limit is how many requests one page holds, DefaultLimit when 0 and never
	// more than MaxLimit, and Offset how many come before it.
	Limit, Offset int
}

// Decision is what an administrator decided about a request.
type Decision struct {
	Status       string
	By           string
	Comment      string
	SelfApproved bool
	At           time.Time
	// Roles are the approver's roles, recorded for a handler version.
	Roles []string
	// CallsApproved and Until are an allowance's count and deadline.
	CallsApproved int
	Until         *time.Time
	// AsAdmin is whether an administrator decided it, kept for a file version
	// (#2439).
	AsAdmin bool
}

// PostgresStore keeps requests in approval_requests.
type PostgresStore struct{ db *sql.DB }

// NewPostgresStore builds the store over db.
func NewPostgresStore(db *sql.DB) *PostgresStore { return &PostgresStore{db: db} }

// OwnerColumn is the owner of what a request is about, over ListFrom: the
// site, the application, the script or the file, empty for a call.
const OwnerColumn = `COALESCE(st.owner_email, ap.owner_email, s.owner_email,
	(SELECT f.owner_email FROM portal_assets f WHERE r.file->>'kind' = 'asset' AND f.id = r.file->>'id'),
	(SELECT f.uploader_email FROM resources f WHERE r.file->>'kind' = 'resource' AND f.id = r.file->>'id'), '')`

const requestColumns = `r.id, r.subject_kind, r.purpose, COALESCE(r.script_id::text, ''), COALESCE(s.name, r.file->>'script', ''), r.version, r.source_sha256,
	r.requester_email, r.requester_persona, r.reason, r.changes, r.status, r.decided_by, r.decided_at,
	r.decision_comment, r.self_approved, r.created_at, COALESCE(r.site_release_id, ''), r.target, COALESCE(st.name, ''), COALESCE(r.site_id, ''),
	r.decided_roles, r.call_tool, r.call_connection, r.call_operation, r.call_arguments, r.call_rendering, r.call_handlers,
	r.approvers, r.calls_asked, r.calls_approved, r.calls_used, r.allowance_until,
	COALESCE(r.application_id, ''), COALESCE(ap.name, ''), r.run_id, r.plan, r.expires_at,
	r.file, r.decided_as_admin, r.by_agent, ` + OwnerColumn

const requestFrom = ` FROM ` + ListFrom

// ListFrom is the tables a list of requests reads (#3331): r is the request,
// s its script, st its site, and ap its application.
const ListFrom = `approval_requests r LEFT JOIN scripts s ON s.id = r.script_id
	LEFT JOIN site_releases sr ON sr.id = r.site_release_id LEFT JOIN sites st ON st.id = COALESCE(sr.site_id, r.site_id)
	LEFT JOIN applications ap ON ap.id = r.application_id`

// Insert stores a new pending request.
func (p *PostgresStore) Insert(ctx context.Context, r *Request) error {
	changes, err := json.Marshal(r.Changes)
	if err != nil {
		return fmt.Errorf("encoding the request's changes: %w", err)
	}
	args, handlers, err := encodeCall(r.CallSubject)
	if err != nil {
		return err
	}
	plan, err := encodePlan(r.Plan)
	if err != nil {
		return err
	}
	file, err := encodeFile(r.File)
	if err != nil {
		return err
	}
	err = p.db.QueryRowContext(ctx, `
		INSERT INTO approval_requests (id, subject_kind, purpose, script_id, version, source_sha256,
			requester_email, requester_persona, reason, changes, site_release_id, target, site_id,
			call_tool, call_connection, call_operation, call_arguments, call_rendering, call_handlers, approvers, calls_asked,
			application_id, run_id, plan, expires_at, file, by_agent)
		VALUES ($1, $2, $3, NULLIF($4, '')::uuid, $5, $6, $7, $8, $9, $10, NULLIF($11, ''), $12, NULLIF($13, ''),
			$14, $15, $16, $17, $18, $19, $20, $21, NULLIF($22, ''), $23, $24, $25, $26, $27)
		RETURNING status, created_at`,
		r.ID, r.SubjectKind, r.Purpose, r.ScriptID, r.Version, r.SourceSHA256,
		r.RequesterEmail, r.RequesterPersona, r.Reason, changes, r.SiteReleaseID, r.Target, r.SiteID,
		r.CallTool, r.CallConnection, r.CallOperation, args, r.Rendering, handlers, pq.Array(nonNil(r.Approvers)), r.CallsAsked,
		r.ApplicationID, r.RunID, plan, r.ExpiresAt, file, r.ByAgent,
	).Scan(&r.Status, &r.CreatedAt)
	r.Kind = kindOf(r.SubjectKind, r.Purpose)
	if isUnique(err) {
		return ErrPending
	}
	if err != nil {
		return fmt.Errorf("storing the request: %w", err)
	}
	return nil
}

// Get reads one request.
func (p *PostgresStore) Get(ctx context.Context, id string) (*Request, error) {
	r, err := scanRequest(p.db.QueryRowContext(ctx, `SELECT `+requestColumns+requestFrom+` WHERE r.id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	one := []Request{*r}
	if err := p.around(ctx, one); err != nil {
		return nil, err
	}
	return &one[0], nil
}

// List reads requests newest first.
func (p *PostgresStore) List(ctx context.Context, f Filter) ([]Request, error) {
	q, args := listQuery(f)
	return p.requests(ctx, q, args...)
}

// Count is how many requests f finds.
func (p *PostgresStore) Count(ctx context.Context, f Filter) (int, error) {
	q, args := countQuery(f)
	var n int
	if err := p.db.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("counting requests: %w", err)
	}
	return n, nil
}

// requests reads the requests a statement selects.
func (p *PostgresStore) requests(ctx context.Context, q string, args ...any) ([]Request, error) {
	rows, err := p.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("listing requests: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Request{}
	for rows.Next() {
		r, err := scanRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing requests: %w", err)
	}
	return out, p.around(ctx, out)
}

// countQuery is the count's statement for f and its arguments.
func countQuery(f Filter) (q string, args []any) {
	where, args := conditions(f)
	return `SELECT COUNT(*)` + requestFrom + where, args
}

// listQuery is the listing's statement for f and its arguments.
func listQuery(f Filter) (q string, args []any) {
	where, args := conditions(f)
	order := ` ORDER BY r.created_at DESC, r.id`
	if !f.DecidedSince.IsZero() {
		order = ` ORDER BY r.decided_at DESC, r.id`
	}
	limit := f.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	q = `SELECT ` + requestColumns + requestFrom + where + order + ` LIMIT ` + strconv.Itoa(min(limit, MaxLimit))
	if f.Offset > 0 {
		q += ` OFFSET ` + strconv.Itoa(f.Offset)
	}
	return q, args
}

// conditions is f as a WHERE clause and its arguments, "" for every request.
func conditions(f Filter) (clause string, args []any) {
	var where []string
	add := func(clause, v string) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(clause, "?", "$"+strconv.Itoa(len(args))))
	}
	if f.IDs != nil {
		args = append(args, pq.Array(f.IDs))
		where = append(where, "r.id = ANY($1)")
	}
	if f.Status != "" {
		add("r.status = ?", f.Status)
	}
	switch {
	case f.Requester != "" && f.Approver != "":
		clause, values := readable(f.Approver, f.ApproverPersona)
		for _, v := range values {
			args = append(args, v)
			clause = strings.Replace(clause, "?", "$"+strconv.Itoa(len(args)), 1)
		}
		where = append(where, clause)
	case f.Requester != "":
		add("r.requester_email = ?", f.Requester)
	}
	for _, c := range []struct{ clause, v string }{
		{"(r.script_id::text = ? OR r.subject_kind = 'file_version' AND EXISTS (SELECT 1 FROM script_runs w WHERE w.request_id = r.id AND w.script_id::text = ?))", f.ScriptID},
		{"r.site_release_id = ?", f.SiteReleaseID},
		{"r.site_id = ?", f.SiteID},
		{"st.name = ?", f.Site},
		{"(r.application_id = ? OR r.script_id::text = ?)", f.SubjectID},
		{"r.purpose = ?", f.Purpose},
	} {
		if c.v != "" {
			add(c.clause, c.v)
		}
	}
	if clause, ok := kindClauses[f.Kind]; ok {
		where = append(where, clause)
	}
	if !f.DecidedSince.IsZero() {
		args = append(args, f.DecidedSince)
		where = append(where, "r.decided_at >= $"+strconv.Itoa(len(args)))
	}
	if len(where) == 0 {
		return "", nil
	}
	return ` WHERE ` + strings.Join(where, " AND "), args
}

const (
	// askedBy is a request one person made, and neededBy a file request a
	// script of theirs asked for too.
	askedBy  = `lower(r.requester_email) = lower(?)`
	neededBy = `(r.subject_kind = 'file_version' AND EXISTS (SELECT 1 FROM script_runs w JOIN scripts ws ON ws.id = w.script_id
	WHERE w.request_id = r.id AND lower(ws.owner_email) = lower(?)))`
	// named is a request whose approvers decide it and name one person, by
	// address or by one of their personas.
	named = `(r.subject_kind IN ('call', 'plan', 'file_version') AND (lower(?) = ANY(SELECT lower(a) FROM unnest(r.approvers) a)
	OR (? <> '' AND r.approvers && string_to_array(?, '+'))))`
)

func readable(email, persona string) (clause string, values []any) {
	return "(" + askedBy + " OR " + named + " OR " + neededBy + ")", []any{email, email, persona, persona, email}
}

// Reads is the condition for the requests actor may read, over ListFrom: what
// Get answers them (mayRead).
func Reads(actor Actor) sq.Sqlizer {
	if actor.Admin {
		return sq.Expr("TRUE")
	}
	clause, values := readable(actor.Email, actor.Persona)
	return sq.Expr(clause, values...)
}

// Asked is the condition for the requests actor made.
func Asked(actor Actor) sq.Sqlizer { return sq.Expr(askedBy, actor.Email) }

// Decides is the condition for the requests that wait for a decision actor may
// make (MayDecide).
func Decides(actor Actor) sq.Sqlizer {
	waits := "r.status = 'pending' AND (r.expires_at IS NULL OR r.expires_at > now())"
	if actor.Admin {
		return sq.Expr(waits)
	}
	return sq.Expr("("+waits+" AND "+named+" AND NOT "+askedBy+" AND NOT "+neededBy+")",
		actor.Email, actor.Persona, actor.Persona, actor.Email, actor.Email)
}

// Withdraws is the condition for the waiting requests actor made and may take
// back: a plan, and a file version no other person's run waits for
// (withdrawsFile).
func Withdraws(actor Actor) sq.Sqlizer {
	return sq.Expr("(r.status = 'pending' AND (r.expires_at IS NULL OR r.expires_at > now()) AND "+askedBy+` AND (r.subject_kind = 'plan'
	OR r.subject_kind = 'file_version' AND (? OR NOT EXISTS (SELECT 1 FROM script_runs w JOIN scripts ws ON ws.id = w.script_id
	WHERE w.request_id = r.id AND w.status = 'waiting' AND lower(ws.owner_email) <> lower(?)))))`, actor.Email, actor.Admin, actor.Email)
}

// kindClauses are the conditions each kind a list filters by reads.
var kindClauses = map[string]string{
	KindCall:           "r.subject_kind = 'call'",
	KindHandlerVersion: "r.purpose = 'call_handler'",
	KindForm:           "r.purpose = 'form_public'",
	KindSite:           "r.purpose IN ('site_promote', 'site_public', 'site_redirect', 'site_application', 'site_folder')",
	KindPlan:           "r.subject_kind = 'plan'",
	KindFile:           "r.subject_kind = 'file_version'",
	KindApplication:    "r.purpose IN ('application_identity', 'application_rename', 'script_rename', 'application_release')",
}

// Decide records a pending request's decision. A call request's frozen
// arguments are deleted with it (#2437): the approver read them to decide,
// the allowance is spent by connection and operation, and the platform's
// rendering stays as the record of what was asked.
func (p *PostgresStore) Decide(ctx context.Context, id string, d Decision) (*Request, error) {
	res, err := p.db.ExecContext(ctx, `
		UPDATE approval_requests
		SET status = $2, decided_by = $3, decision_comment = $4, self_approved = $5, decided_at = $6,
		    decided_roles = $7, calls_approved = $8, allowance_until = $9, decided_as_admin = $10,
		    call_arguments = CASE WHEN subject_kind = 'call' THEN NULL ELSE call_arguments END
		WHERE id = $1 AND status = 'pending'`, id, d.Status, d.By, d.Comment, d.SelfApproved, d.At,
		pq.Array(nonNil(d.Roles)), d.CallsApproved, d.Until, d.AsAdmin)
	if err != nil {
		return nil, fmt.Errorf("deciding the request: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := p.Get(ctx, id); err != nil {
			return nil, err
		}
		return nil, ErrDecided
	}
	return p.Get(ctx, id)
}

// LatestApproved is the highest version approved for a script and purpose.
func (p *PostgresStore) LatestApproved(ctx context.Context, scriptID, purpose string) (*Request, error) {
	r, err := scanRequest(p.db.QueryRowContext(ctx, `SELECT `+requestColumns+requestFrom+`
		WHERE r.script_id = $1 AND r.purpose = $2 AND r.status = 'approved'
		ORDER BY r.version DESC, r.decided_at DESC LIMIT 1`, scriptID, purpose))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

// Unapproved is the code in version of a script, or between it and the version
// approved for handlers last, that somebody other than besides wrote and no
// approval covers: each by the version that first had it, so that code brought
// back stays its author's. It is empty when version's own code is approved.
func (p *PostgresStore) Unapproved(ctx context.Context, scriptID string, version int, besides string) ([]Lines, error) {
	rows, err := p.db.QueryContext(ctx, `
		WITH approved AS (
			SELECT version, source_sha256 FROM approval_requests
			 WHERE script_id = $1 AND purpose = 'call_handler' AND status = 'approved'
		), v AS (
			SELECT version, author, encode(sha256(convert_to(source_code, 'UTF8')), 'hex') AS code
			  FROM script_versions WHERE script_id = $1 AND version <= $2
		), wrote AS (
			SELECT DISTINCT ON (code) code, version, author FROM v ORDER BY code, version
		), since AS (
			SELECT v.version, v.code, lag(v.code) OVER (ORDER BY v.version) AS before FROM v
		)
		SELECT DISTINCT w.version, w.author
		  FROM since s JOIN wrote w USING (code)
		 WHERE s.version > COALESCE((SELECT max(version) FROM approved), 0)
		   AND s.code IS DISTINCT FROM s.before
		   AND NOT EXISTS (SELECT 1 FROM approved a WHERE a.source_sha256 = s.code)
		   AND NOT EXISTS (SELECT 1 FROM approved a JOIN v ON v.code = a.source_sha256 WHERE v.version = $2)
		   AND (w.author = '' OR lower(w.author) <> lower($3))
		 ORDER BY w.version`, scriptID, version, besides)
	if err != nil {
		return nil, fmt.Errorf("reading the code nobody approved: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Lines
	for rows.Next() {
		var l Lines
		if err := rows.Scan(&l.Version, &l.By); err != nil {
			return nil, fmt.Errorf("reading the code nobody approved: %w", err)
		}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the code nobody approved: %w", err)
	}
	return out, nil
}

// ReleaseApproved reports whether a site release is approved for a target
// at the digest the approver was shown.
func (p *PostgresStore) ReleaseApproved(ctx context.Context, releaseID, target, digest string) (bool, error) {
	var found bool
	err := p.db.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM approval_requests
		                WHERE site_release_id = $1 AND target = $2 AND source_sha256 = $3 AND status = 'approved')`,
		releaseID, target, digest).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("reading the release's approval: %w", err)
	}
	return found, nil
}

// EnvironmentApproved reports whether making a site environment public is
// approved for the access stamp the approver was shown.
func (p *PostgresStore) EnvironmentApproved(ctx context.Context, siteID, target, stamp string) (bool, error) {
	var found bool
	err := p.db.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM approval_requests
		                WHERE subject_kind = 'site_environment' AND site_id = $1 AND target = $2
		                  AND source_sha256 = $3 AND status = 'approved')`,
		siteID, target, stamp).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("reading the environment's approval: %w", err)
	}
	return found, nil
}

// ApplicationIdentityApproved reports whether an application environment's
// provider is approved at the stamp (#2878).
func (p *PostgresStore) ApplicationIdentityApproved(ctx context.Context, appID, env, stamp string) (bool, error) {
	var found bool
	err := p.db.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM approval_requests
		                WHERE subject_kind = 'application_environment' AND application_id = $1 AND target = $2
		                  AND source_sha256 = $3 AND status = 'approved')`,
		appID, env, stamp).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("reading the identity provider's approval: %w", err)
	}
	return found, nil
}

type rowScanner interface{ Scan(dest ...any) error }

func scanRequest(row rowScanner) (*Request, error) {
	var (
		r                    Request
		changes, args, asked []byte
		plan, file           []byte
		decided, until       sql.NullTime
	)
	err := row.Scan(&r.ID, &r.SubjectKind, &r.Purpose, &r.ScriptID, &r.ScriptName, &r.Version, &r.SourceSHA256,
		&r.RequesterEmail, &r.RequesterPersona, &r.Reason, &changes, &r.Status, &r.DecidedBy, &decided,
		&r.DecisionComment, &r.SelfApproved, &r.CreatedAt, &r.SiteReleaseID, &r.Target, &r.SiteName, &r.SiteID,
		pq.Array(&r.DecidedRoles), &r.CallTool, &r.CallConnection, &r.CallOperation, &args, &r.Rendering, &asked,
		pq.Array(&r.Approvers), &r.CallsAsked, &r.CallsApproved, &r.CallsUsed, &until, &r.ApplicationID, &r.ApplicationName,
		&r.RunID, &plan, &r.ExpiresAt, &file, &r.decidedAsAdmin, &r.ByAgent, &r.Owner)
	if err != nil {
		return nil, fmt.Errorf("reading a request: %w", err)
	}
	r.Kind = kindOf(r.SubjectKind, r.Purpose)
	if until.Valid {
		t := until.Time
		r.Until = &t
	}
	if len(args) > 0 {
		_ = json.Unmarshal(args, &r.CallArguments)
	}
	if len(plan) > 0 {
		_ = json.Unmarshal(plan, &r.Plan)
	}
	if len(file) > 0 {
		_ = json.Unmarshal(file, &r.File)
	}
	if len(asked) > 0 {
		_ = json.Unmarshal(asked, &r.Handlers)
	}
	if decided.Valid {
		t := decided.Time
		r.DecidedAt = &t
	}
	if len(changes) > 0 {
		if err := json.Unmarshal(changes, &r.Changes); err != nil {
			return nil, fmt.Errorf("decoding a request's changes: %w", err)
		}
	}
	return &r, nil
}

// isUnique reports a unique index refusing the row.
func isUnique(err error) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && pqErr.Code == uniqueViolation
}

// encodeCall is a call subject's arguments and handlers as stored; a request
// that is not a call stores no arguments.
func encodeCall(c CallSubject) (args, handlers []byte, err error) {
	if c.CallArguments != nil {
		if args, err = json.Marshal(c.CallArguments); err != nil {
			return nil, nil, fmt.Errorf("encoding the call's arguments: %w", err)
		}
	}
	asked := c.Handlers
	if asked == nil {
		asked = []HandlerAsk{}
	}
	if handlers, err = json.Marshal(asked); err != nil {
		return nil, nil, fmt.Errorf("encoding the call's handlers: %w", err)
	}
	return args, handlers, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// QueueRollup is the approvals queue as its staleness alert reads it: every
// pending request, those filed before a time, and when the oldest was filed.
type QueueRollup struct {
	Pending, Stale int
	Oldest         *time.Time
}

// PendingRollup is the approvals queue's rollup (reviewalert.ApprovalSource),
// staleBefore deciding which requests are stale.
func (p *PostgresStore) PendingRollup(ctx context.Context, staleBefore time.Time) (QueueRollup, error) {
	var (
		q     QueueRollup
		first sql.NullTime
	)
	err := p.db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE created_at < $1), MIN(created_at)
		FROM approval_requests WHERE status = 'pending'`, staleBefore).Scan(&q.Pending, &q.Stale, &first)
	if err != nil {
		return QueueRollup{}, fmt.Errorf("reading the approvals queue: %w", err)
	}
	if first.Valid {
		q.Oldest = &first.Time
	}
	return q, nil
}
