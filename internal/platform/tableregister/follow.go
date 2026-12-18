package tableregister

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/fileread"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/regrecord"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

// A registration pins a directory, and a revision of a managed resource or a
// version of a portal asset moves the source's head to a new one (#1536). A
// registration made with Follow is moved along: the same DDL a re-registration
// runs, over the new head, under the same registered_by, from the one place
// each kind's head moves. A pinned registration is left where it is and the
// write is told so, which is the half that removes the surprise for a pinned
// table too -- the write that put it behind says it did.

// FollowOutcome is what a write did to one registration over the file; see
// regrecord.
type FollowOutcome = regrecord.FollowOutcome

// Sentences renders every outcome, in order, as the lines a write's result
// carries.
func Sentences(outcomes []FollowOutcome) []string { return regrecord.Sentences(outcomes) }

// followEvent is the audit tool name a follow is recorded under, beside the
// table_register events of the registrations it moves.
const followEvent = "table_follow"

// FollowSource moves every following registration of a source onto the head
// the write just produced, and reports what happened to each registration
// over the file, pinned ones included.
//
// It never fails the write. The file changed; that is the caller's write and
// it succeeded. A follow whose DDL fails leaves the registration where it
// was, records why, and says so in the outcome, so the registration is behind
// the file exactly as a pinned one is, with the reason attached.
//
// version is the revision or version number the write produced, which is what
// the outcome names.
func (r *Registrar) FollowSource(ctx context.Context, src Source, version int) []FollowOutcome {
	return r.followOthers(ctx, src, version, "")
}

// followOthers is FollowSource without one registration: the one a correction
// just registered over the version it wrote, which is current by construction
// and would otherwise be reported as having followed itself.
func (r *Registrar) followOthers(ctx context.Context, src Source, version int, exceptID string) []FollowOutcome {
	if !r.Available() {
		return nil
	}
	regs, err := r.deps.Store.BySource(ctx, src.Kind, src.ID)
	if err != nil {
		slog.WarnContext(ctx, "table registration: could not list the registrations of a revised source",
			"kind", logsan.SanitizeForLog(src.Kind), "source", logsan.SanitizeForLog(src.ID),
			logFieldError, logsan.SanitizeForLog(err.Error()))
		return nil
	}
	var (
		out  []FollowOutcome
		head *followHead
		// movedOn is each connection a follow ran DDL on, with the table
		// that moved: every such connection is checked afterwards for the
		// other tables the DROP may have taken with it (#1546), once,
		// whatever the number of tables moved on it.
		movedOn = map[string]string{}
	)
	// Which registration a correction of a defective new version is made for,
	// settled before the first follow rather than at whichever one meets the
	// defect: the head is read once per write, so the file is corrected once
	// for the version whatever the order the registrations come back in.
	repairFor := repairRegistrant(regs, exceptID)
	for _, reg := range regs {
		if reg.ID == exceptID {
			continue
		}
		o, moved := r.followOne(ctx, reg, src, version, &head, repairFor)
		out = append(out, o)
		if moved {
			if _, seen := movedOn[o.Connection]; !seen {
				movedOn[o.Connection] = o.Table
			}
		}
	}
	movedTo := strconv.Itoa(headVersion(head, version))
	for _, connection := range sortedKeys(movedOn) {
		out = append(out, r.reconcileConnection(ctx, connection, "",
			"the table was removed while "+movedOn[connection]+" was moved to version "+movedTo+".")...)
	}
	return out
}

// repairRegistrant is the registration a correction of a defective new version
// is made for: the oldest following one carrying the repair choice. Nil means
// no registration over this file asked for it to be corrected, and a defective
// version then leaves every table where it was, exactly as it does today.
//
// One registration answers for the whole file, because the correction is a new
// version of the file rather than something each table gets its own copy of.
// Its registrant is who that version is written under, which is the identity a
// follow already acts and is audited under.
//
// Which one is chosen here rather than taken from the order the rows arrived
// in. A person's file must not be rewritten under a different name depending
// on how a query sorted, and the store's own order is newest first -- so
// taking the first row would attribute the correction to whoever registered
// most recently. The oldest is the standing choice: the registration that has
// been asking for this file to be corrected the longest.
func repairRegistrant(regs []Registration, exceptID string) *Registration {
	var oldest *Registration
	for i := range regs {
		reg := &regs[i]
		if reg.ID == exceptID || !reg.Follow || !reg.Repair {
			continue
		}
		if oldest == nil || registeredBefore(*reg, *oldest) {
			oldest = reg
		}
	}
	return oldest
}

// registeredBefore orders two registrations by when they were made, with the
// id breaking a tie so two made in the same instant still resolve the same way
// on every read.
func registeredBefore(a, b Registration) bool {
	if !a.RegisteredAt.Equal(b.RegisteredAt) {
		return a.RegisteredAt.Before(b.RegisteredAt)
	}
	return a.ID < b.ID
}

// headVersion is the version a followed table now reads: the one the write
// produced, or the corrected version saved above it. A head that was never
// read -- no following registration over the file -- decided nothing, so the
// write's own version stands.
func headVersion(head *followHead, version int) int {
	if head == nil {
		return version
	}
	return head.version
}

// sortedKeys orders a set of connection names so a report is stable.
func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// reconcileConnection asks the connection whether every registration on it,
// except one, still holds its table, records the ones that do not, and
// reports each as an outcome (#1546).
//
// It runs after a write that issued DROP TABLE on the connection. Trino's
// file metastore deletes a table by listing its metadata directory, and an
// object store whose prefix listing does not stop at a directory boundary
// answers that listing with a name-prefix sibling's files too, so dropping
// `x` can take `x_pinned` with it. The write that did it is the one place
// that can say so; a registration already recorded missing is not recorded
// again, and a lookup that fails is logged rather than reported, since a
// connection that cannot answer has not said the table is gone.
func (r *Registrar) reconcileConnection(ctx context.Context, connection, exceptID, reason string) []FollowOutcome {
	var out []FollowOutcome
	for offset := 0; ; offset += MaxListLimit {
		page, total, err := r.deps.Store.List(ctx, Filter{Connections: []string{connection}, Limit: MaxListLimit, Offset: offset})
		if err != nil {
			slog.WarnContext(ctx, "table registration: could not list a connection's registrations after a drop",
				"connection", logsan.SanitizeForLog(connection), logFieldError, logsan.SanitizeForLog(err.Error()))
			return nil
		}
		for _, reg := range page {
			if o, missing := r.reconcileOne(ctx, reg, exceptID, reason); missing {
				out = append(out, o)
			}
		}
		if offset+len(page) >= total || len(page) == 0 {
			return out
		}
	}
}

// reconcileOne checks one registration and records it when its table is
// gone. It reports false for a registration that is fine, excepted, already
// recorded missing, or whose lookup failed.
func (r *Registrar) reconcileOne(ctx context.Context, reg Registration, exceptID, reason string) (FollowOutcome, bool) {
	if reg.ID == exceptID || strings.HasPrefix(reg.FollowError, missingPrefix) || !reg.Created() {
		return FollowOutcome{}, false
	}
	exists, err := r.deps.Trino.TableExists(ctx, reg.Connection, reg.Catalog, reg.Schema, reg.Table)
	if err != nil {
		slog.WarnContext(ctx, "table registration: could not check whether a table still exists after a drop",
			logFieldTable, logsan.SanitizeForLog(reg.QualifiedName()), logFieldError, logsan.SanitizeForLog(err.Error()))
		return FollowOutcome{}, false
	}
	if exists {
		return FollowOutcome{}, false
	}
	recorded := missingPrefix + reason
	if err := r.deps.Store.RecordFollowFailure(ctx, reg.ID, recorded); err != nil {
		slog.WarnContext(ctx, "table registration: could not record that a table no longer exists",
			logFieldTable, logsan.SanitizeForLog(reg.QualifiedName()), logFieldError, logsan.SanitizeForLog(err.Error()))
	}
	return FollowOutcome{
		RegistrationID: reg.ID, Table: reg.QualifiedName(), Connection: reg.Connection,
		Missing: true, Reason: reason,
	}, true
}

// missingPrefix opens the follow_error a registration whose table is gone
// carries, so the listing's reader and a later check both recognize it.
const missingPrefix = "The table no longer exists: "

// followHead is what the source's new head decides for every registration
// over it, read once per write rather than once per registration.
type followHead struct {
	location string
	format   string
	columns  []Column
	// keepColumns means the head declares no columns of its own: a JSON-lines
	// version holding no records names none, and a table keeps the columns it
	// had rather than failing to follow a day with nothing in it (#1820).
	keepColumns bool
	// version is what a followed table now reads: the version the write
	// produced, or the corrected version saved above it.
	version int
	// repair is what a correction of the new version changed, and is nil when
	// nothing was corrected.
	repair *RepairReport
	err    error
	// convert means the new version is converted to Parquet rather than read
	// in place (#3147, #3173); each registration converts it into its own
	// file, read as that registration reads the file. src is where the
	// version sits, and convertedKey what a conversion wrote.
	convert      bool
	src          Source
	convertedKey string
	// size is the stored version's size, and shape and pending say a
	// registration's conversion of it is still to run: it runs apart from
	// the write, and the table reads the version before until it is done.
	size    int64
	shape   fileread.Shape
	pending bool
	rows    int64
	// record is a CSV version's first record, which a registration made
	// with no header line or with named columns declares its columns from
	// (#3146).
	record []string
	// columnsErr is why a CSV version's header declares no columns, which
	// fails only a registration that reads its header.
	columnsErr error
}

// followOne moves one registration, or explains why it stays.
func (r *Registrar) followOne(
	ctx context.Context, reg Registration, src Source, version int, head **followHead, repairFor *Registration,
) (FollowOutcome, bool) {
	outcome := regrecord.OutcomeOf(reg, version)
	if !reg.Follow {
		return r.pinned(ctx, reg, src, outcome), false
	}
	if *head == nil {
		*head = r.readHead(ctx, src, version, repairFor)
	}
	// The correction is reported on the registration it was made for: one
	// sentence about the file, rather than the same sentence once per table
	// over it, and on the registration that asked for the file to be
	// corrected rather than on whichever follow read the head first (#1583).
	// The head is read by the first following registration in store order,
	// which is the newest one over the file whether or not it carries the
	// choice.
	if repairFor != nil && reg.ID == repairFor.ID {
		outcome.Repaired = (*head).repair.Summary()
	}
	outcome.Version = (*head).version
	if (*head).err != nil {
		return r.followFailed(ctx, reg, outcome, (*head).err), false
	}
	target, err := shapeTarget(reg, **head)
	if err != nil {
		return r.followFailed(ctx, reg, outcome, err), false
	}
	if target.pending {
		return r.startFollow(ctx, reg, target, outcome), false
	}
	if target.keepColumns {
		target.columns = reg.Columns
	}
	if reg.AllVarchar && target.format == FormatJSONLines {
		columns, err := tablecsv.VarcharColumns(target.columns)
		if err != nil {
			return r.followFailed(ctx, reg, outcome, refusedf("%s", err.Error())), false
		}
		target.columns = columns
	}
	outcome.ColumnsChanged = !sameColumns(reg.Columns, target.columns)
	outcome.ColumnChanges = tablecsv.ColumnChanges(reg.Columns, target.columns)
	if reg.Location == target.location && !outcome.ColumnsChanged && reg.FormatOrDefault() == target.format {
		return r.alreadyThere(ctx, reg, outcome), false
	}
	return r.moveTable(ctx, reg, target, outcome)
}

// pinned answers a registration made without follow. It stays on its
// directory, and Trino reads every file in that directory (#1851). A version
// written to a directory of its own leaves the table behind it. A head written
// at the table's directory as its only file was replaced in place, and the
// table reads it. A directory holding more than one file Trino reads -- a
// script's outputs before #1851 put every version of an output into one --
// makes the table read them all: it is left there, since moving files a report
// reads is worse than the defect, and the write says so rather than calling it
// pinned to one version or followed. The directory is listed only when the
// head is at or beneath it, the one shape in which a version can have put a
// file there; a listing that fails is logged and the directory alone decides.
func (r *Registrar) pinned(ctx context.Context, reg Registration, src Source, outcome FollowOutcome) FollowOutcome {
	outcome.Pinned = true
	regDir, inBucket := strings.CutPrefix(reg.Location, LocationURI(src.Bucket, ""))
	headDir := DirectoryOf(src.HeadKey)
	if !inBucket || regDir == "" || headDir == "" || !strings.HasPrefix(headDir, regDir) {
		return outcome
	}
	sameDir := headDir == regDir
	files, err := r.filesTrinoReads(ctx, src, regDir)
	if err != nil {
		slog.WarnContext(ctx, "table registration: could not list the directory a pinned table reads",
			logFieldTable, logsan.SanitizeForLog(reg.QualifiedName()), logFieldError, logsan.SanitizeForLog(err.Error()))
		outcome.Followed, outcome.Pinned = sameDir, !sameDir
		return outcome
	}
	switch {
	case files > 1 && sameDir:
		outcome.Reason = "this version was written into the directory it reads, beside the version it was " +
			"registered over, and it reads every file there."
	case files > 1:
		outcome.Reason = "earlier versions of this file were written into the directory it reads, beside the " +
			"version it was registered over, and it reads every file there."
	case sameDir:
		outcome.Followed, outcome.Pinned = true, false
	}
	return outcome
}

// filesTrinoReads counts the files directly in a directory that a table over
// it reads: every object but the names Hive skips. A listing too long to check
// counts as more than one, which is all a caller asks of it.
func (r *Registrar) filesTrinoReads(ctx context.Context, src Source, dir string) (int, error) {
	objects := r.objectsFor(src.Kind)
	if objects == nil {
		return 0, ErrUnavailable
	}
	entries, truncated, err := objects.ListDirectory(ctx, src.Bucket, dir)
	if err != nil {
		return 0, fmt.Errorf("listing %s: %w", dir, err)
	}
	n := 0
	for _, e := range entries {
		if !hiddenToHive(fileNameOf(e.Key)) {
			n++
		}
	}
	if truncated {
		n = max(n, 2)
	}
	return n, nil
}

// readHead reads what the new head decides: the directory the table has to
// point at, the columns its header declares, and the version the tables move
// onto.
//
// It is the registration's own description of a file, with one difference:
// what it does about a defect a reader cannot see past is decided by what the
// registrations over the file asked for rather than by the caller of the
// write. See repairHead.
//
// A correction survives a later failure. The file has a new version whatever
// the directory listing or the header row then says about it, and a head that
// dropped the correction on its way out would leave the person whose file
// changed with a reason and no mention of the change.
func (r *Registrar) readHead(ctx context.Context, src Source, version int, repairFor *Registration) *followHead {
	c, err := r.contentFor(ctx, src, fileread.Shape{})
	if err != nil {
		return &followHead{version: version, err: err}
	}
	head := &followHead{version: version, format: c.format, src: src}
	if c.convert {
		head.convert, head.size = true, c.size
		return head
	}
	if c.format == FormatCSV {
		c.body, head.repair, err = r.repairHead(ctx, &src, c.body, repairFor)
		if head.repair != nil {
			head.version = head.repair.Version
		}
		if err != nil {
			head.err = err
			return head
		}
	}
	head.src = src
	if head.location, err = r.locationFor(ctx, src); err != nil {
		head.err = err
		return head
	}
	if c.format == FormatCSV {
		head.record, _ = fileread.FirstRecord(c.body)
	}
	if c.format == FormatJSONLines && len(bytes.TrimSpace(tablecsv.TrimBOM(c.body))) == 0 {
		head.keepColumns = true
		return head
	}
	// A CSV's header is what most registrations declare their columns from,
	// and not one made with no header line or named columns, so a header the
	// version cannot give fails only the registrations that read it.
	head.columns, _, err = c.columnsOf(fileread.Shape{HeaderAsked: true})
	if c.format == FormatCSV {
		head.columnsErr = err
	} else {
		head.err = err
	}
	return head
}

// repairHead answers a new version of a file that cannot be read as a table
// the way it was written, and returns the bytes the head is described from.
//
// With no registration carrying the repair choice the answer is the refusal a
// registration gives, which leaves every table over the file where it was with
// the reason recorded on it: nobody asked for this file to be rewritten, and a
// follow that corrected it anyway would rewrite a person's file on the back of
// a write about something else.
//
// With one, that is exactly what was asked for at registration and #1577 is
// that it stopped happening the day after. A corrected copy is saved as the
// file's next version, through the same reviser a register-with-repair
// corrects through, under the registrant rather than whoever made the write:
// the defective version stays below it and is revertible, the change summary
// says what changed, and src moves onto the corrected version so the tables
// are pointed at it.
//
// An uncorrectable defect is refused whichever was asked for, and no version
// is written. Bytes in an encoding the platform does not convert are read
// wrongly by the correction too, and records that do not match the header are
// what the correction refuses in turn (#1449).
func (r *Registrar) repairHead(
	ctx context.Context, src *Source, body []byte, reg *Registration,
) ([]byte, *RepairReport, error) {
	defect := tablecsv.Inspect(body)
	if defect == nil {
		return body, nil, nil
	}
	if !defect.Correctable() {
		return nil, nil, refusedf("%s %s", defect.Reason(), defect.Remedy())
	}
	if reg == nil {
		return nil, nil, refusedf(
			"%s Register it again asking for the file to be corrected, and the corrected version is registered.",
			defect.Reason())
	}
	if r.deps.Revisers[src.Kind] == nil {
		return nil, nil, noReviserf(defect, src.Kind)
	}
	return r.saveCorrected(ctx, src, registrantCaller(*reg), body)
}

// registrantCaller is who a follow acts as: the person whose registration is
// being moved, named by the address the registration records.
//
// It is the identity the follow's own audit event is written under, and it is
// deliberately no more than an address. A registration keeps who made it, not
// a session, so a correction a follow saves is attributed to them and nothing
// else about them is borrowed. The version's author is therefore the
// registrant while what PRODUCED it stays whatever the triggering write was
// produced by (#1569) -- two questions with two answers, and this one carries
// no subject to answer the other with.
func registrantCaller(reg Registration) Caller {
	return Caller{Email: reg.RegisteredBy}
}

// alreadyThere answers a following registration that already reads the new
// head with nothing to move. A failure recorded by an earlier follow is
// cleared, because the registration is where the file is.
func (r *Registrar) alreadyThere(ctx context.Context, reg Registration, outcome FollowOutcome) FollowOutcome {
	if reg.FollowError != "" {
		if err := r.deps.Store.Relocate(ctx, reg.ID, reg); err != nil {
			return r.followFailed(ctx, reg, outcome, fmt.Errorf("updating the registration: %w", err))
		}
	}
	outcome.Followed = true
	return outcome
}

// moveTable runs the DDL that points the table at the new head and records
// where it now reads. The second result says whether the DDL ran to
// completion, which is what decides whether the connection is checked for
// tables the DROP took with it.
//
// The DDL is a replacement's: DROP, then CREATE at the new location with the
// new columns. A CREATE that fails after the DROP ran has taken the table
// away, and a registration "left where it was" would then name a table that
// is not there, so the table is put back at its old location before the
// failure is reported. A DROP that fails changed nothing.
func (r *Registrar) moveTable(
	ctx context.Context, reg Registration, target followHead, outcome FollowOutcome,
) (FollowOutcome, bool) {
	moved := reg
	moved.Location, moved.Columns, moved.Format = target.location, target.columns, target.format
	moved.ConvertedKey, moved.Rows = target.convertedKey, target.rows
	ddl := BuildDDL(moved, true)
	ran, execErr := r.runDDL(ctx, reg.Connection, ddl)
	r.auditFollow(ctx, followRecord{from: reg, to: moved, ddl: ran, version: outcome.Version, err: execErr})
	if execErr != nil {
		r.restoreDroppedTable(ctx, reg, ran, execErr)
		r.dropNewConversion(ctx, reg, moved)
		return r.followFailed(ctx, reg, outcome, execErr), false
	}
	if err := r.deps.Store.Relocate(ctx, reg.ID, moved); err != nil {
		if r.superseded(ctx, err, moved) {
			r.dropNewConversion(ctx, reg, moved)
			outcome.Followed = true
			return outcome, true
		}
		return r.followFailed(ctx, reg, outcome,
			fmt.Errorf("the table was moved but its record could not be updated: %w", err)), false
	}
	// The file the table read before is read by nothing now.
	if reg.ConvertedKey != moved.ConvertedKey {
		r.removeConverted(ctx, reg.SourceKind, reg.Location, reg.ConvertedKey)
	}
	outcome.Followed = true
	return outcome, true
}

// restoreDroppedTable puts a table back at its old location when the CREATE at
// the new one failed after the DROP had run. A restore that fails too is
// logged and audited: the registration then names a table that is gone, and
// the failure the outcome carries tells the caller to register again, which
// rebuilds it.
func (r *Registrar) restoreDroppedTable(ctx context.Context, reg Registration, ran []string, cause error) {
	if !slices.Contains(ran, DropTableStatement(reg)) {
		return
	}
	ctx, cancel := cleanupContext(ctx)
	defer cancel()
	stmt := createTableStatement(reg)
	execErr := r.deps.Trino.Exec(ctx, reg.Connection, stmt)
	r.auditFollow(ctx, followRecord{from: reg, to: reg, ddl: []string{stmt}, err: errors.Join(cause, execErr)})
	if execErr != nil {
		slog.WarnContext(ctx, "table registration: a follow dropped the table and could not put it back",
			logFieldTable, logsan.SanitizeForLog(reg.QualifiedName()),
			logFieldError, logsan.SanitizeForLog(execErr.Error()))
	}
}

// followFailed records why a registration was not moved, on the registration
// and in the log, and reports it.
func (r *Registrar) followFailed(
	ctx context.Context, reg Registration, outcome FollowOutcome, cause error,
) FollowOutcome {
	outcome.Reason = cause.Error()
	slog.WarnContext(ctx, "table registration: a following registration could not be moved",
		logFieldTable, logsan.SanitizeForLog(reg.QualifiedName()),
		logFieldError, logsan.SanitizeForLog(cause.Error()))
	if err := r.deps.Store.RecordFollowFailure(ctx, reg.ID, outcome.Reason); err != nil {
		slog.WarnContext(ctx, "table registration: the follow failure could not be recorded",
			"registration", logsan.SanitizeForLog(reg.ID), logFieldError, logsan.SanitizeForLog(err.Error()))
	}
	return outcome
}

// sameColumns reports whether two column lists declare the same table. What a
// file stores a column as before it is converted is not part of that.
func sameColumns(a, b []Column) bool {
	return slices.EqualFunc(a, b, func(x, y Column) bool { return x.Name == y.Name && x.Type == y.Type })
}

// followRecord is one audited follow: the registration as it was, as it is
// after the move, the statements that ran, the version it followed to, and how
// it ended.
type followRecord struct {
	from, to Registration
	ddl      []string
	version  int
	err      error
}

// auditFollow records a follow the way a registration is recorded, under the
// registrant rather than the caller of the write: the follow is the
// registration's own behavior, and the person who asked for it is the one
// whose table moved. A changed header is recorded with the columns before and
// after, which is the one thing about a follow the DDL alone does not say
// plainly.
func (r *Registrar) auditFollow(ctx context.Context, rec followRecord) {
	if r.deps.Audit == nil {
		return
	}
	ev := audit.NewEvent(followEvent)
	ev.UserEmail = rec.from.RegisteredBy
	ev.ToolkitKind = "trino"
	ev.ToolkitName = rec.from.Connection
	ev.Connection = rec.from.Connection
	ev.Parameters = map[string]any{
		"sql":              strings.Join(rec.ddl, ";\n"),
		"table":            rec.from.QualifiedName(),
		"location":         rec.to.Location,
		"source_kind":      rec.from.SourceKind,
		"source_id":        rec.from.SourceID,
		"followed_version": rec.version,
	}
	if !sameColumns(rec.from.Columns, rec.to.Columns) {
		ev.Parameters["columns_before"] = tablecsv.ColumnNames(rec.from.Columns)
		ev.Parameters["columns_after"] = tablecsv.ColumnNames(rec.to.Columns)
	}
	ev.Source = "follow"
	ev.Transport = "http"
	ev.EventKind = audit.EventTypeMCPToolCall
	ev.Authorized = true
	ev.Success = rec.err == nil
	if rec.err != nil {
		ev.ErrorMessage = rec.err.Error()
	}
	if err := r.deps.Audit.Log(ctx, *ev); err != nil {
		slog.WarnContext(ctx, "table follow audit log failed", logFieldError, logsan.SanitizeForLog(err.Error()),
			logFieldTable, logsan.SanitizeForLog(rec.from.QualifiedName()))
	}
}

// shapeTarget is the head as one registration reads it (#3146, #3147): a CSV
// it reads with no header line or named columns declares those columns, and a
// version that is converted -- or that this registration's typed columns need
// converted -- is converted into the registration's own file.
func shapeTarget(reg Registration, target followHead) (followHead, error) {
	if target.format != FormatCSV {
		if target.convert {
			return convertTarget(reg, fileread.Shape{}, target)
		}
		return target, nil
	}
	shape := fileread.Recorded(reg.Headerless, reg.ColumnsGiven, reg.Columns)
	if target.convert || shape.Typed() {
		return convertTarget(reg, shape, target)
	}
	if !shape.Headerless && len(shape.Given) == 0 {
		return target, target.columnsErr
	}
	cols, err := csvColumns(shape, target.record)
	if err != nil {
		return target, err
	}
	target.columns = cols
	return target, nil
}

// convertTarget is the head converted for one registration: the conversion is
// still to run unless the registration already reads that version's.
func convertTarget(reg Registration, shape fileread.Shape, target followHead) (followHead, error) {
	key := fileread.KeyFor(target.src.HeadKey, reg.ID)
	location := LocationURI(target.src.Bucket, DirectoryOf(key))
	target.format, target.location, target.convertedKey = FormatParquet, location, key
	if reg.Location == location {
		target.columns = reg.Columns
		return target, nil
	}
	target.shape, target.pending = shape, true
	return target, nil
}

// dropNewConversion removes the file a failed follow converted, which no table
// reads.
func (r *Registrar) dropNewConversion(ctx context.Context, reg, moved Registration) {
	if moved.ConvertedKey != "" && moved.ConvertedKey != reg.ConvertedKey {
		r.removeConverted(ctx, reg.SourceKind, moved.Location, moved.ConvertedKey)
	}
}
