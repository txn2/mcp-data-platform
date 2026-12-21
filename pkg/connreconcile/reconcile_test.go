package connreconcile

import (
	"errors"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/connstate"
	"github.com/txn2/mcp-data-platform/pkg/query"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
)

// recordingToolkit is a registry.Toolkit that also implements
// toolkit.ConnectionManager, recording the Add/Remove call order so the
// reconciler's sequencing can be asserted.
type recordingToolkit struct {
	kind      string
	name      string
	has       bool
	addErr    error
	removeErr error

	events     []string
	addConfigs []map[string]any
}

func (t *recordingToolkit) Kind() string                          { return t.kind }
func (t *recordingToolkit) Name() string                          { return t.name }
func (*recordingToolkit) Connection() string                      { return "" }
func (*recordingToolkit) Tools() []string                         { return nil }
func (*recordingToolkit) RegisterTools(_ *mcp.Server)             {}
func (*recordingToolkit) SetSemanticProvider(_ semantic.Provider) {}
func (*recordingToolkit) SetQueryProvider(_ query.Provider)       {}
func (*recordingToolkit) Close() error                            { return nil }

func (t *recordingToolkit) HasConnection(string) bool { return t.has }
func (t *recordingToolkit) AddConnection(name string, config map[string]any) error {
	t.events = append(t.events, "add:"+name)
	t.addConfigs = append(t.addConfigs, config)
	return t.addErr
}

func (t *recordingToolkit) RemoveConnection(name string) error {
	t.events = append(t.events, "remove:"+name)
	return t.removeErr
}

// updatingToolkit is a recordingToolkit that also implements
// toolkit.ConnectionUpdater: a change to a connection it holds is handed to
// it as one, and a removal on it is a deletion.
type updatingToolkit struct {
	recordingToolkit
	updateErr error
}

func (t *updatingToolkit) UpdateConnection(name string, config map[string]any) error {
	t.events = append(t.events, "update:"+name)
	t.addConfigs = append(t.addConfigs, config)
	return t.updateErr
}

// adoptingToolkit is a recordingToolkit that also implements
// toolkit.ConnectionAdopter: a peer's announcement is handed to it whole.
type adoptingToolkit struct {
	recordingToolkit
	adoptErr error
}

func (t *adoptingToolkit) AdoptConnection(name string, config map[string]any) error {
	t.events = append(t.events, "adopt:"+name)
	t.addConfigs = append(t.addConfigs, config)
	return t.adoptErr
}

// plainToolkit implements registry.Toolkit but NOT ConnectionManager, so the
// reconciler must skip it even when its kind matches.
type plainToolkit struct{ kind, name string }

func (t *plainToolkit) Kind() string                          { return t.kind }
func (t *plainToolkit) Name() string                          { return t.name }
func (*plainToolkit) Connection() string                      { return "" }
func (*plainToolkit) Tools() []string                         { return nil }
func (*plainToolkit) RegisterTools(_ *mcp.Server)             {}
func (*plainToolkit) SetSemanticProvider(_ semantic.Provider) {}
func (*plainToolkit) SetQueryProvider(_ query.Provider)       {}
func (*plainToolkit) Close() error                            { return nil }

func mustRegister(t *testing.T, tks ...registry.Toolkit) *registry.Registry {
	t.Helper()
	reg := registry.NewRegistry()
	for _, tk := range tks {
		if err := reg.Register(tk); err != nil {
			t.Fatalf("register toolkit: %v", err)
		}
	}
	return reg
}

func TestReconciler_Remove(t *testing.T) {
	const kind, name = "api", "c1"

	t.Run("removes only from matching toolkits that hold the connection", func(t *testing.T) {
		match := &recordingToolkit{kind: kind, name: "match", has: true}
		absent := &recordingToolkit{kind: kind, name: "absent", has: false}
		otherKind := &recordingToolkit{kind: "s3", name: "other", has: true}
		reg := mustRegister(t, match, absent, otherKind)

		failures := New(reg).Remove(kind, name)

		if len(failures) != 0 {
			t.Fatalf("expected no failures, got %v", failures)
		}
		if got := match.events; len(got) != 1 || got[0] != "remove:c1" {
			t.Errorf("matching toolkit events = %v, want [remove:c1]", got)
		}
		if len(absent.events) != 0 {
			t.Errorf("absent toolkit must not be touched, got %v", absent.events)
		}
		if len(otherKind.events) != 0 {
			t.Errorf("other-kind toolkit must not be touched, got %v", otherKind.events)
		}
	})

	t.Run("reports a remove failure as PhaseRemove", func(t *testing.T) {
		tk := &recordingToolkit{kind: kind, has: true, removeErr: errors.New("boom")}
		failures := New(mustRegister(t, tk)).Remove(kind, name)
		if len(failures) != 1 {
			t.Fatalf("expected one failure, got %d", len(failures))
		}
		if failures[0].Phase != PhaseRemove {
			t.Errorf("phase = %v, want PhaseRemove", failures[0].Phase)
		}
	})
}

func TestReconciler_Upsert(t *testing.T) {
	const kind, name = "api", "c1"
	cfg := map[string]any{"base_url": "https://new"}

	t.Run("adds without a prior remove when the connection is absent", func(t *testing.T) {
		tk := &recordingToolkit{kind: kind, has: false}
		failures := New(mustRegister(t, tk)).Upsert(kind, name, cfg)
		if len(failures) != 0 {
			t.Fatalf("expected no failures, got %v", failures)
		}
		if got := tk.events; len(got) != 1 || got[0] != "add:c1" {
			t.Errorf("events = %v, want [add:c1]", got)
		}
		if len(tk.addConfigs) != 1 || tk.addConfigs[0]["base_url"] != "https://new" {
			t.Errorf("add config = %v, want base_url=https://new", tk.addConfigs)
		}
	})

	t.Run("removes then adds when the connection already exists", func(t *testing.T) {
		tk := &recordingToolkit{kind: kind, has: true}
		New(mustRegister(t, tk)).Upsert(kind, name, cfg)
		want := []string{"remove:c1", "add:c1"}
		if len(tk.events) != 2 || tk.events[0] != want[0] || tk.events[1] != want[1] {
			t.Errorf("events = %v, want %v", tk.events, want)
		}
	})

	t.Run("an updater holding the connection is handed the change, not a remove and an add", func(t *testing.T) {
		tk := &updatingToolkit{recordingToolkit: recordingToolkit{kind: kind, has: true}}
		failures := New(mustRegister(t, tk)).Upsert(kind, name, cfg)
		if len(failures) != 0 {
			t.Fatalf("expected no failures, got %v", failures)
		}
		if got := tk.events; len(got) != 1 || got[0] != "update:c1" {
			t.Errorf("events = %v, want [update:c1]", got)
		}
		if len(tk.addConfigs) != 1 || tk.addConfigs[0]["base_url"] != "https://new" {
			t.Errorf("update config = %v, want base_url=https://new", tk.addConfigs)
		}
	})

	t.Run("an updater not holding the connection is handed an add", func(t *testing.T) {
		tk := &updatingToolkit{recordingToolkit: recordingToolkit{kind: kind, has: false}}
		New(mustRegister(t, tk)).Upsert(kind, name, cfg)
		if got := tk.events; len(got) != 1 || got[0] != "add:c1" {
			t.Errorf("events = %v, want [add:c1]", got)
		}
	})

	t.Run("a failed update is reported as its own phase", func(t *testing.T) {
		tk := &updatingToolkit{recordingToolkit: recordingToolkit{kind: kind, has: true}, updateErr: errors.New("bad config")}
		failures := New(mustRegister(t, tk)).Upsert(kind, name, cfg)
		if len(failures) != 1 || failures[0].Phase != PhaseUpdate {
			t.Errorf("failures = %v, want one PhaseUpdate", failures)
		}
		if got := tk.events; len(got) != 1 || got[0] != "update:c1" {
			t.Errorf("events = %v; a failed update is not retried as a remove and an add", got)
		}
	})

	t.Run("a failed remove aborts the add for that toolkit", func(t *testing.T) {
		tk := &recordingToolkit{kind: kind, has: true, removeErr: errors.New("stuck")}
		failures := New(mustRegister(t, tk)).Upsert(kind, name, cfg)
		if got := tk.events; len(got) != 1 || got[0] != "remove:c1" {
			t.Errorf("events = %v, want [remove:c1] (add must be skipped)", got)
		}
		if len(failures) != 1 || failures[0].Phase != PhaseRemove {
			t.Errorf("failures = %v, want one PhaseRemove", failures)
		}
	})

	t.Run("a failed add is reported and does not stop other toolkits", func(t *testing.T) {
		failing := &recordingToolkit{kind: kind, name: "failing", has: false, addErr: errors.New("dial")}
		healthy := &recordingToolkit{kind: kind, name: "healthy", has: false}
		failures := New(mustRegister(t, failing, healthy)).Upsert(kind, name, cfg)

		if len(failures) != 1 || failures[0].Phase != PhaseAdd {
			t.Errorf("failures = %v, want one PhaseAdd", failures)
		}
		if got := healthy.events; len(got) != 1 || got[0] != "add:c1" {
			t.Errorf("healthy toolkit did not receive its add despite the other failing: %v", got)
		}
	})
}

func TestReconciler_Adopt(t *testing.T) {
	const kind, name = "graphql", "c1"
	cfg := map[string]any{"endpoint_url": "https://new"}

	t.Run("an adopter is handed the announcement whether or not it holds the connection", func(t *testing.T) {
		for _, has := range []bool{false, true} {
			tk := &adoptingToolkit{recordingToolkit: recordingToolkit{kind: kind, has: has}}
			if failures := New(mustRegister(t, tk)).Adopt(kind, name, cfg); len(failures) != 0 {
				t.Fatalf("has=%v: failures = %v", has, failures)
			}
			if got := tk.events; len(got) != 1 || got[0] != "adopt:c1" {
				t.Errorf("has=%v: events = %v, want [adopt:c1]", has, got)
			}
			if len(tk.addConfigs) != 1 || tk.addConfigs[0]["endpoint_url"] != "https://new" {
				t.Errorf("has=%v: adopt config = %v", has, tk.addConfigs)
			}
		}
	})

	t.Run("any other toolkit is reconciled as Upsert reconciles it", func(t *testing.T) {
		plain := &recordingToolkit{kind: kind, name: "plain", has: true}
		updater := &updatingToolkit{recordingToolkit: recordingToolkit{kind: kind, name: "updater", has: true}}
		New(mustRegister(t, plain, updater)).Adopt(kind, name, cfg)
		if got := plain.events; len(got) != 2 || got[0] != "remove:c1" || got[1] != "add:c1" {
			t.Errorf("plain events = %v, want [remove:c1 add:c1]", got)
		}
		if got := updater.events; len(got) != 1 || got[0] != "update:c1" {
			t.Errorf("updater events = %v, want [update:c1]", got)
		}
	})

	t.Run("a failed adoption is reported as its own phase and does not stop other toolkits", func(t *testing.T) {
		failing := &adoptingToolkit{recordingToolkit: recordingToolkit{kind: kind, name: "failing"}, adoptErr: errors.New("bad config")}
		healthy := &recordingToolkit{kind: kind, name: "healthy"}
		failures := New(mustRegister(t, failing, healthy)).Adopt(kind, name, cfg)
		if len(failures) != 1 || failures[0].Phase != PhaseAdopt {
			t.Errorf("failures = %v, want one PhaseAdopt", failures)
		}
		if got := healthy.events; len(got) != 1 || got[0] != "add:c1" {
			t.Errorf("healthy events = %v, want [add:c1]", got)
		}
		if f := New(mustRegister(t, &recordingToolkit{kind: kind, has: true, removeErr: errors.New("stuck")})).Adopt(kind, name, cfg); len(f) != 1 || f[0].Phase != PhaseRemove {
			t.Errorf("a non-adopter's failed remove = %v, want one PhaseRemove", f)
		}
	})

	t.Run("nil source is a no-op", func(t *testing.T) {
		if f := New(nil).Adopt(kind, name, cfg); f != nil {
			t.Errorf("Adopt on nil source = %v, want nil", f)
		}
	})
}

func TestReconciler_SkipsNonManagerAndNilSource(t *testing.T) {
	const kind, name = "api", "c1"

	t.Run("skips a matching toolkit that is not a ConnectionManager", func(t *testing.T) {
		plain := &plainToolkit{kind: kind, name: "plain"}
		manager := &recordingToolkit{kind: kind, name: "manager", has: false}
		// Registering a same-kind non-manager alongside a real manager proves
		// the reconciler routes only to the manager, never to the plain toolkit.
		if failures := New(mustRegister(t, plain, manager)).Upsert(kind, name, nil); failures != nil {
			t.Errorf("expected no failures, got %v", failures)
		}
		if got := manager.events; len(got) != 1 || got[0] != "add:c1" {
			t.Errorf("manager events = %v, want [add:c1]", got)
		}
	})

	t.Run("nil source is a no-op", func(t *testing.T) {
		if f := New(nil).Remove(kind, name); f != nil {
			t.Errorf("Remove on nil source = %v, want nil", f)
		}
		if f := New(nil).Upsert(kind, name, nil); f != nil {
			t.Errorf("Upsert on nil source = %v, want nil", f)
		}
	})
}

func TestPhaseStringNamesEveryPhase(t *testing.T) {
	if got := PhaseUpdate.String(); got != "update" {
		t.Errorf("PhaseUpdate.String() = %q", got)
	}
	if got := PhaseAdopt.String(); got != "adopt" {
		t.Errorf("PhaseAdopt.String() = %q", got)
	}
}

func TestPhaseString(t *testing.T) {
	if PhaseRemove.String() != "remove" {
		t.Errorf("PhaseRemove.String() = %q, want remove", PhaseRemove.String())
	}
	if PhaseAdd.String() != "add" {
		t.Errorf("PhaseAdd.String() = %q, want add", PhaseAdd.String())
	}
}

// validatingToolkit refuses every configuration with refuse.
type validatingToolkit struct {
	recordingToolkit
	refuse error
}

func (t *validatingToolkit) ValidateConnection(string, map[string]any) error { return t.refuse }

func TestReconciler_Validate(t *testing.T) {
	const kind, name = "trino", "c1"
	refusal := errors.New("a password is sent only over TLS")
	refusing := &validatingToolkit{recordingToolkit: recordingToolkit{kind: kind, name: "refusing"}, refuse: refusal}
	accepting := &validatingToolkit{recordingToolkit: recordingToolkit{kind: kind, name: "accepting"}}
	plain := &recordingToolkit{kind: kind, name: "plain"}

	err := New(mustRegister(t, accepting, plain, refusing)).Validate(kind, name, map[string]any{})
	if !errors.Is(err, refusal) {
		t.Fatalf("a toolkit's refusal must be returned, got %v", err)
	}
	if len(refusing.events)+len(accepting.events)+len(plain.events) != 0 {
		t.Errorf("validating must change nothing")
	}
	if err := New(mustRegister(t, accepting, plain)).Validate(kind, name, nil); err != nil {
		t.Errorf("no toolkit refuses it: %v", err)
	}
	if err := New(nil).Validate(kind, name, nil); err != nil {
		t.Errorf("no registry, no refusal: %v", err)
	}
}

// A deleted or saved connection's last call state is forgotten on the
// replica applying the change (Adopt, which a resync runs for every stored
// connection, leaves it; a peer's save forgets it in storeresync), so the connection next saved under its name
// does not read as the old one's state before any call used it (#2444).
func TestReconciler_ForgetsTheConnectionsState(t *testing.T) {
	const kind = "api"
	reg := mustRegister(t, &recordingToolkit{kind: kind, name: "match", has: true})
	for name, apply := range map[string]func(r *Reconciler, name string){
		"forget-on-remove": func(r *Reconciler, name string) { r.Remove(kind, name) },
		"forget-on-upsert": func(r *Reconciler, name string) { r.Upsert(kind, name, map[string]any{}) },
	} {
		connstate.Observe(kind, name, connstate.Unreachable)
		apply(New(reg), name)
		if s, seen := connstate.State(kind, name); seen {
			t.Errorf("%s: state %q survived", name, s)
		}
	}
}

func TestReconciler_AdoptKeepsTheConnectionsState(t *testing.T) {
	reg := mustRegister(t, &recordingToolkit{kind: "api", name: "match", has: true})
	connstate.Observe("api", "keep-on-adopt", connstate.AuthFailed)
	New(reg).Adopt("api", "keep-on-adopt", map[string]any{})
	if s, _ := connstate.State("api", "keep-on-adopt"); s != connstate.AuthFailed {
		t.Errorf("a resync's adopt changed the state to %q", s)
	}
}

type holdingToolkit struct {
	recordingToolkit
	holds map[string]any
}

func (t *holdingToolkit) HoldsConfig(_ string, config map[string]any) bool {
	return t.holds != nil && config["base_url"] == t.holds["base_url"]
}

// An announcement of the configuration a toolkit already serves changes
// nothing; a changed one replaces the connection as before (#2704).
func TestReconciler_IdenticalConfigurationIsLeftAlone(t *testing.T) {
	const kind, name = "trino", "c1"
	same := map[string]any{"base_url": "https://same"}
	for _, reconcile := range []func(*Reconciler, map[string]any) []Failure{
		func(r *Reconciler, cfg map[string]any) []Failure { return r.Upsert(kind, name, cfg) },
		func(r *Reconciler, cfg map[string]any) []Failure { return r.Adopt(kind, name, cfg) },
	} {
		tk := &holdingToolkit{holds: same}
		tk.kind, tk.has = kind, true
		if f := reconcile(New(mustRegister(t, tk)), same); len(f) != 0 || len(tk.events) != 0 {
			t.Errorf("identical configuration: failures %v, events %v; want neither", f, tk.events)
		}
		if f := reconcile(New(mustRegister(t, tk)), map[string]any{"base_url": "https://changed"}); len(f) != 0 ||
			len(tk.events) != 2 || tk.events[0] != "remove:c1" || tk.events[1] != "add:c1" {
			t.Errorf("changed configuration: failures %v, events %v; want remove then add", f, tk.events)
		}
	}
}

// waitingToolkit is a recordingToolkit that holds a connection it has no
// client for, because a secret it names has no value yet.
type waitingToolkit struct {
	recordingToolkit
	waits error
}

func (t *waitingToolkit) WaitingConnection(string) error { return t.waits }

// A connection that waits for a secret's value is deleted like one that is
// served, or its toolkit would go on refusing calls to it by the secret's
// name; putting it into service adds it (#3199).
func TestReconciler_AWaitingConnection(t *testing.T) {
	const kind, name = "trino", "warehouse"
	held := &waitingToolkit{kind: kind, name: "held", waits: errors.New("has no value yet")}
	other := &waitingToolkit{kind: kind, name: "other"}
	r := New(mustRegister(t, held, other))

	if failures := r.Remove(kind, name); len(failures) != 0 {
		t.Fatalf("Remove = %v", failures)
	}
	if got := held.events; len(got) != 1 || got[0] != "remove:warehouse" {
		t.Errorf("the toolkit it waits on saw %v, want [remove:warehouse]", got)
	}
	if len(other.events) != 0 {
		t.Errorf("a toolkit that never held it saw %v", other.events)
	}
	held.events = nil
	if failures := r.Upsert(kind, name, map[string]any{}); len(failures) != 0 {
		t.Fatalf("Upsert = %v", failures)
	}
	if got := held.events; len(got) != 1 || got[0] != "add:warehouse" {
		t.Errorf("the toolkit it waits on saw %v, want [add:warehouse]", got)
	}
}
