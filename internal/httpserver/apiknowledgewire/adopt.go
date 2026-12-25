package apiknowledgewire

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/apiknowledge"
	"github.com/txn2/mcp-data-platform/internal/automation/autocreate"
	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/internal/platform/scripttest"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/vendortemplates"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// importGate is why the platform's save gate refuses a vendor automation at
// import, "" when it passes: lint, format, tests replaying the recordings
// the archive carries, and the libraries it loads read from the archive
// before the stored versions. It saves nothing.
func (f *Feature) importGate(ctx context.Context, catalog string, a apiknowledge.Automation, carried map[string][]byte, libs scriptlib.Source) string {
	if ns, ok := libs.(scriptlib.Namespaced); ok {
		ctx = scriptlib.WithNamespaced(ctx, ns)
	}
	res := f.gate.Check(ctx, scriptsave.Request{
		Name: catalog + "/" + a.Name, Source: a.Source, Params: a.Params, Carried: carried,
		Caller: scriptsave.Caller{Email: knowledgepage.VendorAuthor(catalog)},
	})
	return res.Refusal
}

// adopt saves a copy of a template as an automation the person owns: through
// the same save gate as any save, with the template's recordings carried for
// its tests, its catalog connection parameter narrowed to the connections
// they reach. It runs as them.
func (f *Feature) adopt(ctx context.Context, a vendortemplates.Adoption) (*script.Script, string, error) {
	if refusal, err := f.nameTaken(ctx, a); err != nil || refusal != "" {
		return nil, refusal, err
	}
	recs, refusal, err := f.carry(ctx, a.Template)
	if err != nil || refusal != "" {
		return nil, refusal, err
	}
	caller := f.caller(a.Caller)
	res := f.gate.Check(ctx, scriptsave.Request{Name: a.Name, Source: a.Template.Source, Params: a.Template.Params, Caller: caller, Carried: recs.data})
	if res.Refused() {
		return nil, res.Refusal, nil
	}
	sc := &script.Script{
		Name: a.Name, DisplayName: a.DisplayName, Description: a.Template.Description, OwnerEmail: a.Caller.Email, Enabled: true,
		Status: script.StatusActive, Tags: []string{},
		Params: vendortemplates.Narrowed(a.Template.Params, a.Connection, a.Connections),
	}
	res.Apply(sc)
	if err := sc.Validate(); err != nil {
		return nil, err.Error(), nil //nolint:nilerr // a refusal is the person's to read, not a failure
	}
	if err := f.scripts.Create(ctx, sc, script.Author{Email: a.Caller.Email, Roles: a.Caller.Roles}); err != nil {
		return nil, "", err
	}
	if err := f.keep(ctx, sc, recs, caller); err != nil {
		return nil, "", err
	}
	return sc, "", nil
}

// nameTaken refuses a name the person already gave an automation.
func (f *Feature) nameTaken(ctx context.Context, a vendortemplates.Adoption) (string, error) {
	existing, err := f.scripts.GetByName(ctx, a.Caller.Email, a.Name)
	switch {
	case err == nil && existing != nil:
		return fmt.Sprintf("you already have an automation named %s; choose another name", a.Name), nil
	case err != nil && !errors.Is(err, script.ErrNotFound):
		return "", err
	}
	return "", nil
}

// carry reads the recordings a template's tests replay: ones this
// deployment does not hold are saved with the copy, and one held here with
// other content refuses it, so a vendor's recording never replaces one of
// the deployment's.
func (f *Feature) carry(ctx context.Context, t apiknowledge.VendorAutomation) (carriedRecordings, string, error) {
	carried, fresh := map[string][]byte{}, map[string]bool{}
	named := scripttest.RecordingsNamed(t.Source)
	if len(named) == 0 || f.gate.Recordings == nil {
		return carriedRecordings{data: carried, fresh: fresh}, "", nil
	}
	for _, id := range named {
		data, ok := t.Recordings[id]
		if !ok {
			continue
		}
		stored, gerr := f.gate.Recordings.Get(ctx, id)
		switch {
		case errors.Is(gerr, scriptrec.ErrNotFound):
			carried[id], fresh[id] = data, true
		case gerr != nil:
			return carriedRecordings{}, "", fmt.Errorf("reading recording %s: %w", id, gerr)
		case !scriptrec.Same(stored.Data, data):
			return carriedRecordings{}, fmt.Sprintf("the template's recording %s is held here with other content, so it was not copied", id), nil
		default:
			carried[id] = data
		}
	}
	return carriedRecordings{data: carried, fresh: fresh}, "", nil
}

// carriedRecordings is the recordings a copy's tests replay, and which of
// them this deployment does not hold yet.
type carriedRecordings struct {
	data  map[string][]byte
	fresh map[string]bool
}

// keep saves the copy's fresh recordings and marks the ones its tests name.
func (f *Feature) keep(ctx context.Context, sc *script.Script, recs carriedRecordings, caller scriptsave.Caller) error {
	for id, data := range recs.data {
		if !recs.fresh[id] {
			continue
		}
		if err := f.gate.Recordings.Save(ctx, scriptrec.Stored{
			RunID: id, ScriptID: sc.ID, ScriptName: sc.Name, Kind: scriptrec.KindDraft, RecordedBy: caller.Email,
			SourceSHA256: scriptrec.SourceHash(sc.Source), Succeeded: true, Bytes: len(data), Data: data,
			ArgumentsNotKeptOn: scriptrec.NotKeptOn(data),
		}); err != nil {
			return fmt.Errorf("storing recording %s: %w", id, err)
		}
	}
	f.gate.Saved(ctx, sc, caller, 0)
	return nil
}

// caller is the person saving, as the gate reads them.
func (f *Feature) caller(c vendortemplates.Caller) scriptsave.Caller {
	out := scriptsave.Caller{Email: c.Email, Roles: c.Roles, Admin: f.isAdmin(c.Roles)}
	if held := f.personas.HeldForRoles(c.Roles); len(held) > 0 {
		out.Persona = held[0].Name
	}
	return out
}

// MountPortal registers the portal's template routes behind wrap.
func (f *Feature) MountPortal(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	if f == nil {
		return
	}
	vendortemplates.Register(mux, wrap, vendortemplates.Config{
		Caller: func(r *http.Request) (vendortemplates.Caller, bool) {
			u := access.GetUser(r.Context())
			if u == nil {
				return vendortemplates.Caller{}, false
			}
			return vendortemplates.Caller{Email: u.Email, Roles: u.Roles}, true
		},
		Visible:   func(_ context.Context, roles []string) []string { return f.visible(roles) },
		Vendor:    f.vendorName,
		Reach:     func(_ context.Context, roles []string, catalog string) []string { return f.reach(roles, catalog) },
		Knowledge: f.store,
		Usable:    f.usable,
		CodeName:  f.codeName,
		Adopt:     f.adopt,
		Loads:     f.loads,
		Trusted:   func(_ context.Context, catalog string) bool { return len(f.trusted(context.Background())[catalog]) > 0 },
	})
}

// usable is every connection somebody with the roles can use.
func (f *Feature) usable(ctx context.Context, roles []string) []connreach.Connection {
	return connreach.New(connreach.Deps{Toolkits: f.p.ToolkitRegistry(), Personas: f.personas, Stored: platform.StoredConnections(f.p)}).
		ForRoles(ctx, roles, f.p.Config().Admin.Persona)
}

// codeName is the free name in code for a copy, or why its name is refused.
func (f *Feature) codeName(ctx context.Context, owner, display string) (name, refusal string, err error) {
	name, err = autocreate.Names{DB: f.p.DB()}.Free(ctx, owner, display)
	if refused, ok := errors.AsType[*autocreate.RefusedError](err); ok {
		return "", refused.Msg, nil
	}
	if err != nil {
		return "", "", fmt.Errorf("choosing the name in code: %w", err)
	}
	return name, "", nil
}

// loads is the vendor library versions a script's current source loads.
func (f *Feature) loads(ctx context.Context, id string) ([]string, error) {
	sc, err := f.scripts.GetByID(ctx, id)
	if errors.Is(err, script.ErrNotFound) {
		return nil, apiknowledge.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, l := range sc.Loads {
		if strings.Contains(l, "/") {
			out = append(out, l)
		}
	}
	return out, nil
}
