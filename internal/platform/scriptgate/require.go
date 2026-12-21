package scriptgate

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/internal/runwait"
	"github.com/txn2/mcp-data-platform/internal/storedfile"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// asked is a run stopped at a version nobody has approved.
type asked struct {
	file      approval.File
	approvers []string
}

// Error implements error.
func (a *asked) Error() string {
	return fmt.Sprintf("version %d of %s is not approved, and the run waits for it", a.file.Version, a.file.Name)
}

// question is one call of platform.require_approved.
type question struct {
	ref       string
	approvers []string
	// owner is whose script asks: they are not one of its approvers.
	owner string
}

// Require answers platform.require_approved for the session ctx opened
// (scriptsession.FileGate): the version approved, an error that stops the
// script for one that is not, and for a draft that writes nothing the version
// as it is, with a note of what a run would do.
func (m *Manager) Require(ctx context.Context, args map[string]any) (map[string]any, error) {
	p, _ := ctx.Value(passKey{}).(*Pass)
	pc := m.cfg.Caller(ctx)
	if pc == nil {
		return nil, errors.New("the platform cannot tell who the script runs as, so it cannot look for an approval")
	}
	ctx = middleware.WithPlatformContext(ctx, pc)
	q := question{owner: pc.UserEmail, approvers: strs(args[scriptsession.KeyApprovers])}
	q.ref, _ = args[scriptsession.KeyFile].(string)
	if len(q.approvers) > approval.MaxApprovers {
		return nil, fmt.Errorf("the call names %d approvers; name at most %d", len(q.approvers), approval.MaxApprovers)
	}
	file, err := m.find(ctx, p, &q)
	if err != nil {
		return nil, err
	}
	kept, err := m.hold(ctx, p, file)
	if err != nil {
		return nil, err
	}
	d, err := m.cfg.Approvals.FileDecision(ctx, approval.SubmitFile{Owner: q.owner, File: *kept, Approvers: q.approvers})
	if err != nil {
		return nil, err
	}
	p.note(kept, d)
	if d != nil && d.Status != approval.StatusApproved {
		return nil, declined(kept, d)
	}
	answer := map[string]any{
		scriptsession.KeyVersion: kept.Version, "reference": kept.Reference, "name": kept.Name,
	}
	if d == nil {
		return m.undecided(ctx, p, &q, kept, answer)
	}
	answer["approved_by"] = d.DecidedBy
	return answer, nil
}

// undecided is a version nobody has decided on: a run stops at it, and a draft
// that writes nothing goes on with it and says what a run would do.
func (*Manager) undecided(ctx context.Context, p *Pass, q *question, kept *approval.File, answer map[string]any) (map[string]any, error) {
	if p != nil && !runstate.AdminsOnly(p.run.Trigger) {
		return nil, &asked{file: *kept, approvers: q.approvers}
	}
	if _, serving := scriptsession.EndpointOf(ctx); scriptsession.NoWrites(ctx) && !serving {
		answer[scriptsession.KeyNote] = fmt.Sprintf("version %d of %s is not approved: a saved run would stop here and wait for %s",
			kept.Version, kept.Name, Deciders(q.approvers, q.owner))
		return answer, nil
	}
	return nil, fmt.Errorf("version %d of %s is not approved, and nothing here waits for it: only a run started by run_script, the portal, "+
		"a schedule, a webhook event or a data event asks for an approval. Start one to ask for it", kept.Version, kept.Name)
}

// find is the file a question names, as the session could open it: at the
// version the run is held to, else the one the run was started for, else the
// newest.
func (m *Manager) find(ctx context.Context, p *Pass, q *question) (*storedfile.File, error) {
	ref := refscheme.Canon(strings.TrimSpace(q.ref))
	if _, _, ok := approval.FileOf(ref); !ok && !refscheme.IsResourceAddress(ref) {
		return nil, fmt.Errorf("%q does not name a resource or an asset. Only their versions are approved: "+
			"for a table, ask for the file it was made from", q.ref)
	}
	file, err := m.cfg.Files.Find(ctx, ref, storedfile.Want{})
	if err != nil || p == nil {
		return file, err
	}
	data := dataOf(p.run.Data)
	if data.Reference != file.Reference {
		return file, nil
	}
	if len(q.approvers) == 0 {
		q.approvers = data.Approvers
	}
	kind, id, _ := approval.FileOf(file.Reference)
	if _, held := p.held.Held(kind, id); held || data.Version == file.Version {
		return file, nil
	}
	return m.cfg.Files.Find(ctx, ref, storedfile.Want{Version: data.Version})
}

// hold holds the session to a file's version, and for a run keeps the version
// until the run ends. It is kept before it is read, so a version that was
// there when it was held stays there.
func (m *Manager) hold(ctx context.Context, p *Pass, file *storedfile.File) (*approval.File, error) {
	kind, id, _ := approval.FileOf(file.Reference)
	if p != nil {
		if err := m.cfg.Store.Hold(ctx, p.run.ID, kind, id, file.Version); err != nil {
			return nil, err
		}
	}
	row, there, err := m.cfg.Store.Version(ctx, kind, id, file.Version)
	if err != nil {
		return nil, err
	}
	if !there {
		return nil, fmt.Errorf("run the script again: %w", &storedfile.VersionGoneError{Reference: file.Reference, Version: file.Version})
	}
	producedby.RunOf(ctx).Hold(kind, id, row.At)
	return &approval.File{
		Kind: kind, ID: id, Reference: file.Reference, Name: cmp.Or(row.Name, file.Name), Version: file.Version,
		SizeBytes: row.At.SizeBytes, SHA256: row.SHA256, SavedBy: row.SavedBy, SavedAt: row.SavedAt, Kept: true,
	}, nil
}

// note records on the run what it asked about.
func (p *Pass) note(f *approval.File, d *approval.Request) {
	if p == nil {
		return
	}
	n := runwait.File{Reference: f.Reference, Name: f.Name, Version: f.Version, Approved: d != nil && d.Status == approval.StatusApproved}
	if i := slices.IndexFunc(p.files, func(x runwait.File) bool { return x.Reference == n.Reference }); i >= 0 {
		p.files[i] = n
		return
	}
	p.files = append(p.files, n)
}

// declined is what a script is told of a version somebody turned down: it is
// not asked about again.
func declined(f *approval.File, d *approval.Request) error {
	var on, why string
	if d.DecidedAt != nil {
		on = " on " + d.DecidedAt.UTC().Format("January 2")
	}
	if d.DecisionComment != "" {
		why = ": " + d.DecisionComment
	}
	return fmt.Errorf("version %d of %s was declined by %s%s%s. A newer version of the file can be approved",
		f.Version, f.Name, d.DecidedBy, on, why)
}

// Deciders is who a version a script of owner's asks about is put to.
func Deciders(approvers []string, owner string) string {
	named := approval.FileApprovers(approvers, owner)
	return strings.Join(append(named, "an administrator"), " or ")
}

// data is a run's data event as the gate reads it.
type data struct {
	Reference string
	Version   int
	Approvers []string
}

// dataOf reads run.data, zero for a run no data event started.
func dataOf(raw map[string]any) data {
	d := data{Approvers: strs(raw[scriptsession.KeyApprovers])}
	d.Reference, _ = raw["reference"].(string)
	switch n := raw["version"].(type) {
	case int:
		d.Version = n
	case float64:
		d.Version = int(n)
	}
	return d
}

// strs is a JSON list's strings.
func strs(v any) []string {
	if typed, ok := v.([]string); ok {
		return typed
	}
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
