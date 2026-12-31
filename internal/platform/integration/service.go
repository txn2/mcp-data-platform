package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"time"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/script"
	pkgsession "github.com/txn2/mcp-data-platform/pkg/session"
)

// Errors a caller reads by identity.
var (
	// ErrUnknown is an operation the platform does not register.
	ErrUnknown = errors.New("unknown integration")
	// ErrNotAllowed is a caller who may not change an integration.
	ErrNotAllowed = errors.New("not allowed")
	// ErrInvalid is a request that cannot be carried out as it is.
	ErrInvalid = errors.New("invalid integration request")
	// ErrNothingFailed is a reader's retry when nothing they can see failed or
	// has waited too long.
	ErrNothingFailed = errors.New("nothing it shows failed")
	// ErrTooSoon is a reader's retry within RetryInterval of the last run.
	ErrTooSoon = errors.New("asked too soon")
)

// LockKey is the advisory lock one replica's pass holds.
const LockKey int64 = 4713210405

// The interval bounds an operation's timer may be set within, in seconds.
const (
	DefaultInterval = 15 * 60
	MinInterval     = 60
	MaxInterval     = 24 * 60 * 60
)

// Source computes an operation's items now.
type Source interface {
	Items(ctx context.Context) ([]Item, error)
}

// Scripts reads a bound script and its versions.
type Scripts interface {
	GetByID(ctx context.Context, id string) (*script.Script, error)
	GetVersion(ctx context.Context, scriptID string, version int) (*script.Version, error)
}

// Approvals is what a bound script's version is approved and run through
// (approval.Service): the same approval every handler kind runs on.
type Approvals interface {
	HandlerRunAs(ctx context.Context, scriptID string) (approval.RunAs, bool)
	ApproveForHandlers(ctx context.Context, actor approval.Actor, sc *script.Script, version int) error
}

// Bindings is where bindings, items and an operation's runs are kept
// (*Store).
type Bindings interface {
	Binding(ctx context.Context, op string) (*Binding, error)
	Bind(ctx context.Context, op, scriptID string, intervalSeconds int, by string) (*Binding, error)
	Clear(ctx context.Context, op string) (bool, error)
	RequestRetry(ctx context.Context, op string) error
	Items(ctx context.Context, op string) ([]StoredItem, error)
	ItemsByKey(ctx context.Context, op string, keys []string) (map[string]StoredItem, error)
	StartRun(ctx context.Context, op string, r NewRun) error
	RecordRefusal(ctx context.Context, op, reason string) error
	RunOutcome(ctx context.Context, runID string) (RunOutcome, error)
	// Apply records a finished run; ready is the items that are ready now and
	// were not before.
	Apply(ctx context.Context, op string, a Applied) (ready []string, err error)
	// Lock takes the lock one replica's pass holds; ok is false when another
	// replica holds it.
	Lock(ctx context.Context) (release func(), ok bool, err error)
}

// Service binds operations to scripts and runs them.
type Service struct {
	Store     Bindings
	Scripts   Scripts
	Approvals Approvals
	// Sources computes each operation's items; an operation with none is
	// never run.
	Sources map[string]Source
	// Ready is told of an item the script answered ready for that was not ready
	// before; nil tells no one.
	Ready func(op, key string)
	now   func() time.Time
}

func (s *Service) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// Bind chooses the script an operation calls. Only an administrator binds,
// and only a script whose version that will run defines the operation's
// function.
func (s *Service) Bind(ctx context.Context, a Actor, req BindRequest) (*Binding, error) {
	spec, err := adminSpec(a, req.Operation)
	if err != nil {
		return nil, err
	}
	sc, err := s.chosen(ctx, spec, req)
	if err != nil {
		return nil, err
	}
	interval, err := s.interval(ctx, spec.Name, req.IntervalSeconds)
	if err != nil {
		return nil, err
	}
	if req.Approve {
		if err := s.Approvals.ApproveForHandlers(ctx, approval.Actor{Email: a.Email, Roles: a.Roles, Admin: a.Admin}, sc, req.Version); err != nil {
			return nil, fmt.Errorf("approving version %d of %s: %w", req.Version, sc.Name, err)
		}
	}
	return s.Store.Bind(ctx, spec.Name, sc.ID, interval, a.Email)
}

// chosen is the script a request names, refused when the version of it that
// would run cannot serve the operation.
func (s *Service) chosen(ctx context.Context, spec Spec, req BindRequest) (*script.Script, error) {
	sc, err := s.Scripts.GetByID(ctx, req.ScriptID)
	if sc == nil && (err == nil || errors.Is(err, script.ErrNotFound)) {
		return nil, fmt.Errorf("no script %q: %w", req.ScriptID, ErrInvalid)
	}
	if err != nil {
		return nil, fmt.Errorf("reading the chosen script: %w", err)
	}
	if sc.Library {
		return nil, fmt.Errorf("script %s is a library, which never runs: %w", sc.Name, ErrInvalid)
	}
	if req.Approve {
		if err := s.asRead(ctx, sc, req.Version); err != nil {
			return nil, err
		}
	}
	version, source := s.runSource(ctx, sc, req.Approve)
	if version == 0 {
		return nil, fmt.Errorf("no version of script %s is approved for handlers: approve its version as you choose it: %w", sc.Name, ErrInvalid)
	}
	if err := spec.CheckFor(source); err != nil {
		return nil, fmt.Errorf("version %d of script %s cannot serve %s: %w: %w", version, sc.Name, spec.Label, err, ErrInvalid)
	}
	return sc, nil
}

// asRead refuses an approval that does not name the latest version (#3522):
// one saved since the administrator read the code has not been read. A version
// saved after this is not approved either, as the approval is of the number.
func (s *Service) asRead(ctx context.Context, sc *script.Script, version int) error {
	switch {
	case version <= 0:
		return &refusedError{"An approval needs the version whose code was read, in version. Nothing was approved or changed."}
	case version > sc.Version:
		return &refusedError{fmt.Sprintf("%s has no version %d. Nothing was approved or changed.", sc.Name, version)}
	case version == sc.Version:
		return nil
	}
	return approval.Looked(ctx, s.Scripts, sc, version)
}

// runSource is the version an operation's runs of sc execute and its source:
// the latest when it is approved now, else the one approved for handlers, 0
// for none.
func (s *Service) runSource(ctx context.Context, sc *script.Script, approve bool) (version int, source string) {
	if approve {
		return sc.Version, sc.Source
	}
	runAs, ok := s.Approvals.HandlerRunAs(ctx, sc.ID)
	if !ok {
		return 0, ""
	}
	if runAs.Version == sc.Version {
		return sc.Version, sc.Source
	}
	v, err := s.Scripts.GetVersion(ctx, sc.ID, runAs.Version)
	if err != nil || v == nil {
		return 0, ""
	}
	return v.Version, v.Source
}

// interval is the timer a bind sets: the one asked for, else the current
// one, else the default.
func (s *Service) interval(ctx context.Context, op string, asked int) (int, error) {
	if asked != 0 {
		if asked < MinInterval || asked > MaxInterval {
			return 0, fmt.Errorf("interval_seconds %d: between %d and %d: %w", asked, MinInterval, MaxInterval, ErrInvalid)
		}
		return asked, nil
	}
	b, err := s.Store.Binding(ctx, op)
	if err != nil {
		return 0, err
	}
	if b != nil {
		return b.IntervalSeconds, nil
	}
	return DefaultInterval, nil
}

// Clear stops an operation's calls and drops every status it kept: the
// deployment is back to behaving as it did with no script.
func (s *Service) Clear(ctx context.Context, a Actor, op string) error {
	spec, err := adminSpec(a, op)
	if err != nil {
		return err
	}
	cleared, err := s.Store.Clear(configlog.WithAuthor(ctx, a.Email), spec.Name)
	if err != nil {
		return err
	}
	if !cleared {
		return ErrNotBound
	}
	return nil
}

// Retry asks for a run with every item at once. The caller has been allowed
// it by its surface: an administrator, or someone who can see a failed item.
func (s *Service) Retry(ctx context.Context, op string) error {
	if _, ok := SpecOf(op); !ok {
		return fmt.Errorf("operation %q: %w", op, ErrUnknown)
	}
	return s.Store.RequestRetry(ctx, op)
}

// RetryInterval is how long after a run starts a reader's retry is refused.
const RetryInterval = 15 * time.Second

// RetryFailed is a retry asked for by someone who is not an administrator
// and can see keys (#2659): honored only when one of keys failed or has waited
// longer than WaitingLimit, and not within RetryInterval of the last run's
// start, so a reader can ask again for what is shown as a problem but cannot
// keep the script running.
func (s *Service) RetryFailed(ctx context.Context, op string, keys []string) error {
	if _, ok := SpecOf(op); !ok {
		return fmt.Errorf("operation %q: %w", op, ErrUnknown)
	}
	b, err := s.Store.Binding(ctx, op)
	if err != nil {
		return err
	}
	if b == nil {
		return ErrNotBound
	}
	stored, err := s.Store.ItemsByKey(ctx, op, keys)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(keys, func(k string) bool {
		it := stored[k]
		_, overdue := it.since(s.clock())
		return it.Status == StatusFailed || overdue
	}) {
		return fmt.Errorf("retrying: %w", ErrNothingFailed)
	}
	if b.LastStartedAt != nil {
		if wait := b.LastStartedAt.Add(RetryInterval).Sub(s.clock()); wait > 0 {
			return fmt.Errorf("the script last started under %s ago; ask again in %s: %w",
				RetryInterval, wait.Round(time.Second), ErrTooSoon)
		}
	}
	return s.Store.RequestRetry(ctx, op)
}

// adminSpec is the operation once the actor may change it.
func adminSpec(a Actor, op string) (Spec, error) {
	spec, ok := SpecOf(op)
	if !ok {
		return Spec{}, fmt.Errorf("operation %q: %w", op, ErrUnknown)
	}
	if !a.Admin {
		return Spec{}, fmt.Errorf("an administrator chooses an integration's script: %w", ErrNotAllowed)
	}
	return spec, nil
}

// Overview is every operation with its binding and items. Only an
// administrator reads it: it carries the run error.
func (s *Service) Overview(ctx context.Context) ([]Overview, error) {
	out := make([]Overview, 0, len(specs))
	for _, spec := range specs {
		o, err := s.overviewOf(ctx, spec)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, nil
}

// overviewOf is one operation as the settings page shows it.
func (s *Service) overviewOf(ctx context.Context, spec Spec) (Overview, error) {
	o := Overview{Spec: spec, Counts: map[string]int{}, Items: []StoredItem{}}
	var now []Item
	if src := s.Sources[spec.Name]; src != nil {
		if items, err := src.Items(ctx); err == nil {
			now, o.Total = items, len(items)
		}
	}
	b, err := s.Store.Binding(ctx, spec.Name)
	if err != nil || b == nil {
		return o, err
	}
	o.Binding = b
	s.describeScript(ctx, &o)
	items, err := s.Store.Items(ctx, spec.Name)
	if err != nil {
		return o, err
	}
	handed := map[string]bool{}
	for _, it := range items {
		if !it.Removing {
			handed[it.Key] = true
			it.PendingSince, it.Overdue = it.since(s.clock())
			o.Counts[it.Status]++
			o.Items = append(o.Items, it)
		}
	}
	for _, it := range now {
		if !handed[it.Key] {
			o.Counts[StatusPending]++
			o.Items = append(o.Items, StoredItem{Key: it.Key, Entry: it.Entry, Status: StatusPending})
		}
	}
	return o, nil
}

// describeScript names the bound script and the version approved for
// handlers, and who approved it.
func (s *Service) describeScript(ctx context.Context, o *Overview) {
	if sc, err := s.Scripts.GetByID(ctx, o.Binding.ScriptID); err == nil && sc != nil {
		o.ScriptName = sc.Name
	}
	if runAs, ok := s.Approvals.HandlerRunAs(ctx, o.Binding.ScriptID); ok {
		o.Running, o.ApprovedBy = runAs.Version, runAs.Approver
	}
}

// Statuses is each key's status for an operation, nil when no script is
// chosen (the field is then omitted everywhere). A key the script has not
// answered for yet is pending. admin adds the run error to an item the script
// itself failed.
func (s *Service) Statuses(ctx context.Context, op string, keys []string, admin bool) (map[string]ItemStatus, error) {
	if s == nil || s.Store == nil {
		return nil, nil //nolint:nilnil // no integrations: no statuses, the field omitted
	}
	b, err := s.Store.Binding(ctx, op)
	if err != nil || b == nil {
		return nil, err
	}
	stored, err := s.Store.ItemsByKey(ctx, op, keys)
	if err != nil {
		return nil, err
	}
	out := make(map[string]ItemStatus, len(keys))
	for _, k := range keys {
		it, ok := stored[k]
		if !ok {
			out[k] = ItemStatus{Status: StatusPending, Message: ""}
			continue
		}
		out[k] = statusOf(&it, b, admin, s.clock())
	}
	return out, nil
}

// statusOf is one stored item's status; an administrator also reads the
// failing run's error when the script itself failed.
func statusOf(it *StoredItem, b *Binding, admin bool, now time.Time) ItemStatus {
	st := ItemStatus{Status: it.Status, Message: it.Message, CheckedAt: it.CheckedAt, ScriptFailed: it.FailedRun != ""}
	st.PendingSince, st.Overdue = it.since(now)
	if !admin || it.FailedRun == "" {
		return st
	}
	st.RunID, st.RunScriptID = it.FailedRun, b.ScriptID
	if b.LastRunID == it.FailedRun {
		st.RunError = b.LastError
	}
	return st
}

// Pass runs every bound operation once, on one replica at a time: it applies
// a finished run, then starts the next when the items changed, a retry was
// asked for, an item waits and is due to be asked about again, or the timer is
// due.
func (s *Service) Pass(ctx context.Context) error {
	release, ok, err := s.Store.Lock(ctx)
	if err != nil {
		return fmt.Errorf("taking the integration lock: %w", err)
	}
	if !ok {
		return nil
	}
	defer release()
	var errs []error
	for _, spec := range specs {
		if err := s.passOne(ctx, spec); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...) //nolint:wrapcheck // each operation's error names it
}

// passOne is one operation's pass.
func (s *Service) passOne(ctx context.Context, spec Spec) error {
	src := s.Sources[spec.Name]
	if src == nil {
		return nil
	}
	b, err := s.Store.Binding(ctx, spec.Name)
	if err != nil || b == nil {
		return err
	}
	if b.CurrentRunID != "" {
		done, err := s.finish(ctx, spec, b.CurrentRunID)
		if err != nil || !done {
			return err
		}
		if b, err = s.Store.Binding(ctx, spec.Name); err != nil || b == nil {
			return err
		}
	}
	return s.maybeStart(ctx, spec, src, b)
}

// finish applies a run that ended, reporting whether it had.
func (s *Service) finish(ctx context.Context, spec Spec, runID string) (bool, error) {
	out, err := s.Store.RunOutcome(ctx, runID)
	if err != nil || !out.Finished {
		return false, err
	}
	var items, removed []string
	if _, req, err := FromRunCall(out.Call); err == nil {
		items, removed = RequestKeys(spec, req)
	}
	a := Applied{RunID: runID, Removed: removed, Status: out.Status}
	if out.Status == script.RunStatusSucceeded {
		results, readErr := readStored(out.Result, items)
		if readErr == nil {
			a.Results = results
		} else {
			a.Status, a.Error = script.RunStatusFailed, "the run's result could not be read: "+readErr.Error()
			a.Failed, a.FailWith = items, spec.FailedMessage
		}
	} else {
		a.Error = out.Error
		if a.Error == "" {
			a.Error = "the run ended " + out.Status
		}
		a.Failed, a.FailWith = items, spec.FailedMessage
	}
	ready, err := s.Store.Apply(ctx, spec.Name, a)
	if err != nil {
		return true, err
	}
	for _, key := range ready {
		if s.Ready != nil {
			s.Ready(spec.Name, key)
		}
	}
	return true, nil
}

// maybeStart starts the operation's next run when it is owed one.
func (s *Service) maybeStart(ctx context.Context, spec Spec, src Source, b *Binding) error {
	now, err := src.Items(ctx)
	if err != nil {
		return fmt.Errorf("computing the %s items: %w", spec.Name, err)
	}
	stored, err := s.Store.Items(ctx, spec.Name)
	if err != nil {
		return err
	}
	c := diff(now, stored)
	if c.reason != ReasonChange && !s.due(b, stored) {
		return nil
	}
	return s.start(ctx, spec, b, c)
}

// due reports whether the script is called with nothing changed: a retry was
// asked for, the timer's interval passed, or an item waits and is due to be
// asked about again.
func (s *Service) due(b *Binding, stored []StoredItem) bool {
	now := s.clock()
	if b.RetryRequested || b.LastStartedAt == nil || !now.Before(b.LastStartedAt.Add(time.Duration(b.IntervalSeconds)*time.Second)) {
		return true
	}
	at, waiting := askAgainAt(stored, b)
	return waiting && !now.Before(at)
}

// change is what a run is made for: the items now, the ones added, changed
// and removed since the last run, and why.
type change struct {
	now     []Item
	added   []Item
	changed []Item
	removed []StoredItem
	reason  string
}

// start queues one run of the bound script's approved version.
func (s *Service) start(ctx context.Context, spec Spec, b *Binding, c change) error {
	now, added, removed, reason := c.now, c.added, c.removed, c.reason
	runAs, ok := s.Approvals.HandlerRunAs(ctx, b.ScriptID)
	if !ok {
		return s.Store.RecordRefusal(ctx, spec.Name, "no version of the chosen script is approved for handlers")
	}
	v, err := s.Scripts.GetVersion(ctx, b.ScriptID, runAs.Version)
	if err != nil || v == nil {
		return s.Store.RecordRefusal(ctx, spec.Name, fmt.Sprintf("the approved version %d of the chosen script could not be read", runAs.Version))
	}
	if !spec.Serves(v.Source) {
		return s.Store.RecordRefusal(ctx, spec.Name, fmt.Sprintf("version %d defines no top-level %s", v.Version, spec.Contract()))
	}
	req := Request{Reason: reason, Added: entries(added), Items: entries(now), Removed: make([]map[string]any, 0, len(removed))}
	removedKeys := make([]string, 0, len(removed))
	for _, it := range removed {
		req.Removed = append(req.Removed, it.Entry)
		removedKeys = append(removedKeys, it.Key)
	}
	id, err := pkgsession.GenerateScriptSessionID()
	if err != nil {
		return fmt.Errorf("naming the %s run: %w", spec.Name, err)
	}
	slog.InfoContext(ctx, "integrations: calling the script", "operation", spec.Name, "reason", reason,
		"added", len(added), "changed", len(c.changed), "removed", len(removed), "items", len(now), "run_id", id)
	return s.Store.StartRun(ctx, spec.Name, NewRun{
		ID: id, ScriptID: b.ScriptID, VersionID: v.ID, Version: v.Version, Approver: runAs.Approver, Roles: runAs.Roles,
		Call: RunCall(spec, req), Reason: reason, Added: added, Changed: c.changed, Removed: removedKeys,
	})
}

// diff is what now holds that the script was not handed: the items it was
// never handed, the ones whose entry differs from the one it was handed, and
// the ones it was handed that are gone. An item whose removal is in flight
// counts as gone, so one that comes back is added again.
func diff(now []Item, stored []StoredItem) change {
	c := change{now: now, reason: ReasonTimer}
	had := make(map[string]map[string]any, len(stored))
	for _, it := range stored {
		if !it.Removing {
			had[it.Key] = it.Entry
		}
	}
	has := make(map[string]bool, len(now))
	for _, it := range now {
		has[it.Key] = true
		entry, ok := had[it.Key]
		switch {
		case !ok:
			c.added = append(c.added, it)
		case !sameEntry(it.Entry, entry):
			c.changed = append(c.changed, it)
		}
	}
	for _, it := range stored {
		if !it.Removing && !has[it.Key] {
			c.removed = append(c.removed, it)
		}
	}
	if len(c.added)+len(c.changed)+len(c.removed) > 0 {
		c.reason = ReasonChange
	}
	sort.Slice(c.added, func(i, j int) bool { return c.added[i].Key < c.added[j].Key })
	return c
}

// sameEntry reports whether two entries hold the same values (#3178). Both
// are read as the JSON they are stored as, so neither the order of the keys
// nor the Go type a value was built with is a difference.
func sameEntry(a, b map[string]any) bool {
	left, errA := json.Marshal(a)
	right, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(left, right)
}

// entries is items as the request lists them.
func entries(items []Item) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, it.Entry)
	}
	return out
}

// logFailure reports a pass that failed, which the next pass retries.
func logFailure(ctx context.Context, err error) {
	if err != nil {
		slog.WarnContext(ctx, "integrations: a pass failed; the next one tries again", "error", logsan.SanitizeForLog(err.Error()))
	}
}
