package scripthandler

import (
	"context"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// DataEvents keeps data event handlers (scriptevents.PostgresStore).
type DataEvents interface {
	StoredFile(ctx context.Context, ref string) (scriptevents.StoredFile, bool, error)
	AddDataHandler(ctx context.Context, h *scriptevents.DataHandler, actor string, enabled *bool) (scriptevents.DataHandler, bool, error)
	DataHandlerByID(ctx context.Context, id string) (scriptevents.DataHandler, error)
	DataHandlers(ctx context.Context, scriptID string) ([]scriptevents.DataHandler, error)
	ChangeDataHandler(ctx context.Context, h *scriptevents.DataHandler, actor string, enabled *bool) error
	EnableDataHandler(ctx context.Context, id string, enabled bool, actor string) error
	DeleteDataHandler(ctx context.Context, id string) error
}

// errNoFiles is a deployment that keeps no data event handlers.
var errNoFiles = fmt.Errorf("this deployment keeps no files for a script to run for: %w", ErrInvalid)

// setData runs the script for each new version of a file (#2439). A run reads
// the file's name and version whatever its own access, and its approvers are
// asked about that file, so only the file's owner or an administrator sets
// one. Adding a handler for a file the script already runs for turns that
// handler on; naming the handler changes its approvers and its environment
// and leaves it on or off.
func (s *Service) setData(ctx context.Context, req SetRequest) (map[string]any, error) {
	if s.Data == nil {
		return nil, errNoFiles
	}
	named, file, err := s.dataTarget(ctx, req)
	if err != nil {
		return nil, err
	}
	if err := s.checkEnvironment(ctx, req.Script, req.Environment); err != nil {
		return nil, err
	}
	want, err := s.wantedData(ctx, req, named, file)
	if err != nil {
		return nil, err
	}
	if err := s.checkEventRun(ctx, req.Script, want.Environment); err != nil {
		return nil, err
	}
	return s.saveData(ctx, req, named != nil, want)
}

// dataTarget is the handler req names, nil when it adds one, and the file it
// is about.
func (s *Service) dataTarget(ctx context.Context, req SetRequest) (named *scriptevents.DataHandler, file scriptevents.StoredFile, err error) {
	if req.Handler != "" {
		h, err := s.Data.DataHandlerByID(ctx, req.Handler)
		if err != nil {
			return nil, file, storeOr(err)
		}
		named = &h
		if req.File == "" {
			req.File = h.Reference()
		}
	}
	if file, err = s.fileFor(ctx, req.File, req.Caller); err != nil {
		return nil, file, err
	}
	if named != nil && named.Reference() != file.Reference() {
		return nil, file, fmt.Errorf("data event handler %s runs for %s, and a handler's file does not change: "+
			"add a handler for %s and delete this one: %w", named.ID, named.File, file.Name, ErrInvalid)
	}
	return named, file, nil
}

// wantedData is the handler as req would have it: what the one there is, or
// the script's one for the file, keeps, and what req sets.
func (s *Service) wantedData(ctx context.Context, req SetRequest, named *scriptevents.DataHandler, file scriptevents.StoredFile) (*scriptevents.DataHandler, error) {
	want := scriptevents.DataHandler{ScriptID: req.Script.ID, FileKind: file.Kind, FileID: file.ID}
	held, err := s.heldData(ctx, req, named, file)
	if err != nil {
		return nil, err
	}
	if held != nil {
		want.ID, want.Approvers, want.Environment = held.ID, held.Approvers, held.Environment
	}
	if req.Environment != "" {
		want.Environment = req.Environment
	}
	if req.Approvers != nil {
		if want.Approvers, err = approversOf(*req.Approvers, req.Script); err != nil {
			return nil, err
		}
	}
	return &want, nil
}

// saveData writes the handler want describes: a change to the one named, or
// one added or turned on.
func (s *Service) saveData(ctx context.Context, req SetRequest, change bool, want *scriptevents.DataHandler) (map[string]any, error) {
	if change {
		if err := s.Data.ChangeDataHandler(ctx, want, req.Email, req.Enabled); err != nil {
			return nil, storeOr(err)
		}
		got, err := s.Data.DataHandlerByID(ctx, want.ID)
		if err != nil {
			return nil, storeOr(err)
		}
		return s.dataOut(ctx, req, got, fmt.Sprintf("Data event handler %s is saved.", got.ID)), nil
	}
	got, created, err := s.Data.AddDataHandler(ctx, want, req.Email, req.Enabled)
	if err != nil {
		return nil, storeErr(err)
	}
	message := fmt.Sprintf("%s already runs for %s; the handler is %s.", req.Script.Name, got.File, onOrOff(got.Enabled))
	if created {
		message = fmt.Sprintf("Each new version of %s runs %s once, with the version on run.data. The versions it has now start nothing.",
			got.File, req.Script.Name) + offNote(got.Enabled)
	}
	return s.dataOut(ctx, req, got, message), nil
}

// dataOut is h as handler_set reports it: what changed, who approves, and
// which version it runs.
func (s *Service) dataOut(ctx context.Context, req SetRequest, h scriptevents.DataHandler, message string) map[string]any {
	if req.Approvers != nil && namesOwner(*req.Approvers, req.Script.OwnerEmail) {
		message = fmt.Sprintf("%s %s owns the script, so was left out of its approvers.", message, req.Script.OwnerEmail)
	}
	out := dataFields(req.Script, h)
	out["message"] = strings.TrimSpace(message + " " + s.environmentNote(ctx, req.Script, h.Environment))
	return out
}

// heldData is the handler req's script already holds for file, nil for none;
// a script that would hold more than MaxPerKind is refused.
func (s *Service) heldData(ctx context.Context, req SetRequest, named *scriptevents.DataHandler, file scriptevents.StoredFile) (*scriptevents.DataHandler, error) {
	if named != nil {
		return named, nil
	}
	held, err := s.Data.DataHandlers(ctx, req.Script.ID)
	if err != nil {
		return nil, storeErr(err)
	}
	for i := range held {
		if held[i].FileKind == file.Kind && held[i].FileID == file.ID {
			return &held[i], nil
		}
	}
	if len(held) >= MaxPerKind {
		return nil, fmt.Errorf("script %s already has %d data event handlers, the most a script may hold: %w", req.Script.Name, len(held), ErrNotAllowed)
	}
	return named, nil
}

// fileFor is the file ref names, once the caller may run a script for it: its
// owner, or an administrator. A file that is not theirs and one that does not
// exist are refused in the same words, so the answer tells nobody which it is.
func (s *Service) fileFor(ctx context.Context, ref string, c Caller) (scriptevents.StoredFile, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return scriptevents.StoredFile{}, fmt.Errorf("file is required: the resource or asset, by its reference (mcp:resource:<id>, "+
			"mcp:asset:<id>) or its mcp:// address: %w", ErrInvalid)
	}
	f, ok, err := s.Data.StoredFile(ctx, ref)
	switch {
	case err != nil:
		return scriptevents.StoredFile{}, storeErr(err)
	case c.Admin && !ok:
		return scriptevents.StoredFile{}, fmt.Errorf("no resource or asset is named %s: %w", ref, ErrInvalid)
	case !c.Admin && (!ok || c.Email == "" || !strings.EqualFold(f.Owner, c.Email)):
		return scriptevents.StoredFile{}, fmt.Errorf("only the owner of %s or an administrator can run an automation from it: %w", ref, ErrNotAllowed)
	}
	return f, nil
}

// File is the file ref names, for somebody who may run an automation for it
// (#3413): what adding a data event for it would find, or refuse.
func (s *Service) File(ctx context.Context, ref string, c Caller) (scriptevents.StoredFile, error) {
	if s.Data == nil {
		return scriptevents.StoredFile{}, errNoFiles
	}
	return s.fileFor(ctx, ref, c)
}

// maxApproverChars bounds one person or persona named.
const maxApproverChars = 254

// approversOf is who named comes to for sc: each once, without its owner.
func approversOf(named []string, sc *script.Script) ([]string, error) {
	out := approval.FileApprovers(named, sc.OwnerEmail)
	if len(out) > approval.MaxApprovers {
		return nil, fmt.Errorf("a handler names at most %d approvers: %w", approval.MaxApprovers, ErrInvalid)
	}
	for _, a := range out {
		if len(a) > maxApproverChars || strings.ContainsAny(a, " \t\r\n,;") {
			return nil, fmt.Errorf("an approver is one person's email address or one persona's name: %w", ErrInvalid)
		}
	}
	return out, nil
}

func namesOwner(named []string, owner string) bool {
	for _, a := range named {
		if owner != "" && strings.EqualFold(strings.TrimSpace(a), owner) {
			return true
		}
	}
	return false
}

// dataFields is one data event handler as the commands report it.
func dataFields(sc *script.Script, h scriptevents.DataHandler) map[string]any {
	out := map[string]any{
		fieldHandler: h.ID, fieldKind: KindData, fieldName: sc.Name,
		"file": h.Reference(), "file_kind": h.FileKind, "file_name": h.File, "approvers": h.Approvers,
		fieldEnabled: h.Enabled, fieldEnvironment: h.Environment,
		fieldCreatedBy: h.CreatedBy, "created_at": h.CreatedAt, "updated_by": h.UpdatedBy, "updated_at": h.UpdatedAt,
	}
	if h.Approvers == nil {
		out["approvers"] = []string{}
	}
	if h.Last != nil {
		out["last_version"] = h.Last
	}
	if h.NotRun != nil {
		out["versions_not_run"] = h.NotRun
	}
	return out
}

// describeData is one data event handler with what its next version does.
func (s *Service) describeData(ctx context.Context, h Handler, sc *script.Script) (map[string]any, error) {
	d, err := s.Data.DataHandlerByID(ctx, h.ID)
	if err != nil {
		return nil, storeOr(err)
	}
	out := dataFields(sc, d)
	if d.File == "" {
		out["file_deleted"], out[fieldCannotRun] = true, fmt.Sprintf("the %s it watched was deleted", d.FileKind)
		return out, nil
	}
	return s.withEvent(ctx, out, sc, d.Environment), nil
}

// enableData turns a data event handler on or off. Turning one on is held to
// the rule adding one is; turning one off is anyone's who may act on the
// script.
func (s *Service) enableData(ctx context.Context, h Handler, enabled bool, c Caller) error {
	if enabled {
		d, err := s.Data.DataHandlerByID(ctx, h.ID)
		if err != nil {
			return storeOr(err)
		}
		if _, err := s.fileFor(ctx, d.Reference(), c); err != nil {
			return err
		}
	}
	if err := s.Data.EnableDataHandler(ctx, h.ID, enabled, c.Email); err != nil {
		return storeOr(err)
	}
	return nil
}

// moveData points a data event handler at the environment its runs execute in.
func (s *Service) moveData(ctx context.Context, id, env, actor string) error {
	d, err := s.Data.DataHandlerByID(ctx, id)
	if err != nil {
		return storeOr(err)
	}
	d.Environment = env
	if err := s.Data.ChangeDataHandler(ctx, &d, actor, nil); err != nil {
		return storeOr(err)
	}
	return nil
}
