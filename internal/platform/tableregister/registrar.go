package tableregister

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/tablename"

	"github.com/txn2/mcp-data-platform/internal/opsobs"
	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/convjob"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/fileread"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/regrecord"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/trino"
)

// Source is the object a registration is built over: where it lives, what it
// is, and who it belongs to. Each surface builds one from its own record, so
// the registrar never learns what a resource or an asset is.
type Source struct {
	Kind        string
	ID          string
	Name        string
	Bucket      string
	HeadKey     string
	ContentType string
}

// Caller is who is asking. Persona drives the connection boundary and the
// table-name prefix; IsAdmin lifts the ownership check on replacing a
// registration.
type Caller struct {
	UserID  string
	Email   string
	Persona string
	Roles   []string
	IsAdmin bool
	// OnBehalfOf is the address of the person an unattended caller acts for,
	// empty for a person acting as themselves. A managed-script run
	// authenticates as a principal that owns no stored file, so the authority
	// checks over the file being registered read this to reach what the run's
	// author reaches (#1419, #1487). The portal path never sets it: a browser
	// request is always somebody acting as themselves.
	OnBehalfOf string
	// OnBehalfOfSub is the subject that person authenticates as, when known,
	// so the file a run registers a table over is looked for in the library
	// its author's session files in (#1677).
	OnBehalfOfSub string
}

// Request is one registration.
type Request struct {
	Connection string
	// TableName is the caller's choice. Empty takes a slug of the source's
	// filename. Either way it is slugified and persona-prefixed.
	TableName string
	// Source names where the registration comes from: "portal" for a REST or
	// UI action, "mcp" for a tool call. It is recorded on the audit event.
	Source string
	// Repair asks the platform to save a corrected version of the file when it
	// cannot be read as a table the way it is stored, and to register that
	// version. Without it such a file is refused and the refusal says what is
	// wrong with it, because correcting somebody's file is not something to do
	// on the way to something they asked for.
	Repair bool
	// Follow moves the registration to the file's new head whenever a
	// revision or version of it is written (#1536). Off, the registration is
	// pinned to the directory it was registered over, and a later write
	// leaves it behind the file and says so. The surfaces default it to on;
	// the registrar takes the resolved choice.
	Follow bool
	// Header says whether a CSV's first line names its columns (#3146). Nil
	// is true, as before; false reads every line as a row.
	Header *bool
	// Columns names a CSV's columns in order, each "name" or "name TYPE",
	// in place of the names its first line gives or col1, col2 and so on for
	// a file with no header line. A type other than VARCHAR is held by
	// converting the file to Parquet (#3147).
	Columns []string
}

// Deps is what a Registrar needs.
type Deps struct {
	Store Store
	Trino Executor
	// Objects reads a source's bytes, keyed by source kind. It is per kind
	// because the two kinds do not have to share an object store: a
	// deployment names the portal's S3 connection and the managed-resources
	// one separately, and reading a resource through the portal's client
	// would look in the wrong bucket on any deployment that split them.
	Objects map[string]ObjectReader
	// Revisers save a corrected copy of a source as a new version of itself,
	// keyed by source kind the way Objects is and for the same reason: the two
	// kinds keep their version trails in different places. A kind with no
	// entry can be registered and refused, but not corrected.
	Revisers map[string]Reviser
	Scope    ConnectionScope
	Audit    AuditLogger
	// Holders names the webhook source a managed resource is one compacted
	// window of, so a resource that is part of a source's table reports that
	// table the way a registered file reports its own. Nil when the
	// deployment has no webhooks.
	Holders WindowHolders
	// Connections names the Trino connections the deployment serves, so a
	// refusal of a connection that cannot hold a table can name the ones
	// that can (#2213). Nil names none.
	Connections func() []string
	NewID       func() (string, error)
	MaxBytes    int64
	// MaxConvertBytes bounds the CSV a conversion to Parquet reads,
	// decompressed (#3147): the deployment's max_upload_bytes. Zero is
	// DefaultMaxConvertBytes.
	MaxConvertBytes int64
}

// DefaultMaxBytes bounds the CSV or JSON-lines file the registrar reads whole
// when the caller supplies no bound of its own. The platform passes the
// deployment's resources.managed.table_registration_max_bytes (#2069), which
// falls back to its upload ceiling when that is set (#1634) and to this when
// neither is: the upload default is 1 GiB, and a registration holds the file.
const DefaultMaxBytes = 100 << 20

// Log field names shared by this package's warnings.
const (
	logFieldError = "error"
	logFieldTable = "table"
)

// Registrar registers and unregisters tables over stored objects.
type Registrar struct {
	deps Deps
	jobs *convjob.Runner
}

// New creates a Registrar. A nil Store or Trino executor makes every call
// report that registration is unavailable rather than panicking, which is the
// state of a deployment with no database or no Trino toolkit.
func New(deps Deps) *Registrar {
	if deps.MaxBytes <= 0 {
		deps.MaxBytes = DefaultMaxBytes
	}
	return &Registrar{deps: deps, jobs: convjob.New(0, 0, 0)}
}

// ErrUnavailable means the deployment has no registration mechanism wired.
var ErrUnavailable = errors.New("table registration is not available on this deployment")

// Available reports whether registration is wired at all, so a surface can
// hide the action rather than offering one that always refuses.
func (r *Registrar) Available() bool {
	return r != nil && r.deps.Store != nil && r.deps.Trino != nil && len(r.deps.Objects) > 0
}

// objectsFor returns the reader for a source kind, or nil when the deployment
// has no store for it -- a platform with a portal but no managed resources
// configured, and the reverse.
func (r *Registrar) objectsFor(kind string) ObjectReader {
	return r.deps.Objects[kind]
}

// Register makes the source's directory readable as a table and records it.
//
// The order is deliberate: everything that can refuse does so before any
// statement runs, so a refused registration leaves nothing behind in Trino.
// The record is written last, because a row naming a table that was never
// created is worse than a table with no row -- the first is a lie a search hit
// repeats, the second is an object in a scratch schema.
func (r *Registrar) Register(ctx context.Context, caller Caller, src Source, req Request) (*Result, error) {
	// One operation per registration, by result, with a span under the call
	// or request that asked for it (#1898).
	ctx, op := opsobs.Start(ctx, opsobs.OpTableRegister)
	res, err := r.registerTable(ctx, caller, src, req)
	op.End(ctx, err)
	return res, err
}

// registerTable is the registration Register counts.
func (r *Registrar) registerTable(ctx context.Context, caller Caller, src Source, req Request) (*Result, error) {
	if !r.Available() {
		return nil, ErrUnavailable
	}
	if caller.Email == "" {
		return nil, ErrNoIdentity
	}

	p, err := r.plan(ctx, caller, src, req)
	if err != nil {
		// Every failure past this point is audited, not only one that had
		// already corrected the person's file. A refusal and a platform
		// failure are both things the caller was told and support is asked
		// about afterwards, and recording only the successes left the trail
		// saying that every registration this deployment ever attempted had
		// worked: two people failed to register a CSV on the same afternoon
		// and the audit query for them came back empty (#1775). The
		// correction, when there was one, is still on the event, and the
		// refusal still says so -- a message about the table alone would leave
		// them not knowing their file moved.
		//
		// The two refusals above this are not: a deployment that cannot
		// register anything is a state rather than an attempt, and a call
		// carrying no identity has nobody to record it against.
		r.audit(ctx, auditRecord{caller: caller, reg: p.reg, source: req.Source, repair: p.repair, err: err})
		return nil, repairedFailure(p.repair, err)
	}

	a := attempt{caller: caller, req: req, p: p}
	if p.reg.State == StateConverting {
		return r.startRegistration(ctx, a)
	}
	res, err := r.createTable(ctx, a)
	if err != nil {
		// A file converted for this registration belongs to no table now.
		r.removeConverted(ctx, p.src.Kind, p.reg.Location, p.reg.ConvertedKey)
		return nil, err
	}
	// The table this one replaced read a converted file of its own, which
	// nothing reads any more.
	if p.existing != nil && p.existing.ConvertedKey != p.reg.ConvertedKey {
		r.removeConverted(ctx, p.existing.SourceKind, p.existing.Location, p.existing.ConvertedKey)
	}
	return res, nil
}

// createTable runs a planned registration's DDL and records it.
func (r *Registrar) createTable(ctx context.Context, a attempt) (*Result, error) {
	caller, req, p := a.caller, a.req, a.p
	ddl := BuildDDL(p.reg, p.existing != nil)
	ran, execErr := r.runDDL(ctx, req.Connection, ddl)
	if execErr != nil {
		ddl, ran, execErr = r.settleCreate(ctx, a, ddl, ran, execErr)
	}
	r.audit(ctx, auditRecord{
		caller: caller, reg: p.reg, ddl: ddl, source: req.Source, repair: p.repair, err: execErr,
	})
	if execErr != nil {
		r.forgetDroppedRegistration(ctx, a, ran, execErr)
		r.dropAbandoned(ctx, a, ddl, ran, execErr)
		return nil, repairedFailure(p.repair, execErr)
	}

	// The DROP already removed the replaced table, so its row is stale
	// whatever happens next; dropping it before the insert is also what frees
	// the unique name for this one.
	//
	// Neither store write can be undone by the one that follows it, so both
	// take the table back out when they fail. The state that leaves -- a row
	// naming a table that is gone, or neither -- is one a query fails loudly
	// on and a second registration repairs. The state it avoids is the one
	// nothing reports: the table now reads the new file with the new columns,
	// and a surviving row would go on advertising the old ones from
	// toolView and SampleJoinSQL. IsStale does not cover it, because a
	// replacement that re-registers the same key to pick up a changed header
	// leaves the location it compares identical.
	//
	// Both failures also carry the correction the way the two above them do.
	// A file corrected on the way here stays corrected whatever the store
	// does, and an answer about the registration alone would leave its owner
	// not knowing a new version of their file exists.
	if p.existing != nil {
		if err := r.deps.Store.Delete(ctx, p.existing.ID); err != nil {
			r.rollBackTable(ctx, a, err)
			return nil, repairedFailure(p.repair, failedf("replacing the previous registration", err))
		}
	}
	if err := r.record(ctx, a); err != nil {
		r.unrecorded(ctx, a, err)
		return nil, repairedFailure(p.repair, failedf("recording the registration", err))
	}
	// A correction moved the file's head, which is the same move every other
	// write makes, so every OTHER registration over the file is followed or
	// reported behind exactly as it would be after a revision uploaded by
	// hand. The one just written is current by construction.
	if p.repair != nil {
		p.repair.Followed = r.followOthers(ctx, p.src, p.repair.Version, p.reg.ID)
	}
	res := &Result{Registration: p.reg, Source: p.src, Correction: p.repair, Warnings: p.warnings}
	// A replacement ran DROP TABLE, so the other tables on the connection are
	// checked afterwards (#1546), except the one just created.
	if p.existing != nil {
		res.Siblings = r.reconcileConnection(ctx, req.Connection, p.reg.ID,
			"the table was removed while "+p.reg.QualifiedName()+" was replaced.")
	}
	return res, nil
}

// planned is one registration under construction: where it lands, the source
// it is built over -- which is not the source that was handed in when the file
// had to be corrected first -- the record to write, the registration it
// replaces, and what a correction changed.
type planned struct {
	target   trino.ScratchConfig
	src      Source
	reg      Registration
	existing *Registration
	repair   *RepairReport
	// warnings are what reading the file noticed, and shape how a CSV
	// converted to Parquet is read (#3146, #3147).
	warnings []string
	shape    fileread.Shape
}

// plan works out everything a registration is made of and refuses on anything
// it cannot establish, before any statement runs.
//
// The order is what keeps a refusal from arriving after a write. Where the
// table lands and what it is called are settled first, so a caller who is not
// granted the connection, or who is asking for a name somebody else holds,
// learns that before their file is read -- and long before a correction of it
// would be saved.
func (r *Registrar) plan(ctx context.Context, caller Caller, src Source, req Request) (*planned, error) {
	// The plan is returned even when it fails, because part of it may already
	// have happened: a correction is a write, and the caller has to be able to
	// see one that a later refusal followed.
	//
	// What the request itself says is filled in before the first check, so the
	// audit event for an attempt that got no further than the connection
	// boundary still names the connection it was refused on and the file it
	// was for. claim settles the rest on top.
	p := &planned{src: src, reg: Registration{
		SourceKind:   src.Kind,
		SourceID:     src.ID,
		Connection:   req.Connection,
		RegisteredBy: caller.Email,
		Follow:       req.Follow,
		Repair:       req.Repair,
	}}
	shape, err := fileread.ShapeOf(req.Header, req.Columns)
	if err != nil {
		return p, csvRefusal(err)
	}
	if err := r.claim(ctx, caller, req, p); err != nil {
		return p, err
	}
	c, err := r.contentFor(ctx, p.src, shape)
	if err != nil {
		return p, err
	}
	p.reg.Format = c.format
	if err := shape.For(c.format); err != nil {
		return p, csvRefusal(err)
	}
	p.reg.Headerless, p.reg.ColumnsGiven = shape.Headerless, len(shape.Given) > 0
	if c.convert {
		return p, r.describeConverted(ctx, p, shape, c)
	}
	// Only a CSV is corrected. A JSON-lines file carries every value exactly,
	// so what can be wrong with one is the shape of a line, which describe
	// refuses by line number; there is nothing to rewrite on its owner's
	// behalf that they would not rather write themselves. A Parquet file
	// declares its own columns and types, and has nothing to correct either:
	// repair asked of either is accepted and does nothing.
	if c.format == FormatCSV {
		c.body, err = r.correct(ctx, caller, req, c.body, p)
		if err != nil {
			return p, err
		}
	}
	warning, err := r.describe(ctx, p.src, c, shape, &p.reg)
	if warning != "" {
		p.warnings = append(p.warnings, warning)
	}
	return p, err
}

// describeConverted describes a registration over a file converted to Parquet
// (#3147, #3173): the table reads its own converted file, which a conversion
// run apart from the request writes, and until it does the registration waits
// on it. What can be refused now is, rather than after the conversion starts.
func (r *Registrar) describeConverted(ctx context.Context, p *planned, shape fileread.Shape, c content) error {
	if DirectoryOf(p.src.HeadKey) == "" {
		return refusedf("this file is not stored under a directory of its own, so no table can be pointed at it")
	}
	if _, ok := r.objectsFor(p.src.Kind).(fileread.Store); !ok {
		return cannotConvert(c.format)
	}
	if err := r.checkConvertSize(p.src, c); err != nil {
		return err
	}
	if c.format == FormatCSV {
		if err := r.describeHead(ctx, p, shape); err != nil {
			return err
		}
	}
	id, err := r.newID()
	if err != nil {
		return err
	}
	token, err := r.newID()
	if err != nil {
		return err
	}
	key := fileread.KeyFor(p.src.HeadKey, id)
	p.reg.ID, p.reg.Format, p.shape = id, FormatParquet, shape
	p.reg.Location, p.reg.ConvertedKey = LocationURI(p.src.Bucket, DirectoryOf(key)), key
	p.reg.Conversion = Conversion{State: StateConverting, TotalBytes: c.size, Token: token, At: time.Now()}
	return nil
}

// checkConvertSize refuses a file whose size alone is past what a conversion
// reads. A gzipped CSV's is not what it reads, so it is measured as it runs.
func (r *Registrar) checkConvertSize(src Source, c content) error {
	switch limit := r.maxConvertBytes(); {
	case c.size <= limit || tablecsv.IsGzipName(src.HeadKey) && c.format == FormatCSV:
		return nil
	case c.format == FormatParquet:
		return csvRefusal(fileread.TooLargeParquet(limit))
	default:
		return csvRefusal(fileread.TooLarge(limit))
	}
}

// describeHead reads a CSV's first record, so one refused at its first line,
// or whose first line reads like a row, is answered at once.
func (r *Registrar) describeHead(ctx context.Context, p *planned, shape fileread.Shape) error {
	record, err := r.head(ctx, p.src)
	if err == nil {
		_, err = csvColumns(shape, record)
	}
	if err != nil {
		return err
	}
	if warning := fileread.Warning(shape, record); warning != "" {
		p.warnings = append(p.warnings, warning)
	}
	return nil
}

// claim settles where the registration lands and what it is called, refusing a
// name somebody else registered.
func (r *Registrar) claim(ctx context.Context, caller Caller, req Request, p *planned) error {
	target, err := r.resolveTarget(caller, req.Connection)
	if err != nil {
		return err
	}

	table := tableNameFor(caller, p.src, req)
	if table == "" {
		return refusedf("a table name could not be derived; give one explicitly")
	}

	// Where the table lands and what it is called, on top of what plan already
	// took from the request. It is settled here rather than at the end so an
	// audit event written for a failure that followed names the table it was
	// for.
	p.target = target
	p.reg.Catalog, p.reg.Schema, p.reg.Table = target.Catalog, target.Schema, table

	p.existing, err = r.deps.Store.ByName(ctx, req.Connection, target.Catalog, target.Schema, table)
	if err != nil {
		return failedf("checking the table name", err)
	}
	return mayReplace(caller, p.existing, target, table)
}

// correct answers a file that cannot be read as a table the way it is stored.
//
// Unasked, the answer is a refusal naming what is wrong with it. Asked, a
// corrected copy is saved as a new version of the file itself, through the
// version mechanism the source kind already has: the bytes that were uploaded
// stay as the version they are, the correction is the version on top of them,
// and it is revertible from the same panel every other version is. The
// registration is then built over the new version's directory, which holds
// that one file.
func (r *Registrar) correct(
	ctx context.Context, caller Caller, req Request, body []byte, p *planned,
) ([]byte, error) {
	defect := tablecsv.Inspect(body)
	if defect == nil {
		return body, nil
	}
	// Nothing is offered that the platform cannot honestly do. Bytes in an
	// encoding it does not convert are read wrongly by everything downstream,
	// including the correction, so a repair of that file would replace the
	// person's data with mojibake and report it as a fix; records that do not
	// match the header, or that cannot be parsed through, are ones the
	// correction refuses in turn, and offering it would answer the caller
	// twice with two different problems (#1449).
	if !defect.Correctable() {
		return nil, refusedf("%s %s", defect.Reason(), defect.Remedy())
	}
	if !req.Repair {
		return nil, needsRepairf("%s Register it again asking for the file to be corrected, and a corrected"+
			" version is saved and registered; the file as it was uploaded stays as the version before it.",
			defect.Reason())
	}
	if r.deps.Revisers[p.src.Kind] == nil {
		return nil, noReviserf(defect, p.src.Kind)
	}

	corrected, repair, err := r.saveCorrected(ctx, &p.src, caller, body)
	if err != nil {
		return nil, err
	}
	p.repair = repair
	return corrected, nil
}

// noReviserf refuses a correction of a kind this deployment keeps no version
// history for. A correction is a version of the file, so with nowhere to
// record one there is nothing to offer: writing the corrected bytes anywhere
// else would put a file in somebody's library that no version panel can undo.
func noReviserf(defect *tablecsv.Defect, kind string) error {
	return refusedf("%s This deployment keeps no version history for a stored %s, so there is nowhere to"+
		" save a corrected version; correct the file where it was written and upload it again.",
		defect.Reason(), kind)
}

// saveCorrected writes a corrected copy of a file as its next version and
// moves src onto that version, reporting what the correction changed.
//
// It is the one correction the platform makes, taken by both the registration
// that was asked to correct its file and the follow of a registration carrying
// that choice (#1577). Sharing it is what keeps the two honest with each
// other: the same bytes, the same change summary on the version trail, and the
// same report a surface renders, whichever of them saved it.
//
// caller is who the version is written under, and is not always the person
// making the request: a follow acts for the registrant.
//
// Checking that the kind has a reviser at all is the caller's: every call site
// holds the defect the refusal has to name, which noReviserf writes.
func (r *Registrar) saveCorrected(
	ctx context.Context, src *Source, caller Caller, body []byte,
) ([]byte, *RepairReport, error) {
	corrected, report, err := tablecsv.Normalize(body)
	if err != nil {
		// A file the CSV package cannot correct is a refusal the caller can
		// act on; anything else is the platform's.
		if errors.Is(err, tablecsv.ErrUncorrectable) {
			return nil, nil, refusedf("%s", err.Error())
		}
		return nil, nil, failedf("correcting the file", err)
	}
	revised, err := r.deps.Revisers[src.Kind].Revise(ctx, *src, caller, corrected, regrecord.RepairSummary(report))
	if err != nil {
		return nil, nil, failedf("saving a corrected version of the file", err)
	}

	src.Bucket, src.HeadKey, src.ContentType = revised.Bucket, revised.Key, contenttype.CSV
	return corrected, &RepairReport{NormalizeReport: report, Version: revised.Version}, nil
}

// describe fills in what only the file decides: the directory the table reads
// and the columns it declares.
func (r *Registrar) describe(ctx context.Context, src Source, c content, shape fileread.Shape, reg *Registration) (string, error) {
	location, err := r.locationFor(ctx, src)
	if err != nil {
		return "", err
	}
	columns, warning, err := c.columnsOf(shape)
	if err != nil {
		return "", err
	}
	reg.Location, reg.Columns = location, columns
	reg.ID, err = r.newID()
	return warning, err
}

// repairedFailure keeps a correction visible when what it was made for failed
// afterwards. The person's file changed either way, and an answer about the
// table alone would leave them not knowing that.
func repairedFailure(repair *RepairReport, err error) error {
	if repair == nil {
		return err
	}
	return &repaired{repair: repair, err: err}
}

// repaired is an error carrying the correction that preceded it, so a surface
// can say what happened to the file even when it cannot repeat what happened
// to the table.
type repaired struct {
	repair *RepairReport
	err    error
}

func (e *repaired) Error() string {
	return e.repair.Summary() + " The table was not created: " + e.err.Error()
}

func (e *repaired) Unwrap() error { return e.err }

// RepairOf returns the correction an error carries, or nil when it carries
// none. A surface that replaces a platform failure's text with its own uses it
// to keep the part about the file.
func RepairOf(err error) *RepairReport {
	var carried *repaired
	if errors.As(err, &carried) {
		return carried.repair
	}
	return nil
}

// resolveTarget applies the connection boundary and finds where registrations
// land on that connection.
//
// A refusal names the connections this caller can register on, so the fix is
// in the message (#2213).
func (r *Registrar) resolveTarget(caller Caller, connection string) (trino.ScratchConfig, error) {
	target, err := r.targetOf(caller, connection)
	if err != nil {
		return trino.ScratchConfig{}, &refusedTargetError{err: err, choices: r.ScratchConnections(caller)}
	}
	return target, nil
}

// targetOf is resolveTarget without the choices on its refusal.
func (r *Registrar) targetOf(caller Caller, connection string) (trino.ScratchConfig, error) {
	if r.deps.Scope != nil && !r.deps.Scope.AllowConnection(caller.Persona, connection) {
		return trino.ScratchConfig{}, ErrConnectionDenied
	}
	target, ok := r.deps.Trino.ScratchTarget(connection)
	if !ok || !target.Configured() {
		return trino.ScratchConfig{}, ErrNoScratchTarget
	}
	// Asked here rather than left to the DDL. Creating the table is write SQL,
	// so a read-only connection refuses it however its target is configured --
	// but it refuses from inside the Trino interceptor, as an error this layer
	// cannot classify, and the surface above can then only call it a platform
	// failure. Asking first turns the same outcome into a refusal that says
	// which connection and why.
	if !r.deps.Trino.AcceptsWrites(connection) {
		return trino.ScratchConfig{}, ErrConnectionReadOnly
	}
	return target, nil
}

// mayReplace decides whether this caller may take over a name someone already
// registered. A registration is replaced only by the person who made it or by
// an administrator; anyone else is told who holds it, because a shared schema
// where the last writer silently wins is a schema nobody can rely on.
func mayReplace(caller Caller, existing *Registration, target trino.ScratchConfig, table string) error {
	if existing == nil {
		return nil
	}
	if caller.IsAdmin || existing.RegisteredBy == caller.Email {
		return nil
	}
	return refusedf("%s.%s.%s is already registered by %s; choose another table name",
		target.Catalog, target.Schema, table, existing.RegisteredBy)
}

// locationFor returns the directory the external table points at, refusing a
// directory that holds anything besides the source object and the files Hive
// skips.
//
// The refusal is the whole protection. Hive reads every non-hidden object
// under an external location and parses it as CSV, so a stray file beside the
// content does not fail the query -- it comes back as rows. A hidden file is
// not read at all, which is why an asset's thumbnails are written under
// leading-dot names; anything Hive would read is named back to the caller.
//
// The rule cuts both ways: a source object under a hidden name of its own is
// refused, because a table over it would be built, recorded and queried
// without error and return nothing.
func (r *Registrar) locationFor(ctx context.Context, src Source) (string, error) {
	dir := DirectoryOf(src.HeadKey)
	if dir == "" {
		return "", refusedf("this file is not stored under a directory of its own, so no table can be pointed at it")
	}
	if hiddenToHive(fileNameOf(src.HeadKey)) {
		return "", refusedf(
			"a name beginning with \".\" or \"_\" is skipped by Trino, so a table over this file would return no rows; upload it under another name and register that")
	}
	objects := r.objectsFor(src.Kind)
	if objects == nil {
		return "", ErrUnavailable
	}

	entries, truncated, err := objects.ListDirectory(ctx, src.Bucket, dir)
	if err != nil {
		return "", failedf("listing the file's directory", err)
	}
	if truncated {
		return "", refusedf("this file's directory holds more objects than can be checked, so it cannot be registered")
	}

	var siblings []string
	for _, e := range entries {
		if e.Key == src.HeadKey {
			continue
		}
		name := fileNameOf(e.Key)
		if hiddenToHive(name) {
			continue
		}
		siblings = append(siblings, name)
	}
	if len(siblings) > 0 {
		sort.Strings(siblings)
		return "", refusedf(
			"a table reads every file in this file's directory, and %s sits beside it; move or remove it and register again "+
				"(a script output written before each version had a directory of its own: run the script again and register the version it writes)",
			tablecsv.JoinAnd(siblings))
	}

	return LocationURI(src.Bucket, dir), nil
}

// hiddenToHive reports whether Hive skips a file of this name. The Hive
// connector's hidden-file filter drops any name beginning with "." or "_",
// confirmed on Trino 476, so such a file sits in an external location without
// contributing rows. An asset's thumbnails are written under those names for
// exactly this reason, and every CSV asset rendered in the portal holds two of
// them beside its content.
func hiddenToHive(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}

// content is what a registration reads of its file: the format it is read
// in, and either the whole body -- a CSV or a JSON-lines file, whose columns
// and readability only the rest of the bytes settle (#1441) -- or, for a
// Parquet file, the columns its footer declares, which is all of it that is
// read.
type content struct {
	format  string
	body    []byte
	columns []Column
	// convert means the table reads a Parquet copy a conversion makes rather
	// than the file (#3147, #3173), and body is empty: the conversion streams
	// the file, of size.
	convert bool
	size    int64
}

// columnsOf returns the columns the content declares, read as shape says for
// a CSV, and the warning a first line that reads like a row earns.
func (c content) columnsOf(shape fileread.Shape) (cols []Column, warning string, err error) {
	if c.format == FormatParquet {
		return c.columns, "", nil
	}
	cols, warning, err = fileread.BodyColumns(c.format, c.body, shape)
	return cols, warning, csvRefusal(err)
}

// contentFor reads what a registration is built over, in the format the file
// is read in.
//
// A CSV or JSON-lines file is read whole, within the deployment's read cap. A
// Parquet file is not: its footer is read by range, so it registers at any
// size (#1833), and only one storing unsigned 32- or 64-bit integers, which
// the query engine reads back wrongly, is converted (#3173).
func (r *Registrar) contentFor(ctx context.Context, src Source, shape fileread.Shape) (content, error) {
	format := fileread.FormatOf(src.ContentType, src.HeadKey)
	if format == "" {
		return content{}, ErrNotTabular
	}
	objects := r.objectsFor(src.Kind)
	if objects == nil {
		return content{}, ErrUnavailable
	}
	if format == FormatParquet {
		cols, size, err := fileread.ParquetColumns(ctx, objects, src.Bucket, src.HeadKey)
		return content{format: format, columns: cols, convert: fileread.Unsigned(cols), size: size}, readRefusal(err)
	}
	// The size is learned by a ranged read first, so a file over the bound is
	// refused without being read into memory (#2069). A store that cannot
	// answer the probe is read whole and measured after, as before.
	size, sizeErr := fileread.Size(ctx, objects, src.Bucket, src.HeadKey)
	if format == FormatCSV && (sizeErr == nil || tablecsv.IsGzipName(src.HeadKey)) && r.needsConversion(src, size, shape) {
		return content{format: format, convert: true, size: size}, nil
	}
	if sizeErr == nil && size > r.deps.MaxBytes {
		return content{}, r.tooLarge()
	}
	return r.readWhole(ctx, objects, src, format)
}

// readWhole reads a CSV or JSON-lines file whole, within the read cap.
func (r *Registrar) readWhole(ctx context.Context, objects ObjectReader, src Source, format string) (content, error) {
	body, _, err := objects.GetObject(ctx, src.Bucket, src.HeadKey)
	if err != nil {
		return content{}, failedf("reading the file", err)
	}
	if int64(len(body)) > r.deps.MaxBytes {
		return content{}, r.tooLarge()
	}
	return content{format: format, body: body}, nil
}

// tooLarge refuses a CSV or JSON-lines file over the bound, naming the bound
// and the format that has none.
func (r *Registrar) tooLarge() error {
	return refusedf("the file is larger than the %d MB a JSON-lines registration reads; "+
		"a CSV is converted to Parquet at any size up to the upload limit, and a Parquet file registers at any size",
		r.deps.MaxBytes>>20)
}

// tableNameFor derives the name the table takes.
func tableNameFor(caller Caller, src Source, req Request) string {
	raw := req.TableName
	if strings.TrimSpace(raw) == "" {
		// The filename is what a person recognizes the file by, and it is what
		// they would have typed.
		raw = fileNameOf(src.HeadKey)
		if tablename.Slugify(raw) == "" {
			raw = src.Name
		}
	}
	slug := tablename.Slugify(raw)
	if slug == "" {
		return ""
	}
	return tablename.Prefixed(caller.Persona, slug)
}

// fileNameOf returns the last segment of an object key.
func fileNameOf(key string) string {
	if idx := strings.LastIndex(key, "/"); idx >= 0 {
		return key[idx+1:]
	}
	return key
}

// newID mints a registration id.
func (r *Registrar) newID() (string, error) {
	if r.deps.NewID == nil {
		return "", errors.New("no id generator configured")
	}
	id, err := r.deps.NewID()
	if err != nil {
		return "", failedf("generating a registration id", err)
	}
	return id, nil
}

// runDDL issues the statements a registration is made of, in order, and
// returns the ones that ran. What ran matters on a failure: a replacement
// begins by dropping the table it takes over, so whether that statement is
// among them decides whether the registration it replaces still describes
// anything.
func (r *Registrar) runDDL(ctx context.Context, connection string, ddl []string) ([]string, error) {
	ran := make([]string, 0, len(ddl))
	for _, stmt := range ddl {
		if err := r.deps.Trino.Exec(ctx, connection, stmt); err != nil {
			return ran, failedf("registering the table", err)
		}
		ran = append(ran, stmt)
	}
	return ran, nil
}

// forgetDroppedRegistration removes the row of a registration whose table the
// DDL already dropped before failing.
//
// A replacement runs DROP then CREATE. When the CREATE is the statement that
// failed, the previous table is gone and its row is the only thing still
// claiming it exists -- listed by toolView and hitTable, offered with a sample
// query, and not marked stale, because a replacement registering the same key
// leaves the location IsStale compares identical. Removing it is the same rule
// rollBackTable applies from the other side: nothing describes what is not
// there.
//
// When the DROP itself failed, nothing ran that changed anything and the row
// is still accurate, so it is left alone. That is the whole reason runDDL
// reports what it got through.
//
// A delete that fails is logged, not returned. It leaves the state this
// function exists to avoid, which is also the state before it existed: the
// answer already tells the caller to register again, and doing so replaces the
// row and rebuilds the table.
func (r *Registrar) forgetDroppedRegistration(ctx context.Context, a attempt, ran []string, cause error) {
	replaced := a.p.existing
	if replaced == nil || !slices.Contains(ran, DropTableStatement(a.p.reg)) {
		return
	}
	ctx, cancel := cleanupContext(ctx)
	defer cancel()
	delErr := r.deps.Store.Delete(ctx, replaced.ID)
	r.audit(ctx, auditRecord{
		caller: a.caller, reg: *replaced, ddl: ran, source: a.req.Source, err: errors.Join(cause, delErr),
	})
	if delErr != nil {
		slog.WarnContext(ctx, "table registration: the replaced table was dropped and its record could not be removed",
			"registration", logsan.SanitizeForLog(replaced.ID),
			logFieldTable, logsan.SanitizeForLog(replaced.QualifiedName()),
			logFieldError, logsan.SanitizeForLog(delErr.Error()))
	}
}

// attempt is one registration in progress: who asked, what they asked for, and
// the plan it was built from. Both halves of the reconciliation a partial
// failure needs are answered from it.
type attempt struct {
	caller Caller
	req    Request
	p      *planned
	// held means the registration's own record was written before its table,
	// waiting on a conversion, and is completed rather than inserted.
	held bool
}

// cleanupTimeout bounds the reconciliation a failed registration does. The
// context it runs on has had cancellation taken off it, so this is the only
// thing standing between a wedged database and a request goroutine that never
// returns: the audit write goes to the same pool the write that failed came
// from.
const cleanupTimeout = 30 * time.Second

// cleanupContext is the context a reconciliation runs on. Cancellation comes
// off, because the write that failed may have failed BECAUSE the caller
// disconnected, and cleaning up what the request already did is exactly the
// work that has to outlive it; a deadline goes back on for the reason above.
func cleanupContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
}

// unrecorded settles the table of a registration whose record could not be
// written. A name another registration of the same file recorded while this
// one ran is theirs, and so is the table under it: only a registration of the
// same file can have replaced this one's table (#2131). A later conversion of
// the same registration took its place: the table is that one's. Any other
// failure rolls the table back.
func (r *Registrar) unrecorded(ctx context.Context, a attempt, err error) {
	if a.held && r.superseded(ctx, err, a.p.reg) {
		return
	}
	if !errors.Is(err, ErrNameTaken) {
		r.rollBackTable(ctx, a, err)
	}
}

// rollBackTable removes the table a registration just created when the row
// recording it could not be written, or when the row of the registration it
// replaces could not be removed.
//
// Without it a failed registration leaves the table in one of two states that
// no surface reports. Unrecorded, it stands in the scratch schema with nothing
// naming it: nothing lists it, and registering the same source again fails in
// Trino, because BuildDDL issues a DROP only when replacing a registration
// that exists and there is no longer one to find. Recorded by the registration
// it was replacing, it is worse -- the row describes the file and columns of
// the version before it while the table serves the one after.
//
// The drop is audited, because the event written a moment earlier says the
// table was created and the trail would otherwise end there. It runs on a
// context that is not the request's: a store write refused because the caller
// disconnected cancels the request, and cleanup of what the request already
// did is exactly the work that has to outlive it.
//
// A drop that fails is logged rather than returned, and joined onto the cause
// on the event so the trail says the table is still there. The caller is being
// told the registration failed either way, and the store error is the half of
// it they can act on.
func (r *Registrar) rollBackTable(ctx context.Context, a attempt, cause error) {
	ctx, cancel := cleanupContext(ctx)
	defer cancel()
	reg := a.p.reg
	stmt := DropTableStatement(reg)
	execErr := r.deps.Trino.Exec(ctx, a.req.Connection, stmt)
	r.audit(ctx, auditRecord{
		caller: a.caller, reg: reg, ddl: []string{stmt}, source: a.req.Source, err: errors.Join(cause, execErr),
	})
	if execErr != nil {
		slog.WarnContext(ctx, "table registration: the record could not be written and the table it made could not be dropped",
			logFieldTable, logsan.SanitizeForLog(reg.QualifiedName()),
			logFieldError, logsan.SanitizeForLog(execErr.Error()))
	}
}

// Unregister drops a registered table and forgets it.
//
// Dropping a Hive external table removes the metastore entry and leaves the
// objects, so unregistering never touches the file the person uploaded. The
// row goes even when the DROP fails: the alternative is a record of a table
// nobody can remove through the platform, and the DROP is IF EXISTS so a table
// already gone is not an error in the first place.
func (r *Registrar) Unregister(ctx context.Context, caller Caller, id, source string) error {
	if !r.Available() {
		return ErrUnavailable
	}
	reg, err := r.mayUnregister(ctx, caller, id)
	if err != nil {
		return err
	}

	stmt := DropTableStatement(*reg)
	execErr := r.deps.Trino.Exec(ctx, reg.Connection, stmt)
	r.audit(ctx, auditRecord{caller: caller, reg: *reg, ddl: []string{stmt}, source: source, err: execErr})
	if execErr != nil {
		slog.WarnContext(ctx, "table registration: dropping the table failed; the record is removed anyway",
			"registration", logsan.SanitizeForLog(reg.ID),
			logFieldTable, logsan.SanitizeForLog(reg.QualifiedName()),
			logFieldError, logsan.SanitizeForLog(execErr.Error()))
	}
	if err := r.deps.Store.Delete(ctx, reg.ID); err != nil {
		return failedf("removing the registration", err)
	}
	r.removeConverted(ctx, reg.SourceKind, reg.Location, reg.ConvertedKey)
	// The DROP may have taken a name-prefix sibling with it (#1546); the
	// registrations left on the connection are checked and the listing says
	// so. An unregister answers nothing but its own outcome, so the record is
	// where this is reported.
	r.reconcileConnection(ctx, reg.Connection, "", "the table was removed while "+reg.QualifiedName()+" was dropped.")
	return nil
}

// mayUnregister reads the registration and decides whether this caller may
// drop it: the person who made it, or an administrator. An id that does not
// exist is answered before identity, so a probe learns nothing about what is
// registered.
func (r *Registrar) mayUnregister(ctx context.Context, caller Caller, id string) (*Registration, error) {
	reg, err := r.deps.Store.Get(ctx, id)
	if err != nil {
		return nil, err //nolint:wrapcheck // the store's ErrNotFound is what a surface renders
	}
	if reg == nil {
		return nil, ErrNotFound
	}
	if r.deps.Scope != nil && !r.deps.Scope.AllowConnection(caller.Persona, reg.Connection) {
		return nil, ErrConnectionDenied
	}
	if caller.Email == "" {
		return nil, ErrNoIdentity
	}
	if reg.SourceKind == KindWebhook {
		return nil, refusedf("%s is the table of webhook source %s; it is removed by deleting the source",
			reg.QualifiedName(), reg.SourceID)
	}
	if !caller.IsAdmin && reg.RegisteredBy != caller.Email {
		return nil, refusedf("%s was registered by %s and only they or an administrator can remove it",
			reg.QualifiedName(), reg.RegisteredBy)
	}
	return reg, nil
}

// UnregisterAllForSource drops every table registered over a source. It is
// what a resource or asset delete calls: the file is going, and a table over
// where it used to be would return nothing and explain nothing.
//
// It is best-effort by design. The delete that triggered it has its own
// reasons to succeed, and failing it because a scratch table could not be
// dropped would make an unrelated Trino outage look like a broken delete.
func (r *Registrar) UnregisterAllForSource(ctx context.Context, kind, sourceID string) {
	if !r.Available() {
		return
	}
	regs, err := r.deps.Store.BySource(ctx, kind, sourceID)
	if err != nil {
		slog.WarnContext(ctx, "table registration: could not list registrations of a deleted source",
			"kind", logsan.SanitizeForLog(kind), "source", logsan.SanitizeForLog(sourceID), logFieldError, logsan.SanitizeForLog(err.Error()))
		return
	}
	dropped := map[string]string{}
	for _, reg := range regs {
		if err := r.deps.Trino.Exec(ctx, reg.Connection, DropTableStatement(reg)); err != nil {
			slog.WarnContext(ctx, "table registration: dropping the table of a deleted source failed",
				logFieldTable, logsan.SanitizeForLog(reg.QualifiedName()), logFieldError, logsan.SanitizeForLog(err.Error()))
		}
		if err := r.deps.Store.Delete(ctx, reg.ID); err != nil {
			slog.WarnContext(ctx, "table registration: removing the record of a deleted source failed",
				"registration", logsan.SanitizeForLog(reg.ID), logFieldError, logsan.SanitizeForLog(err.Error()))
		}
		r.removeConverted(ctx, reg.SourceKind, reg.Location, reg.ConvertedKey)
		dropped[reg.Connection] = reg.QualifiedName()
	}
	for connection, table := range dropped {
		r.reconcileConnection(ctx, connection, "", "the table was removed while "+table+" was dropped with its file.")
	}
}

// BySource returns every registration over one source.
func (r *Registrar) BySource(ctx context.Context, kind, sourceID string) ([]Registration, error) {
	if !r.Available() {
		return nil, nil //nolint:nilnil // no registrations is an answer, not a failure
	}
	return r.deps.Store.BySource(ctx, kind, sourceID) //nolint:wrapcheck // transparent read pass-through
}

// ForSources returns the registrations of many sources at once.
func (r *Registrar) ForSources(ctx context.Context, kind string, ids []string) (map[string][]Registration, error) {
	if !r.Available() || len(ids) == 0 {
		return nil, nil //nolint:nilnil // no registrations is an answer, not a failure
	}
	return r.deps.Store.ForSources(ctx, kind, ids) //nolint:wrapcheck // transparent read pass-through
}

// TablesFor is ForSources, plus, for managed resources that are compacted
// hours of a webhook source, that source's table.
func (r *Registrar) TablesFor(ctx context.Context, kind string, ids []string) (map[string][]Registration, error) {
	found, err := r.ForSources(ctx, kind, ids)
	if err != nil || kind != KindResource || r.deps.Holders == nil || len(ids) == 0 {
		return found, err
	}
	return r.withHourTables(ctx, found, ids)
}

// withHourTables adds, to what TablesFor found, the table of the webhook
// source each managed resource that is one of its hours belongs to.
func (r *Registrar) withHourTables(ctx context.Context, found map[string][]Registration, ids []string) (map[string][]Registration, error) {
	holders, err := r.deps.Holders.SourcesForResources(ctx, ids)
	if err != nil || len(holders) == 0 {
		return found, err //nolint:wrapcheck // transparent read pass-through
	}
	names := make([]string, 0, len(holders))
	for _, source := range holders {
		names = append(names, source)
	}
	bySource, err := r.deps.Store.ForSources(ctx, KindWebhook, names)
	if err != nil {
		return nil, err //nolint:wrapcheck // transparent read pass-through
	}
	if found == nil {
		found = make(map[string][]Registration, len(holders))
	}
	for id, source := range holders {
		found[id] = append(found[id], bySource[source]...)
	}
	return found, nil
}

// TablesOf is BySource for one file, plus, when the file is a managed
// resource that is a compacted window of a webhook source, that source's table.
// It keeps BySource's order, newest first, with the source's table after the
// file's own registrations.
func (r *Registrar) TablesOf(ctx context.Context, kind, id string) ([]Registration, error) {
	regs, err := r.BySource(ctx, kind, id)
	if err != nil || kind != KindResource || r.deps.Holders == nil {
		return regs, err
	}
	holders, err := r.deps.Holders.SourcesForResources(ctx, []string{id})
	if err != nil {
		return nil, err //nolint:wrapcheck // transparent read pass-through
	}
	source, ok := holders[id]
	if !ok {
		return regs, nil
	}
	own, err := r.deps.Store.BySource(ctx, KindWebhook, source)
	if err != nil {
		return nil, err //nolint:wrapcheck // transparent read pass-through
	}
	return append(regs, own...), nil
}

// List returns a page of registrations across every source, with the total the
// filter matched.
//
// The connection boundary is the filter's, not this method's: the caller of a
// listing is the surface that enumerated what this person reaches, and pushing
// it into the query is what keeps the count and the page in agreement.
func (r *Registrar) List(ctx context.Context, f Filter) ([]Registration, int, error) {
	if !r.Available() {
		return nil, 0, nil
	}
	return r.deps.Store.List(ctx, f) //nolint:wrapcheck // transparent read pass-through
}

// Visible reads one registration for a caller who may see it.
//
// A registration on a connection the caller's persona is not granted is
// answered as ErrNotFound rather than as a denial: the caller cannot query the
// table, cannot act on it, and telling them it exists discloses a table name
// somebody else registered in a schema they have no reach into. An
// administrator is unrestricted, as everywhere else.
func (r *Registrar) Visible(ctx context.Context, caller Caller, id string) (*Registration, error) {
	if !r.Available() {
		return nil, ErrUnavailable
	}
	reg, err := r.deps.Store.Get(ctx, id)
	if err != nil {
		return nil, err //nolint:wrapcheck // the store's ErrNotFound is what a surface renders
	}
	if reg == nil {
		return nil, ErrNotFound
	}
	if !r.maySee(caller, reg.Connection) {
		return nil, ErrNotFound
	}
	return reg, nil
}

// maySee applies the persona connection boundary to a read.
//
// A deployment with no scope wired has no persona rules to apply, which is the
// single-persona shape every connection is reachable in; denying there would
// hide every table on it.
func (r *Registrar) maySee(caller Caller, connection string) bool {
	if caller.IsAdmin || r.deps.Scope == nil {
		return true
	}
	return r.deps.Scope.AllowConnection(caller.Persona, connection)
}

// audit records the statement the registrar ran, the way the portal's catalog
// writes are recorded: same event kind, same fields, so a registration shows
// up in the audit trail beside every other write the platform makes on a
// caller's behalf. Best-effort -- a logging failure never fails the operation.
func (r *Registrar) audit(ctx context.Context, rec auditRecord) {
	if r.deps.Audit == nil {
		return
	}
	source := rec.source
	if source == "" {
		source = "portal"
	}

	ev := audit.NewEvent("table_register")
	ev.UserID = rec.caller.UserID
	ev.UserEmail = rec.caller.Email
	ev.Persona = rec.caller.Persona
	ev.ToolkitKind = "trino"
	ev.ToolkitName = rec.reg.Connection
	ev.Connection = rec.reg.Connection
	ev.Parameters = map[string]any{
		"sql":         strings.Join(rec.ddl, ";\n"),
		"location":    rec.reg.Location,
		"source_kind": rec.reg.SourceKind,
		"source_id":   rec.reg.SourceID,
	}
	// Only once there is one. An attempt refused before a target was resolved
	// has no catalog, schema or table, and QualifiedName renders that as "..",
	// which is a name support would go looking for.
	if rec.reg.Table != "" {
		ev.Parameters["table"] = rec.reg.QualifiedName()
	}
	// A correction rewrote somebody's file on their behalf, which is a write
	// in its own right and is recorded beside the statement that followed it.
	if rec.repair != nil {
		ev.Parameters["repaired"] = rec.repair.Summary()
	}
	ev.Source = source
	ev.Transport = "http"
	ev.EventKind = audit.EventTypeMCPToolCall
	// The one refusal that is not an authorized call. Recording a persona
	// denied its connection as authorized:true would put a lie in the trail
	// the access review reads.
	ev.Authorized = !errors.Is(rec.err, ErrConnectionDenied)
	ev.Success = rec.err == nil
	if rec.err != nil {
		ev.ErrorMessage = rec.err.Error()
	}
	if err := r.deps.Audit.Log(ctx, *ev); err != nil {
		slog.WarnContext(ctx, "table registration audit log failed", logFieldError, logsan.SanitizeForLog(err.Error()),
			logFieldTable, logsan.SanitizeForLog(rec.reg.QualifiedName()))
	}
}

// Statement is a statement run on a registration's table outside a
// registration, by Caller, from Source, and how it ended.
type Statement struct {
	Caller       Caller
	Registration Registration
	DDL          []string
	Source       string
	Err          error
}

// AuditStatement records a statement the way the registrar records its own:
// what a repair of the scratch schema did (#2136).
func (r *Registrar) AuditStatement(ctx context.Context, s Statement) {
	r.audit(ctx, auditRecord{caller: s.Caller, reg: s.Registration, ddl: s.DDL, source: s.Source, err: s.Err})
}

// auditRecord is what one audited registration or unregistration carries: who
// did it, to which registration, with which statements, and how it ended.
type auditRecord struct {
	caller Caller
	reg    Registration
	ddl    []string
	source string
	// repair is what a correction of the file changed, or nil when none was
	// needed.
	repair *RepairReport
	err    error
}
