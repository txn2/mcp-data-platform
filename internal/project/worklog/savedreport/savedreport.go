// Package savedreport keeps reports over logs and work items under a name
// (#3739), for the person who saved them and those they share them with.
//
// What is kept is the choices, never a figure: the page and the tool ask for the
// report as whoever opens it, so each reader gets the figures of the projects
// they open at that moment, and nothing of one reader's is kept for another.
//
// Who reads what is kept: the owner; everyone with an account, or whoever opens
// one project now, once the owner shares it so; and an administrator, what is
// shared. A person of an external persona reads none. The choices name logs,
// fields and projects by key. A report is saved without looking them up, and
// asked for by a reader who does not read one it answers as if there were none,
// so neither says that there is one. The project a report is shared with is named
// to whoever opens it, and to nobody else.
package savedreport

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/secretscan"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// Who else opens a report.
const (
	SharedProject  = "project"
	SharedEveryone = "everyone"
)

const (
	maxName = 100
	// maxReports is the most reports one person keeps.
	maxReports = 50

	uniqueViolation = "23505"
	foreignKey      = "23503"
)

// ErrNotFound is a report that is not there, or that the caller does not open.
var ErrNotFound = errors.New("no such report")

// RefusedError is a request the rules refuse.
type RefusedError struct {
	Msg string
	// Conflict is a refusal for what the person has already, and NotAllowed one
	// of something that is not theirs to do.
	Conflict, NotAllowed bool
}

func (e *RefusedError) Error() string { return e.Msg }

func refused(format string, args ...any) error {
	return &RefusedError{Msg: fmt.Sprintf(format, args...)}
}

func notAllowed(msg string) error { return &RefusedError{Msg: msg, NotAllowed: true} }

// Service keeps the reports.
type Service struct {
	// Entries reads who opens which project and what people are called, and has
	// the check for credentials, the audit log and the clock.
	Entries *worklog.Service
	// MayShare reports whether the caller's persona lets them share (#2241).
	MayShare func(actor project.Actor) bool
	steps    *undo.Steps
}

// Report is a report as its reader sees it.
type Report struct {
	ID    string `json:"id" example:"rep_5QYV0K3MZ1"`
	Name  string `json:"name" example:"Open work by department"`
	Look  Look   `json:"look"`
	Owner Person `json:"owner"`
	// Shared is who else opens it: nobody when it is empty, the team of one
	// project, or everyone.
	Shared string `json:"shared" enums:",project,everyone" example:"project"`
	// SharedWith is that project, for a reader who opens it.
	SharedWith *project.Ref `json:"shared_with,omitempty"`
	// CanChange is the owner, and CanDelete the owner or, of one that is shared,
	// an administrator.
	CanChange bool `json:"can_change"`
	CanDelete bool `json:"can_delete"`
	// with is the project's id, whoever reads it.
	with string
}

// Person is who saved a report.
type Person struct {
	Email string `json:"email" example:"dana@example.com"`
	Name  string `json:"name" example:"Dana Lee"`
}

// Input is a report as a caller sends it. What a change leaves out stays.
type Input struct {
	Name *string         `json:"name,omitempty" example:"Open work by department"`
	Look json.RawMessage `json:"look,omitempty" swaggertype:"object"`
	// Shared is "" for nobody else, project or everyone, and Project the id of
	// the one.
	Shared  *string `json:"shared,omitempty" enums:",project,everyone" example:"project"`
	Project string  `json:"project,omitempty" example:"prj_7c1f..."`
}

const columns = `id, owner, name, look, CASE WHEN shared = 'project' AND shared_project IS NULL THEN '' ELSE shared END, COALESCE(shared_project, '')`

// opened is the reports a reader opens: $1 is their address and $2 the projects
// they open now.
const opened = ` FROM project_reports WHERE (owner = $1 OR shared_project = ANY($2) OR shared = 'everyone')`

const listSQL = `SELECT ` + columns + opened + ` ORDER BY lower(name), id`

// reader is who asks. A person of an external persona opens no project and no
// report.
type reader struct {
	*worklog.Reader
	outside bool
}

func (s *Service) reader(ctx context.Context, actor project.Actor) (*reader, error) {
	r, err := s.Entries.Read(ctx, actor)
	if err != nil {
		return nil, err
	}
	return &reader{r, actor.External && !actor.Admin}, nil
}

// List is the reports actor opens, by name.
func (s *Service) List(ctx context.Context, actor project.Actor) ([]Report, error) {
	r, err := s.reader(ctx, actor)
	if err != nil {
		return nil, err
	}
	return s.openedBy(ctx, r)
}

// openedBy is the reports r opens, by name.
func (s *Service) openedBy(ctx context.Context, r *reader) ([]Report, error) {
	if r.outside {
		return []Report{}, nil
	}
	rows, err := s.Entries.DB.QueryContext(ctx, listSQL, r.Actor.Email, pq.Array(r.Projects()))
	if err != nil {
		return nil, fmt.Errorf("read the saved reports: %w", err)
	}
	defer func() { _ = rows.Close() }()
	found := []*Report{}
	for rows.Next() {
		one, err := scan(rows.Scan)
		if err != nil {
			return nil, err
		}
		found = append(found, one)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the saved reports: %w", err)
	}
	if err := s.shown(ctx, r, found); err != nil {
		return nil, err
	}
	out := make([]Report, 0, len(found))
	for _, one := range found {
		out = append(out, *one)
	}
	return out, nil
}

func scan(row func(...any) error) (*Report, error) {
	var one Report
	var look []byte
	if err := row(&one.ID, &one.Owner.Email, &one.Name, &look, &one.Shared, &one.with); err != nil {
		return nil, fmt.Errorf("read a saved report: %w", err)
	}
	if err := json.Unmarshal(look, &one.Look); err != nil {
		return nil, fmt.Errorf("read what a saved report shows: %w", err)
	}
	return &one, nil
}

// shown puts in what is the reader's: names, and what they may do.
func (s *Service) shown(ctx context.Context, r *reader, list []*Report) error {
	who := make([]string, 0, len(list))
	for _, one := range list {
		who = append(who, one.Owner.Email)
	}
	names, err := s.Entries.PeopleNames(ctx, who)
	if err != nil {
		return err
	}
	for _, one := range list {
		one.Owner.Name = names[one.Owner.Email]
		one.CanChange = one.Owner.Email == r.Actor.Email
		one.CanDelete = one.CanChange || r.Actor.Admin && one.Shared != ""
		one.SharedWith = nil
		if r.Opens(one.with) {
			one.SharedWith = &project.Ref{ID: one.with, Name: r.Name(one.with)}
		}
	}
	return nil
}

// Find is the report that names it: by its id or, in any letters, by its name.
// The caller's own comes before one shared with them; of several others the id
// has to say which.
func (s *Service) Find(ctx context.Context, actor project.Actor, named string) (*Report, error) {
	list, err := s.List(ctx, actor)
	if err != nil {
		return nil, err
	}
	named = strings.TrimSpace(named)
	alike := []*Report{}
	for i := range list {
		one := &list[i]
		if one.ID == named {
			return one, nil
		}
		if strings.EqualFold(one.Name, named) {
			alike = append(alike, one)
		}
	}
	if at := slices.IndexFunc(alike, func(r *Report) bool { return r.CanChange }); at >= 0 {
		return alike[at], nil
	}
	switch len(alike) {
	case 0:
		return nil, ErrNotFound
	case 1:
		return alike[0], nil
	}
	which := make([]string, 0, len(alike))
	for _, r := range alike {
		which = append(which, r.ID+" by "+cmp.Or(r.Owner.Name, r.Owner.Email))
	}
	return nil, refused("several reports have that name; name one by its id: %s", strings.Join(which, ", "))
}

// one is a report the reader opens.
func (s *Service) one(ctx context.Context, r *reader, id string) (*Report, error) {
	if r.outside {
		return nil, ErrNotFound
	}
	got, err := scan(s.Entries.DB.QueryRowContext(ctx, `SELECT `+columns+opened+` AND id = $3`, r.Actor.Email, pq.Array(r.Projects()), id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return got, s.shown(ctx, r, []*Report{got})
}

const createSQL = `
	INSERT INTO project_reports (id, owner, name, look, shared, shared_project)
	SELECT $1, $2, $3, $4::jsonb, $5, NULLIF($6, '') WHERE (SELECT count(*) FROM project_reports WHERE owner = $2) < $7`

// Create saves a report for actor.
func (s *Service) Create(ctx context.Context, actor project.Actor, in Input) (*Report, error) {
	r, err := s.owner(ctx, actor)
	if err != nil {
		return nil, err
	}
	if in.Name == nil || in.Look == nil {
		return nil, refused("a report needs name and look")
	}
	to := &Report{ID: "rep_" + rand.Text(), Owner: Person{Email: r.Actor.Email}}
	if err := s.set(ctx, r, to, in); err != nil {
		return nil, err
	}
	look, err := written(to.Look)
	if err != nil {
		return nil, err
	}
	res, err := s.Entries.DB.ExecContext(ctx, createSQL,
		to.ID, to.Owner.Email, to.Name, look, to.Shared, to.with, maxReports)
	if err := said("save the report", err); err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return nil, &RefusedError{Msg: fmt.Sprintf("you have %d saved reports; delete one to save another", maxReports), Conflict: true}
	}
	s.record(ctx, r.Actor, "report_save", to)
	return to, nil
}

// owner is a reader who can keep a report: somebody with an address, who is not
// a guest.
func (s *Service) owner(ctx context.Context, actor project.Actor) (*reader, error) {
	r, err := s.reader(ctx, actor)
	switch {
	case err != nil:
		return nil, err
	case r.outside:
		return nil, notAllowed("guests cannot save reports")
	case r.Actor.Email == "":
		return nil, notAllowed("this sign-in has no email address, and a report is saved for one")
	}
	return r, nil
}

// changeSQL writes what a change names and leaves the rest as it is, so that a
// report somebody just stopped sharing is not shared again by a change of its
// name.
const changeSQL = `
	UPDATE project_reports SET name = COALESCE($3, name), look = COALESCE($4::jsonb, look), updated_at = NOW(),
	       shared = CASE WHEN $5 THEN $6 ELSE shared END, shared_project = CASE WHEN $5 THEN NULLIF($7, '') ELSE shared_project END
	 WHERE id = $1 AND owner = $2`

// Change renames a report, changes its choices or shares it.
func (s *Service) Change(ctx context.Context, actor project.Actor, id string, in Input) (*Report, error) {
	r, err := s.reader(ctx, actor)
	if err != nil {
		return nil, err
	}
	to, err := s.one(ctx, r, id)
	if err != nil {
		return nil, err
	}
	if !to.CanChange {
		return nil, notAllowed("only who saved a report changes it; save a copy of your own")
	}
	if err := s.set(ctx, r, to, in); err != nil {
		return nil, err
	}
	name, look := sql.NullString{String: to.Name, Valid: in.Name != nil}, sql.NullString{}
	if in.Look != nil {
		if look, err = written(to.Look); err != nil {
			return nil, err
		}
	}
	res, err := s.Entries.DB.ExecContext(ctx, changeSQL, id, r.Actor.Email, name, look, in.Shared != nil, to.Shared, to.with)
	if err := said("change the report", err); err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return nil, ErrNotFound
	}
	s.record(ctx, r.Actor, "report_save", to)
	return to, nil
}

func written(l Look) (sql.NullString, error) {
	raw, err := json.Marshal(l)
	if err != nil {
		return sql.NullString{}, fmt.Errorf("write what the report shows: %w", err)
	}
	return sql.NullString{String: string(raw), Valid: true}, nil
}

// record keeps a change in the audit log: who else opens the report now, and not
// what it is called.
func (s *Service) record(ctx context.Context, actor project.Actor, action string, to *Report) {
	if s.Entries.Record == nil {
		return
	}
	s.Entries.Record(ctx, actor, action, map[string]any{"report": to.ID, "owner": to.Owner.Email, "shared": to.Shared, "project": to.with})
}

// set checks what is sent and puts it in the report, which is then the answer:
// nothing is read once it is written, so an error means that nothing was.
func (s *Service) set(ctx context.Context, r *reader, to *Report, in Input) error {
	if in.Name != nil {
		if err := s.name(ctx, to, *in.Name); err != nil {
			return err
		}
	}
	if in.Look != nil {
		var err error
		if to.Look, err = readLook(in.Look); err != nil {
			return err
		}
	}
	if err := s.share(r, to, in); err != nil {
		return err
	}
	return s.shown(ctx, r, []*Report{to})
}

// name checks a name, which others may read: it is trimmed, and no credential.
func (s *Service) name(ctx context.Context, to *Report, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxName || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' }) {
		return refused("a report's name is one line of 1 to %d characters", maxName)
	}
	found, err := s.Entries.Secrets.Scan(ctx, []secretscan.Field{{Name: "the name", Value: name}})
	if err != nil {
		return fmt.Errorf("check the name for credentials: %w", err)
	}
	if len(found) > 0 {
		return refused("%s holds %s; a report's name is not a place for a credential", found[0].Field, found[0].Kind)
	}
	to.Name = name
	return nil
}

// share decides who else opens the report from now on. A persona that withholds
// sharing shares no report, as it shares no dashboard. Sharing with a project's
// team takes a role that adds to the project, as linking anything to it does. It
// is asked again at each change of a report that stays shared with the team, so
// somebody who left it changes nothing that the team opens: they can still take
// the report back, or delete it.
func (s *Service) share(r *reader, to *Report, in Input) error {
	shared, with := to.Shared, to.with
	if in.Shared != nil {
		shared, with = *in.Shared, in.Project
	}
	if shared != SharedProject {
		with = ""
	}
	if err := mayOpenTo(r, shared, with, in.Shared == nil || with == to.with); err != nil {
		return err
	}
	if shared != "" && (shared != to.Shared || with != to.with) && !s.shares(r.Actor) {
		return notAllowed("your persona cannot share items")
	}
	to.Shared, to.with = shared, with
	return nil
}

// shares reports whether actor's persona lets them share.
func (s *Service) shares(actor project.Actor) bool {
	return actor.Admin || s.MayShare == nil || s.MayShare(actor)
}

// mayOpenTo refuses what a report is not shared as, and a project that r may not
// share with. already is that the report is shared with it now.
func mayOpenTo(r *reader, shared, with string, already bool) error {
	switch {
	case shared == "" || shared == SharedEveryone:
		return nil
	case shared != SharedProject:
		return refused("shared is empty for nobody else, project or everyone")
	case with == "":
		return refused("name the project to share with")
	}
	return mayGive(r, with, already)
}

// mayGive refuses to share with a project the reader does not add to. One they do
// not open is not told from one that is not there, unless the report is shared
// with it already.
func mayGive(r *reader, with string, already bool) error {
	switch {
	case r.Writes(with):
		return nil
	case r.Opens(with):
		return notAllowed("sharing a report with a project needs Member or Lead on it")
	case already:
		return notAllowed("you are not on the team this report is shared with; choose again who can open it")
	}
	return refused("no project by that id that you are on the team of")
}

// said is a failed write in words, for the ones that are the caller's to know.
func said(doing string, err error) error {
	var pg *pq.Error
	switch {
	case err == nil:
		return nil
	case errors.As(err, &pg) && pg.Code == uniqueViolation:
		return &RefusedError{Msg: "You already have a report by that name", Conflict: true}
	case errors.As(err, &pg) && pg.Code == foreignKey: // the project was deleted meanwhile
		return refused("no project by that id that you are on the team of")
	}
	return fmt.Errorf("saved report: %s: %w", doing, err)
}

// Today is the day it is where the deployment is, which a report's dates are
// counted from when no page says another.
func (s *Service) Today() time.Time { return s.Entries.Today() }
