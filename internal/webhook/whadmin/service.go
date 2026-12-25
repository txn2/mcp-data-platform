// Package whadmin is what an administrator does to a webhook source (#1870):
// create one, change it, rotate its secret, read its status, and delete it.
//
// Creating a source is more than writing its record. Its tables and view are
// created on the connection it names, and the connection is proved able to
// hold them -- its catalog reads the managed-resources bucket and allows
// register_partition -- before the source is stored, so a source the platform
// accepts is one whose events can be queried. The table is recorded as a
// registration, which is how the table listing and every surface reading
// registrations sees it.
package whadmin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
	"github.com/txn2/mcp-data-platform/internal/webhook/whevent"
	"github.com/txn2/mcp-data-platform/internal/webhook/whimap"
	"github.com/txn2/mcp-data-platform/internal/webhook/whlayout"
	"github.com/txn2/mcp-data-platform/internal/webhook/whpgstate"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whstore"
	"github.com/txn2/mcp-data-platform/internal/webhook/whtable"
)

// Refusals a request can meet, beyond whsource.ErrInvalid and the table
// package's connection refusals.
var (
	ErrNotFound  = whsource.ErrNotFound
	ErrExists    = whsource.ErrExists
	ErrNameTaken = errors.New("a table with this source's name is already registered on that connection")
	// ErrUnusable wraps the reason a connection could not hold the source's
	// tables, as the query engine gave it.
	ErrUnusable = errors.New("the connection cannot hold this source's table")
)

// Deps are what the service acts through.
type Deps struct {
	Sources       Sources
	Tables        Tables
	Registrations Registrations
	Windows       Windows
	Objects       Objects
	Resources     Resources
	Bucket        string
	// Changed is called after every write, so this replica's receiver
	// serves the change at once rather than at its next refresh.
	Changed func()
	// PersonaExists reports whether a persona is defined, so a source cannot
	// name one nobody belongs to. Nil accepts any name.
	PersonaExists func(name string) bool
	NewID         func() (string, error)
	Logger        *slog.Logger
	Now           func() time.Time
	// MemoryLimit is the memory this replica may use, which the webhooks
	// page sets the largest window against (#2150). Nil reports none.
	MemoryLimit func() int64
	// Mailbox checks an imap source's mailbox when it is saved and reports
	// its folders' polls (#2247); nil leaves both out.
	Mailbox Mailbox
	// Database checks a postgres source's database when it is saved and
	// reports its listener (#2408); nil leaves both out.
	Database Database
	// NoEncryption is set when the deployment has no ENCRYPTION_KEY, so a
	// secret would be stored as written. A save that writes a secret is then
	// refused, as a form's sensitive fields are (#2362).
	NoEncryption bool
	// Remind writes to the person who has a mailbox's password (#3495); nil
	// where the platform sends no messages.
	Remind func(ctx context.Context, r Reminder) error
}

// ErrCannotEncrypt refuses a save that would store a source's secret as
// written, on a deployment with no ENCRYPTION_KEY (#2362).
var ErrCannotEncrypt = whsource.Refusal("the source's secret is encrypted when stored, and this deployment has no ENCRYPTION_KEY")

// checkEncryption refuses writing secret when it would be stored in clear. An
// ed25519 source's secret is the sender's public key, which is no secret.
func (s *Service) checkEncryption(mode, secret string) error {
	if !s.deps.NoEncryption || secret == "" || mode == whsource.AuthEd25519 {
		return nil
	}
	return ErrCannotEncrypt
}

// Service manages sources.
type Service struct {
	deps Deps
}

// New builds the service.
func New(d Deps) *Service {
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Changed == nil {
		d.Changed = func() {}
	}
	return &Service{deps: d}
}

// List returns every source.
func (s *Service) List(ctx context.Context) ([]whsource.Source, error) {
	list, err := s.deps.Sources.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing webhook sources: %w", err)
	}
	for i := range list {
		list[i] = list[i].WithDefaults()
	}
	return list, nil
}

// Get returns one source with its status.
func (s *Service) Get(ctx context.Context, name string) (whsource.Source, whstore.Status, error) {
	src, err := s.deps.Sources.Get(ctx, name)
	if err != nil {
		return whsource.Source{}, whstore.Status{}, err
	}
	st, err := s.deps.Windows.Status(ctx, name, s.deps.Now())
	if err != nil {
		return whsource.Source{}, whstore.Status{}, fmt.Errorf("reading webhook source status: %w", err)
	}
	return src.WithDefaults(), st, nil
}

// Marks reports how each folder of an imap source's polls are going; an HTTP
// source has none.
func (s *Service) Marks(ctx context.Context, name string) ([]whimap.Mark, error) {
	if s.deps.Mailbox == nil {
		return []whimap.Mark{}, nil
	}
	return s.deps.Mailbox.Marks(ctx, name)
}

// AttachmentRepair is what the one-time repair of an imap source's
// attachments did (#2836), nil until it has run.
func (s *Service) AttachmentRepair(ctx context.Context, name string) (*whimap.RepairRecord, error) {
	if s.deps.Mailbox == nil {
		return nil, nil //nolint:nilnil // no mailbox input, no repair
	}
	return s.deps.Mailbox.Repair(ctx, name)
}

// Listener reports how a postgres source's listener stands; another source
// has none.
func (s *Service) Listener(ctx context.Context, name string) (whpgstate.State, error) {
	if s.deps.Database == nil {
		return whpgstate.State{}, nil
	}
	return s.deps.Database.Listener(ctx, name)
}

// checkDatabase listens on a postgres source's channels and reads its outbox,
// so a source the listener could never read is refused when it is saved
// rather than failing on every pass.
func (s *Service) checkDatabase(ctx context.Context, src whsource.Source) error {
	// A source saved disabled is not checked until it is enabled (#3152):
	// an application environment's outbox appears with its first release.
	if !src.IsPostgres() || !src.Enabled || s.deps.Database == nil {
		return nil
	}
	if err := s.deps.Database.Check(ctx, src); err != nil {
		return whsource.Refusal("the source's database could not be read (%s): %v", readWhat(src.Config.Postgres), err)
	}
	return nil
}

// checkMailbox signs in to an imap source's mailbox and opens each of its
// folders, so a source the poller could never read is refused when it is
// saved rather than failing every poll.
func (s *Service) checkMailbox(ctx context.Context, src whsource.Source) error {
	// A source waiting for its password opens no connection (#3129).
	if !src.IsIMAP() || src.WaitsForPassword() || s.deps.Mailbox == nil {
		return nil
	}
	if err := s.deps.Mailbox.Check(ctx, src); err != nil {
		return whsource.Refusal("%s", err.Error())
	}
	return nil
}

// ErrFormSource refuses an administrator's create of a form's source, which
// the platform makes when the form is bound (CreateForm).
var ErrFormSource = whsource.Refusal("a form's source is made by the platform when a form script is given an endpoint handler (manage_script handler_set kind=endpoint)")

// Create makes a source: its tables, the proof its connection can hold them,
// its record and its registration. A failure part-way removes what was made.
// A form's source is refused: CreateForm makes it.
func (s *Service) Create(ctx context.Context, src whsource.Source) (whsource.Source, error) {
	if src.WithDefaults().IsForm() {
		return whsource.Source{}, ErrFormSource
	}
	return s.createSource(ctx, src)
}

// CreateForm makes a form's source (#2178), as Create makes any other.
func (s *Service) CreateForm(ctx context.Context, src whsource.Source) (whsource.Source, error) {
	if !src.WithDefaults().IsForm() {
		return whsource.Source{}, whsource.Refusal("CreateForm makes a form's source; this source's input is %s", src.WithDefaults().Config.Input)
	}
	return s.createSource(ctx, src)
}

// SetDecryptPersonas replaces the personas a form source's sensitive fields
// may be decrypted as.
func (s *Service) SetDecryptPersonas(ctx context.Context, name string, personas []string) (whsource.Source, error) {
	return s.change(ctx, name, func(cur whsource.Source) (whsource.Source, error) {
		return s.withDecryptPersonas(cur, personas)
	})
}

// changeTries is how often a change is made on a source that others keep
// saving at the same moment.
const changeTries = 3

// change reads a source, has edit say what it becomes, and saves that. The
// whole record is written, so when somebody else saved the source in between,
// edit is asked again with what they saved: a change is made on what is there,
// and never puts back what somebody just replaced.
func (s *Service) change(ctx context.Context, name string, edit func(cur whsource.Source) (whsource.Source, error)) (whsource.Source, error) {
	for range changeTries {
		cur, err := s.deps.Sources.Get(ctx, name)
		if err != nil {
			return whsource.Source{}, err
		}
		next, err := edit(cur)
		if err != nil {
			return whsource.Source{}, err
		}
		next.UpdatedAt, err = s.deps.Sources.Update(ctx, next)
		if errors.Is(err, whsource.ErrChanged) {
			continue
		}
		if err != nil {
			return whsource.Source{}, err
		}
		s.deps.Changed()
		return next, nil
	}
	return whsource.Source{}, &basedon.StaleError{}
}

// withDecryptPersonas is a form's source with other decrypt personas.
func (s *Service) withDecryptPersonas(cur whsource.Source, personas []string) (whsource.Source, error) {
	name := cur.Name
	if !cur.IsForm() || cur.Config.Form == nil {
		return whsource.Source{}, whsource.Refusal("source %s is not a form's", name)
	}
	if err := s.checkPersonas(personas); err != nil {
		return whsource.Source{}, err
	}
	next := cur
	form := *cur.Config.Form
	form.DecryptPersonas = personas
	next.Config.Form = &form
	next = next.WithDefaults()
	if err := whsource.Validate(next); err != nil {
		return whsource.Source{}, err
	}
	return next, nil
}

// checkPersonas refuses a decrypt persona the platform does not define.
func (s *Service) checkPersonas(personas []string) error {
	for _, p := range personas {
		if s.deps.PersonaExists != nil && !s.deps.PersonaExists(p) {
			return whsource.Refusal("decrypt_personas names no persona: %s", p)
		}
	}
	return nil
}

func (s *Service) createSource(ctx context.Context, src whsource.Source) (whsource.Source, error) {
	src = src.WithDefaults()
	if err := s.checkEncryption(src.Auth.Mode, src.Auth.Secret); err != nil {
		return whsource.Source{}, err
	}
	if src.IsForm() && src.Config.Form != nil {
		if err := s.checkPersonas(src.Config.Form.DecryptPersonas); err != nil {
			return whsource.Source{}, err
		}
	}
	tg, err := s.admit(ctx, src)
	if err != nil {
		return whsource.Source{}, err
	}
	if err := s.build(ctx, tg, src); err != nil {
		return whsource.Source{}, err
	}
	s.deps.Changed()
	stored, err := s.deps.Sources.Get(ctx, src.Name)
	if err != nil {
		return src, nil //nolint:nilerr // the source exists; only the re-read for its timestamps failed
	}
	return stored.WithDefaults(), nil
}

// admit refuses a source before anything is made for it: settings that do
// not validate, a name taken by a source or by a table, a persona nobody
// belongs to, a connection that cannot hold a table.
func (s *Service) admit(ctx context.Context, src whsource.Source) (whtable.Target, error) {
	if err := valid(whsource.Config{}, src); err != nil {
		return whtable.Target{}, err
	}
	if _, err := s.deps.Sources.Get(ctx, src.Name); err == nil {
		return whtable.Target{}, ErrExists
	} else if !errors.Is(err, whsource.ErrNotFound) {
		return whtable.Target{}, fmt.Errorf("reading webhook source: %w", err)
	}
	if p := src.Config.Persona; p != "" && s.deps.PersonaExists != nil && !s.deps.PersonaExists(p) {
		return whtable.Target{}, whsource.Refusal("config.persona names no persona: %s", p)
	}
	if err := s.checkInput(ctx, src); err != nil {
		return whtable.Target{}, err
	}
	tg, err := s.deps.Tables.TargetFor(src.Connection)
	if err != nil {
		return whtable.Target{}, err
	}
	holder, err := s.deps.Registrations.ByName(ctx, tg.Connection, tg.Catalog, tg.Schema, src.TableName())
	if err != nil {
		return whtable.Target{}, fmt.Errorf("checking the table name: %w", err)
	}
	if holder != nil {
		return whtable.Target{}, fmt.Errorf("table %s is registered by %s: %w", holder.QualifiedName(), holder.RegisteredBy, ErrNameTaken)
	}
	return tg, nil
}

// build makes the source's tables, proves the connection can hold them, and
// stores the source and its registration, removing what it made when a step
// fails.
func (s *Service) build(ctx context.Context, tg whtable.Target, src whsource.Source) error {
	if err := s.deps.Tables.Create(ctx, tg, src); err != nil {
		return unusable{err}
	}
	if err := s.deps.Tables.Probe(ctx, tg, src); err != nil {
		s.dropTables(ctx, tg, src)
		return unusable{err}
	}
	if err := s.deps.Sources.Create(ctx, src); err != nil {
		s.dropTables(ctx, tg, src)
		return err
	}
	if err := s.register(ctx, tg, src); err != nil {
		s.dropTables(ctx, tg, src)
		_ = s.deps.Sources.Delete(ctx, src.Name)
		return err
	}
	return nil
}

// unusable is the query engine's reason a connection cannot hold a source's
// table. It is ErrUnusable to errors.Is, and carries the engine's words.
type unusable struct{ err error }

func (u unusable) Error() string {
	return "the connection cannot hold this source's table: " + u.err.Error()
}

func (u unusable) Unwrap() []error { return []error{ErrUnusable, u.err} }

// register records the source's view as a registration.
func (s *Service) register(ctx context.Context, tg whtable.Target, src whsource.Source) error {
	id, err := s.deps.NewID()
	if err != nil {
		return fmt.Errorf("generating the registration id: %w", err)
	}
	cols := make([]tableregister.Column, 0, len(whevent.Columns))
	for _, c := range append(append([]string{}, whevent.Columns...), whtable.PartitionColumns...) {
		typ := "varchar"
		if c == "received_at" || c == "landed_at" {
			typ = "timestamp(6)"
		}
		cols = append(cols, tableregister.Column{Name: c, Type: typ})
	}
	if err := s.deps.Registrations.Insert(ctx, tableregister.Registration{
		ID: id, SourceKind: tableregister.KindWebhook, SourceID: src.Name,
		Connection: tg.Connection, Catalog: tg.Catalog, Schema: tg.Schema, Table: src.TableName(),
		Location: s.deps.Tables.S3Location(whlayout.SourcePrefix(src.Name)), Columns: cols,
		RegisteredBy: src.CreatedBy, Format: tableregister.FormatParquet,
	}); err != nil {
		return fmt.Errorf("recording the source's table: %w", err)
	}
	return nil
}

// Update is what an administrator can change on a source.
type Update struct {
	Enabled *bool
	Auth    whsource.Auth
	Config  whsource.Config
	// RotationOverlap keeps the previous secret valid this long when Auth
	// carries a new one. Zero ends it at once.
	RotationOverlap time.Duration
}

// valid refuses settings that contradict themselves, and a limit above the
// usual one unless the source has it already.
func valid(was whsource.Config, src whsource.Source) error {
	if err := whsource.Validate(src); err != nil {
		return err
	}
	return whsource.WithinLimits(was, src.Config)
}

// staysNoForm refuses to make a form's source of another one. Silently keeping
// the input would answer the request as if it had been carried out (#2178).
func staysNoForm(cur whsource.Source, u Update) error {
	if cur.IsForm() || (u.Config.Input != whsource.InputForm && u.Config.Form == nil) {
		return nil
	}
	return whsource.Refusal("config.form is only for a form's source, which the platform makes when a form is bound; source %s's input is %s",
		cur.Name, cur.WithDefaults().Config.Input)
}

// checkInput asks the mailbox or the database a source reads.
func (s *Service) checkInput(ctx context.Context, src whsource.Source) error {
	if err := s.checkMailbox(ctx, src); err != nil {
		return err
	}
	return s.checkDatabase(ctx, src)
}

// Version names a source's settings as they are now: a save made from an older
// one is refused (internal/basedon).
func Version(src whsource.Source) string { return src.UpdatedAt.UTC().Format(time.RFC3339Nano) }

// Update changes a source's settings. The name, the connection and the persona
// stay: the table was created on that connection under a name derived from the
// source's, and the windows already written are in that persona's library.
// An empty secret keeps the stored one, so a form never has to carry it.
func (s *Service) Update(ctx context.Context, name string, u Update) (whsource.Source, error) {
	return s.change(ctx, name, func(cur whsource.Source) (whsource.Source, error) { return s.updated(ctx, cur, u) })
}

// updated is a source with the settings an administrator saved.
func (s *Service) updated(ctx context.Context, cur whsource.Source, u Update) (whsource.Source, error) {
	if err := basedon.Check(ctx, Version(cur), "", cur.UpdatedAt); err != nil {
		return whsource.Source{}, err
	}
	if err := staysNoForm(cur, u); err != nil {
		return whsource.Source{}, err
	}
	next := cur
	if u.Enabled != nil {
		next.Enabled = *u.Enabled
	}
	auth := u.Auth
	auth.Secret, auth.PreviousSecret, auth.PreviousUntil = cur.Auth.Secret, cur.Auth.PreviousSecret, cur.Auth.PreviousUntil
	if u.Auth.Secret == "" {
		// Who set the password kept is kept with it (#3129).
		auth.SecretSetBy, auth.SecretSetAt = cur.Auth.SecretSetBy, cur.Auth.SecretSetAt
	}
	next.Auth = auth.Rotate(u.Auth.Secret, u.RotationOverlap, s.deps.Now())
	if err := s.checkEncryption(next.WithDefaults().Auth.Mode, u.Auth.Secret); err != nil {
		return whsource.Source{}, err
	}
	next.Config = u.Config
	next.Config.Persona = cur.Config.Persona
	next.Config.Input = cur.WithDefaults().Config.Input
	// A form's binding is the platform's (SetDecryptPersonas changes its
	// personas); an administrator changes the rest.
	next.Config.Form = cur.Config.Form
	next = next.WithDefaults()
	if err := keepPassword(cur.WithDefaults(), &next, u.Auth.Secret != ""); err != nil {
		return whsource.Source{}, err
	}
	if err := valid(cur.Config, next); err != nil {
		return whsource.Source{}, err
	}
	if err := s.checkInput(ctx, next); err != nil {
		return whsource.Source{}, err
	}
	return next, nil
}

// Delete removes a source and everything it wrote: its tables, its windows'
// resources, its raw segments, its registration and its record.
func (s *Service) Delete(ctx context.Context, name string) error {
	src, err := s.deps.Sources.Get(ctx, name)
	if err != nil {
		return err
	}
	if tg, err := s.deps.Tables.TargetFor(src.Connection); err == nil {
		s.dropTables(ctx, tg, src)
	} else {
		s.warn("the source's connection is gone; its tables were not dropped", name, err)
	}
	for _, step := range []func(context.Context, string) error{s.deleteWindows, s.deleteSegments, s.deleteRegistrations} {
		if err := step(ctx, name); err != nil {
			return err
		}
	}
	if src.IsIMAP() || src.IsForm() {
		if err := s.deps.Resources.DeleteAttachments(ctx, src); err != nil {
			return fmt.Errorf("deleting the source's attachments: %w", err)
		}
	}
	// A folder keeps its place once emptied (#1872), so the day folders the
	// windows and attachments sat in stay listed until they are removed.
	if err := s.deps.Resources.DeleteSourceFolder(ctx, src); err != nil {
		return fmt.Errorf("deleting the source's folders: %w", err)
	}
	if err := s.deps.Sources.Delete(ctx, name); err != nil {
		return err
	}
	s.deps.Changed()
	return nil
}

// deleteWindows deletes the resource every compacted window of a source is.
func (s *Service) deleteWindows(ctx context.Context, name string) error {
	ids, err := s.deps.Windows.ResourceIDs(ctx, name)
	if err != nil {
		return fmt.Errorf("listing the source's windows: %w", err)
	}
	for _, id := range ids {
		if err := s.deps.Resources.Delete(ctx, id); err != nil {
			return fmt.Errorf("deleting a window's resource: %w", err)
		}
	}
	return nil
}

// deleteSegments deletes every object the source wrote outside the resource
// store.
func (s *Service) deleteSegments(ctx context.Context, name string) error {
	keys, err := s.deps.Objects.ListKeys(ctx, s.deps.Bucket, whlayout.SourcePrefix(name))
	if err != nil {
		return fmt.Errorf("listing the source's segments: %w", err)
	}
	for _, key := range keys {
		if err := s.deps.Objects.DeleteObject(ctx, s.deps.Bucket, key); err != nil {
			return fmt.Errorf("deleting a segment: %w", err)
		}
	}
	return nil
}

// deleteRegistrations removes the record of the source's table.
func (s *Service) deleteRegistrations(ctx context.Context, name string) error {
	regs, err := s.deps.Registrations.BySource(ctx, tableregister.KindWebhook, name)
	if err != nil {
		return fmt.Errorf("reading the source's registration: %w", err)
	}
	for _, reg := range regs {
		if err := s.deps.Registrations.Delete(ctx, reg.ID); err != nil {
			return fmt.Errorf("removing the source's registration: %w", err)
		}
	}
	return nil
}

// dropTables drops a source's tables, logging rather than failing: the
// caller is already undoing or removing the source.
func (s *Service) dropTables(ctx context.Context, tg whtable.Target, src whsource.Source) {
	if err := s.deps.Tables.Drop(ctx, tg, src); err != nil {
		s.warn("dropping the source's tables", src.Name, err)
	}
}

func (s *Service) warn(msg, source string, err error) {
	s.deps.Logger.Warn("webhooks: "+msg, "source", logsan.SanitizeForLog(source),
		"error", logsan.SanitizeForLog(err.Error()))
}

// SyncPartitions makes a source's raw partitions match the window directories
// in the bucket by listing them all. Retention keeps the partitions by name and
// never lists (#2133); this is the repair an administrator runs when the two
// have drifted, a restore for one.
func (s *Service) SyncPartitions(ctx context.Context, name string) error {
	src, err := s.deps.Sources.Get(ctx, name)
	if err != nil {
		return err
	}
	src = src.WithDefaults()
	tg, err := s.deps.Tables.TargetFor(src.Connection)
	if err != nil {
		return err
	}
	if err := s.deps.Tables.SyncRaw(ctx, tg, src); err != nil {
		return fmt.Errorf("syncing the raw partitions of %s: %w", name, err)
	}
	// The sync lists the files retention has still to delete, so their
	// partitions are back and the release of each starts over (#3037).
	if err := s.deps.Windows.RestartReleases(ctx, name); err != nil {
		return fmt.Errorf("restarting the releases of %s: %w", name, err)
	}
	return nil
}
