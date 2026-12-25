package approval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/refscheme"
)

const (
	// SubjectFile is one version of a stored file a run asked to have approved
	// before it reads it (#2439): Version is its number and SourceSHA256 the
	// hash of its bytes.
	SubjectFile = "file_version"
	// PurposeFileRead lets the runs that asked read that version, and no other.
	PurposeFileRead = "file_read"
	// KindFile is the kind a list shows such a request under.
	KindFile = "file"
)

// The kinds of stored file a request is about.
const (
	FileResource = "resource"
	FileAsset    = "asset"
)

// FileSubject is a file request's subject.
type FileSubject struct {
	File *File `json:"file,omitempty"`
	// decidedAsAdmin is whether an administrator made the decision, which
	// holds for every script whoever it named to approve.
	decidedAsAdmin bool
}

// File is the version asked about, as it was when the request was filed, and
// what stands around it now.
type File struct {
	// Kind is resource or asset, and ID the file's within its kind.
	Kind      string    `json:"kind" example:"resource"`
	ID        string    `json:"id" example:"8c1f0b7ad1e24b6c9a53e2f7c6d4b8a1"`
	Reference string    `json:"reference" example:"mcp:resource:8c1f0b7ad1e24b6c9a53e2f7c6d4b8a1"`
	Name      string    `json:"name" example:"locations.csv"`
	Version   int       `json:"version" example:"7"`
	SizeBytes int64     `json:"size_bytes" example:"49152"`
	SHA256    string    `json:"sha256,omitempty"`
	SavedBy   string    `json:"saved_by,omitempty" example:"sam@example.com"`
	SavedAt   time.Time `json:"saved_at"`
	// Kept is whether the version still exists.
	Kept bool `json:"kept"`
	// ApprovedBefore is the newest older version that was approved, nil for
	// none.
	ApprovedBefore *FileApproved `json:"approved_before,omitempty"`
	// CompareWith is the kept version to read this one against: the one
	// approved before, else the one before it. 0 is none.
	CompareWith int `json:"compare_with,omitempty" example:"6"`
	// Script is the automation that asked first, kept by name: the request is
	// about the file, and outlives an automation that is deleted.
	Script string `json:"script,omitempty" example:"sync-locations"`
	// NeededBy are the scripts whose runs asked, by name.
	NeededBy []FileNeed `json:"needed_by"`
	// Others is how many more scripts need it, which belong to other people
	// and are named only to those who decide.
	Others int `json:"others,omitempty" example:"1"`
}

// FileApproved is an earlier version that was approved.
type FileApproved struct {
	Version int        `json:"version" example:"6"`
	By      string     `json:"by" example:"dana@example.com"`
	At      *time.Time `json:"at,omitempty"`
}

// FileNeed is one script that needs the version, with how many of its runs
// asked for it and how many still wait.
type FileNeed struct {
	ScriptID string `json:"script_id"`
	Script   string `json:"script" example:"sync-locations"`
	Owner    string `json:"owner" example:"sam@example.com"`
	Runs     int    `json:"runs" example:"2"`
	Waiting  int    `json:"waiting" example:"2"`
}

// FileOf is a file's reference in its two parts, ok false for a reference to
// anything but a resource or an asset by id.
func FileOf(reference string) (kind, id string, ok bool) {
	if id, found := strings.CutPrefix(reference, refscheme.Resource); found && id != "" {
		return FileResource, id, true
	}
	if id, found := strings.CutPrefix(reference, refscheme.Asset); found && id != "" {
		return FileAsset, id, true
	}
	return "", "", false
}

// MaxApprovers is how many people and personas may be named to approve one
// version.
const MaxApprovers = 20

// FileApprovers is who a script's named approvers come to: each once, in one
// order, without the script's owner. Nobody left is the administrators. Two
// scripts that name the same people ask one question.
func FileApprovers(named []string, owner string) []string {
	out := []string{}
	for _, a := range named {
		a = strings.TrimSpace(a)
		if strings.Contains(a, "@") {
			a = strings.ToLower(a)
		}
		if a != "" && !strings.EqualFold(a, owner) && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	slices.Sort(out)
	return out
}

// SubmitFile is a version a run needs approved.
type SubmitFile struct {
	Script string
	// Owner is the script's owner, who is told how it was decided and does
	// not decide it.
	Owner     string
	File      File
	Approvers []string
}

// SubmitFile files the request for a version, or answers the one already
// waiting for the same approvers. They are told once, when it is filed.
func (s *Service) SubmitFile(ctx context.Context, in SubmitFile) (*Request, error) {
	if in.Owner == "" {
		return nil, refused("a request belongs to a person: the automation has no owner with an email")
	}
	// Decided while the run was stopping: it waits on that decision, which the
	// next sweep moves it on from, and nobody is asked again.
	if r, err := s.FileDecision(ctx, in); err != nil || r != nil {
		return r, err
	}
	until := s.now().Add(PlanLife)
	r := &Request{
		ID: NewID(), SubjectKind: SubjectFile, Purpose: PurposeFileRead, ScriptName: in.Script,
		Version: in.File.Version, SourceSHA256: in.File.SHA256, RequesterEmail: in.Owner,
	}
	in.File.Script = in.Script
	r.File, r.Approvers, r.ExpiresAt = &in.File, FileApprovers(in.Approvers, in.Owner), &until
	err := s.Store.Insert(ctx, r)
	if errors.Is(err, ErrPending) {
		return s.pendingFile(ctx, r)
	}
	if err != nil {
		return nil, fmt.Errorf("filing the request: %w", err)
	}
	s.notifyRequested(ctx, Actor{Email: in.Owner}, r, func(ctx context.Context) []string { return s.fileApprovers(ctx, r) })
	return r, nil
}

// pendingFile is the request already waiting for r's version and approvers.
func (s *Service) pendingFile(ctx context.Context, r *Request) (*Request, error) {
	all, err := s.fileRequests(ctx, r.File.Kind, r.File.ID, r.Version)
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].Status == StatusPending && slices.Equal(all[i].Approvers, r.Approvers) {
			return &all[i], nil
		}
	}
	// Decided since the insert found it waiting.
	if d, err := s.FileDecision(ctx, SubmitFile{Owner: r.RequesterEmail, File: *r.File, Approvers: r.Approvers}); err != nil || d != nil {
		return d, err
	}
	return nil, ErrPending
}

// fileApprovers are who a file request is told to: each person named, the
// people of each persona named, and the administrators when that is nobody.
func (s *Service) fileApprovers(ctx context.Context, r *Request) []string {
	out := []string{}
	for _, a := range r.Approvers {
		switch {
		case strings.Contains(a, "@"):
			out = append(out, a)
		case a != Administrators && s.Members != nil:
			out = append(out, s.Members(ctx, a)...)
		}
	}
	named := each(out)
	if s.Approvers == nil || len(named) > 0 && !slices.Contains(r.Approvers, Administrators) {
		return named
	}
	return each(append(out, s.Approvers(ctx)...))
}

// each is every address of people once, in the order they were named.
func each(people []string) []string {
	out := []string{}
	for _, p := range people {
		if p = strings.ToLower(p); p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// fileStore is the half of the store file requests need beside a request's
// own.
type fileStore interface {
	FileRequests(ctx context.Context, kind, id string, version int) ([]Request, error)
}

// fileRequests are the requests about a version, or about every version for
// 0: the one waiting first, then most recently decided first.
func (s *Service) fileRequests(ctx context.Context, kind, id string, version int) ([]Request, error) {
	st, ok := s.Store.(fileStore)
	if !ok {
		return nil, nil
	}
	return st.FileRequests(ctx, kind, id, version)
}

// FileDecision is the decision on a version that holds for the script that
// needs it: the last one, approved or declined. It is nil while nobody has made
// one. Another version's decision never answers for this one.
func (s *Service) FileDecision(ctx context.Context, in SubmitFile) (*Request, error) {
	all, err := s.fileRequests(ctx, in.File.Kind, in.File.ID, in.File.Version)
	if err != nil {
		return nil, err
	}
	approvers := FileApprovers(in.Approvers, in.Owner)
	var holds *Request
	for i := range all {
		r := &all[i]
		if (r.Status == StatusApproved || r.Status == StatusDenied) && r.holdsFor(in.Owner, approvers) {
			holds = r
			break
		}
	}
	return holds, nil
}

// holdsFor reports whether the decision on r is one the approvers a script
// named could make: an administrator's always, and never its owner's.
func (r *Request) holdsFor(owner string, approvers []string) bool {
	switch {
	case r.decidedAsAdmin:
		return true
	case strings.EqualFold(r.DecidedBy, owner):
		return false
	}
	return slices.Equal(r.Approvers, approvers) || slices.Contains(approvers, strings.ToLower(r.DecidedBy))
}

// needs reports whether a script of email's asked for the version r is about.
func (r *Request) needs(email string) bool {
	if r.File == nil || email == "" {
		return false
	}
	return slices.ContainsFunc(r.File.NeededBy, func(n FileNeed) bool { return strings.EqualFold(n.Owner, email) })
}

// hideOthers leaves out the automations of other people that need the version,
// for a reader who does not decide on it, and counts them.
func (r *Request) hideOthers(actor Actor) {
	if r.File == nil || actor.Admin || namedApprover(actor, r) {
		return
	}
	mine := []FileNeed{}
	for _, n := range r.File.NeededBy {
		if strings.EqualFold(n.Owner, actor.Email) {
			mine = append(mine, n)
		}
	}
	file := *r.File
	file.NeededBy, file.Others = mine, len(file.NeededBy)-len(mine)
	r.File = &file
}

// mayDecideFile refuses an actor who may not decide a file request: one whose
// own automation asked, and one its approvers do not name. An administrator
// always may.
func mayDecideFile(actor Actor, r *Request) error {
	switch {
	case actor.Admin:
		return nil
	case strings.EqualFold(actor.Email, r.RequesterEmail) || r.needs(actor.Email):
		return fmt.Errorf("your automation needs this version, so somebody else it names, or an administrator, decides it: %w", ErrNotAllowed)
	case !namedApprover(actor, r):
		return fmt.Errorf("only %s decide this request: %w", strings.Join(append(slices.Clone(r.Approvers), "an administrator"), " or "), ErrNotAllowed)
	}
	return nil
}

// checkFile refuses approving a version that is gone.
func checkFile(r *Request) error {
	if r.File == nil || !r.File.Kept {
		return refused("version %d of the file no longer exists; it cannot be approved", r.Version)
	}
	return nil
}

// withdrawsFile refuses taking back a request another person's automation
// waits on too.
func withdrawsFile(actor Actor, r *Request) error {
	if r.File == nil || actor.Admin {
		return nil
	}
	for _, n := range r.File.NeededBy {
		if n.Waiting > 0 && !strings.EqualFold(n.Owner, actor.Email) {
			return fmt.Errorf("another person's automation waits on this request too; cancel your own run instead: %w", ErrNotAllowed)
		}
	}
	return nil
}

// describeFile is a file request's sentence.
func describeFile(r *Request) string {
	name := "a file"
	if r.File != nil {
		name = r.File.Name
	}
	return fmt.Sprintf("version %d of %s to be read by the automation %s", r.Version, name, r.ScriptName)
}

const (
	fileRequestsSQL = `SELECT ` + requestColumns + requestFrom + `
	 WHERE r.subject_kind = 'file_version' AND r.file->>'kind' = $1 AND r.file->>'id' = $2 AND ($3 = 0 OR r.version = $3)
	 ORDER BY (r.status = 'pending') DESC, r.decided_at DESC NULLS LAST, r.created_at DESC LIMIT 200`
	// What stands around each request's version now: whether it is kept, the
	// approved version before it, the kept one before it, and who needs it.
	fileAroundSQL = `SELECT a.id,
	       EXISTS (SELECT 1 FROM file_versions v WHERE v.kind = a.file->>'kind' AND v.file_id = a.file->>'id' AND v.version = a.version),
	       (SELECT jsonb_build_object('version', p.version, 'by', p.decided_by, 'at', p.decided_at) FROM approval_requests p
	         WHERE p.subject_kind = 'file_version' AND p.file->>'kind' = a.file->>'kind' AND p.file->>'id' = a.file->>'id'
	           AND p.status = 'approved' AND p.version < a.version ORDER BY p.version DESC, p.decided_at DESC LIMIT 1),
	       ARRAY(SELECT v.version FROM file_versions v
	              WHERE v.kind = a.file->>'kind' AND v.file_id = a.file->>'id' AND v.version < a.version ORDER BY v.version DESC LIMIT 200),
	       COALESCE((SELECT jsonb_agg(n ORDER BY n.script) FROM (
	                   SELECT s.id AS script_id, s.name AS script, s.owner_email AS owner, COUNT(*) AS runs,
	                          COUNT(*) FILTER (WHERE w.status = 'waiting') AS waiting
	                     FROM script_runs w JOIN scripts s ON s.id = w.script_id
	                    WHERE w.request_id = a.id GROUP BY s.id) n), '[]')
	  FROM approval_requests a WHERE a.id = ANY($1) AND a.subject_kind = 'file_version'`
)

// FileRequests implements fileStore.
func (p *PostgresStore) FileRequests(ctx context.Context, kind, id string, version int) ([]Request, error) {
	return p.requests(ctx, fileRequestsSQL, kind, id, version)
}

// around fills in what stands around the file requests among rs.
func (p *PostgresStore) around(ctx context.Context, rs []Request) error {
	files := map[string]*File{}
	for i := range rs {
		if rs[i].File != nil {
			files[rs[i].ID] = rs[i].File
		}
	}
	if len(files) == 0 {
		return nil
	}
	ids := make([]string, 0, len(files))
	for id := range files {
		ids = append(ids, id)
	}
	rows, err := p.db.QueryContext(ctx, fileAroundSQL, pq.Array(ids))
	if err != nil {
		return fmt.Errorf("reading the files requests are about: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := scanAround(rows, files); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading the files requests are about: %w", err)
	}
	return nil
}

// scanAround reads one request's row into the file it is about.
func scanAround(row rowScanner, files map[string]*File) error {
	var (
		id             string
		kept           bool
		before, needed []byte
		older          pq.Int64Array
	)
	if err := row.Scan(&id, &kept, &before, &older, &needed); err != nil {
		return fmt.Errorf("reading the file a request is about: %w", err)
	}
	f := files[id]
	f.Kept, f.NeededBy, f.CompareWith = kept, []FileNeed{}, 0
	if err := json.Unmarshal(needed, &f.NeededBy); err != nil {
		return fmt.Errorf("reading who needs a version: %w", err)
	}
	if len(older) > 0 {
		f.CompareWith = int(older[0])
	}
	if len(before) == 0 {
		return nil
	}
	f.ApprovedBefore = &FileApproved{}
	if err := json.Unmarshal(before, f.ApprovedBefore); err != nil {
		return fmt.Errorf("reading the version approved before: %w", err)
	}
	if slices.Contains(older, int64(f.ApprovedBefore.Version)) {
		f.CompareWith = f.ApprovedBefore.Version
	}
	return nil
}

// encodeFile is a file subject as stored, nil for a request that has none.
func encodeFile(f *File) ([]byte, error) {
	if f == nil {
		return nil, nil
	}
	raw, err := json.Marshal(f)
	if err != nil {
		return nil, fmt.Errorf("encoding the file: %w", err)
	}
	return raw, nil
}
