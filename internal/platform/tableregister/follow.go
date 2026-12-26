package tableregister

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/fileread"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/regrecord"

	"github.com/txn2/mcp-data-platform/internal/logsan"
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
		out []FollowOutcome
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
	to := followTo{src: src, version: version, repairFor: regrecord.RepairRegistrant(regs, exceptID)}
	for _, reg := range regs {
		if reg.ID == exceptID {
			continue
		}
		o, moved := r.followOne(ctx, reg, &to)
		out = append(out, o)
		if moved {
			if _, seen := movedOn[o.Connection]; !seen {
				movedOn[o.Connection] = o.Table
			}
		}
	}
	movedTo := strconv.Itoa(headVersion(to.head, version))
	for _, connection := range slices.Sorted(maps.Keys(movedOn)) {
		out = append(out, r.reconcileConnection(ctx, connection, "",
			"the table was removed while "+movedOn[connection]+" was moved to version "+movedTo+".")...)
	}
	return out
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
	// as is the registration a person changed the shape of, which the moved
	// table is made as; actor is that person, and copyAs names a converted
	// file of its own, since the table reads the one before until it is done
	// (#3432). All are empty on a follow.
	as     *Registration
	actor  Caller
	copyAs string
	// columnsErr is why a CSV version's header declares no columns, which
	// fails only a registration that reads its header.
	columnsErr error
}

// followTo is the write that the registrations over a source follow: the
// version it made, its head once it was read, and the registration that a
// correction of it is made for.
type followTo struct {
	src       Source
	version   int
	head      *followHead
	repairFor *Registration
}

// followOne moves one registration, or explains why it stays. One that
// somebody changed meanwhile follows as they left it.
func (r *Registrar) followOne(ctx context.Context, reg Registration, to *followTo) (FollowOutcome, bool) {
	outcome, moved := r.tryFollow(ctx, reg, to)
	if !outcome.Changed {
		return outcome, moved
	}
	now, err := r.deps.Store.Get(ctx, reg.ID)
	if err != nil || now.Revision == reg.Revision {
		return outcome, false
	}
	return r.followOne(ctx, *now, to)
}

func (r *Registrar) tryFollow(ctx context.Context, reg Registration, to *followTo) (FollowOutcome, bool) {
	reg.Token = "" // the move is over the revision, whatever conversion runs
	outcome := regrecord.OutcomeOf(reg, to.version)
	if !reg.Follow {
		return r.pinned(ctx, reg, to.src, outcome), false
	}
	if to.head == nil {
		to.head = r.readHead(ctx, to.src, to.version, to.repairFor)
	}
	// The correction is reported on the registration it was made for: one
	// sentence about the file, rather than the same sentence once per table
	// over it, and on the registration that asked for the file to be
	// corrected rather than on whichever follow read the head first (#1583).
	// The head is read by the first following registration in store order,
	// which is the newest one over the file whether or not it carries the
	// choice.
	if to.repairFor != nil && reg.ID == to.repairFor.ID {
		outcome.Repaired = to.head.repair.Summary()
	}
	outcome.Version = to.head.version
	if to.head.err != nil {
		return r.followFailed(ctx, reg, outcome, to.head.err), false
	}
	target, err := targetOf(reg, *to.head)
	if err != nil {
		return r.followFailed(ctx, reg, outcome, err), false
	}
	if target.pending {
		return r.startFollow(ctx, reg, target, outcome), false
	}
	outcome.ColumnsChanged = !regrecord.SameColumns(reg.Columns, target.columns)
	outcome.ColumnChanges = tablecsv.ColumnChanges(reg.Columns, target.columns)
	if !outcome.ColumnsChanged && target.readBy(reg) {
		return r.alreadyThere(ctx, reg, outcome), false
	}
	return r.moveTable(ctx, reg, target, outcome)
}

// readBy reports whether the table of reg points at the head's file already.
func (h followHead) readBy(reg Registration) bool {
	return reg.Location == h.location && reg.FormatOrDefault() == h.format
}

// targetOf is the head as one registration reads it, with the columns its
// table declares when no conversion has to run first.
func targetOf(reg Registration, head followHead) (followHead, error) {
	target, err := shapeTarget(reg, head)
	if err != nil || target.pending {
		return target, err
	}
	if target.keepColumns {
		target.columns = reg.Columns
	}
	if !reg.AllVarchar || target.format != FormatJSONLines {
		return target, nil
	}
	if target.columns, err = tablecsv.VarcharColumns(target.columns); err != nil {
		return target, refusedf("%s", err.Error())
	}
	return target, nil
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
		if c.body, head.err = r.correctHead(ctx, head, c.body, repairFor); head.err != nil {
			return head
		}
	}
	src = head.src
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

// correctHead moves head onto the corrected version of a CSV when one was
// written, and returns the bytes it is described from.
func (r *Registrar) correctHead(ctx context.Context, head *followHead, body []byte, repairFor *Registration) ([]byte, error) {
	src := head.src
	body, repair, err := r.repairHead(ctx, &src, body, repairFor)
	if head.repair = repair; repair != nil {
		head.version = repair.Version
	}
	if err != nil {
		return nil, err
	}
	head.src = src
	return body, nil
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
		return nil, nil, needsRepairf("%s "+RepairOffer, defect.Reason())
	}
	if r.deps.Revisers[src.Kind] == nil {
		return nil, nil, noReviserf(defect, src.Kind)
	}
	return r.saveCorrected(ctx, src, registrantCaller(*reg), body)
}

// RepairOffer ends the reason of a table that could not follow its file while a
// corrected version of the file would let it.
const RepairOffer = "Register it again asking for the file to be corrected, and the corrected version is registered."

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
	if err := r.remakeTable(ctx, reg, target, outcome.Version); err != nil {
		return r.followFailed(ctx, reg, outcome, err), false
	}
	outcome.Followed = true
	return outcome, true
}

// remakeTable is the move of moveTable, by itself: nil once the table and its
// record read the target, or once a later conversion took this one's place.
func (r *Registrar) remakeTable(ctx context.Context, reg Registration, target followHead, version int) error {
	moved := reg
	if target.as != nil {
		moved = *target.as
		moved.Token = reg.Token
	}
	moved.Location, moved.Columns, moved.Format = target.location, target.columns, target.format
	moved.ConvertedKey, moved.Rows, moved.ChangedBy = target.convertedKey, target.rows, target.actor.Email
	ran, execErr := r.runDDL(ctx, reg.Connection, regrecord.BuildDDL(moved, true))
	r.auditFollow(ctx, regrecord.Move{
		From: reg, To: moved, DDL: ran, Version: version, Err: execErr, Actor: actorOf(target.actor),
	})
	if execErr != nil {
		r.restoreDroppedTable(ctx, reg, ran, execErr)
		r.dropNewConversion(ctx, reg, moved)
		return execErr
	}
	if err := r.deps.Store.Relocate(ctx, reg.ID, moved); err != nil {
		return r.unmoved(ctx, reg, moved, err)
	}
	// The file the table read before is read by nothing now.
	if reg.ConvertedKey != moved.ConvertedKey {
		r.removeConverted(ctx, reg.SourceKind, reg.Location, reg.ConvertedKey)
	}
	return nil
}

// unmoved settles a table whose record would not take the move. One that
// another change took first goes back to what the record says now, and that is
// no failure of a conversion a later one replaced.
func (r *Registrar) unmoved(ctx context.Context, reg, moved Registration, err error) error {
	if !regrecord.Changed(err) && !errors.Is(err, ErrNotFound) {
		return fmt.Errorf("the table was moved but its record could not be updated: %w", err)
	}
	r.putBack(ctx, moved)
	r.dropNewConversion(ctx, reg, moved)
	if moved.Token != "" {
		return nil
	}
	return err
}

// restoreDroppedTable puts a table back at its old location when the CREATE at
// the new one failed after the DROP had run. A restore that fails too is
// logged and audited: the registration then names a table that is gone, and
// the failure the outcome carries tells the caller to register again, which
// rebuilds it.
func (r *Registrar) restoreDroppedTable(ctx context.Context, reg Registration, ran []string, cause error) {
	if !slices.Contains(ran, regrecord.DropDDL(reg)) || !reg.Created() {
		return
	}
	ctx, cancel := cleanupContext(ctx)
	defer cancel()
	stmt := regrecord.CreateDDL(reg)
	execErr := r.deps.Trino.Exec(ctx, reg.Connection, stmt)
	r.auditFollow(ctx, regrecord.Move{From: reg, To: reg, DDL: []string{stmt}, Err: errors.Join(cause, execErr)})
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
	if outcome.Changed = regrecord.Changed(cause); outcome.Changed {
		return outcome // what it says now is not about this move
	}
	slog.WarnContext(ctx, "table registration: a following registration could not be moved",
		logFieldTable, logsan.SanitizeForLog(reg.QualifiedName()),
		logFieldError, logsan.SanitizeForLog(cause.Error()))
	if err := r.deps.Store.RecordFollowFailure(ctx, reg.ID, outcome.Reason); err != nil {
		slog.WarnContext(ctx, "table registration: the follow failure could not be recorded",
			"registration", logsan.SanitizeForLog(reg.ID), logFieldError, logsan.SanitizeForLog(err.Error()))
	}
	return outcome
}

// auditFollow records a follow, or the table a person made again.
func (r *Registrar) auditFollow(ctx context.Context, m regrecord.Move) {
	r.log(ctx, regrecord.MoveEvent(m), m.From)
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
	key := fileread.KeyFor(target.src.HeadKey, cmp.Or(target.copyAs, reg.ID))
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
