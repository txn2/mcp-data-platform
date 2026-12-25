package tableregister

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/fileread"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/regrecord"
)

// Change is what a person asks of a table that exists (#3430, #3432); nil
// keeps what the table has. Follow moves it to each new version, and Repair
// corrects a version that cannot be read, this one first. Header and Columns
// change how a CSV is read. It is recorded with the table, in one write, and
// so not at all when the table cannot be made.
type Change struct {
	Follow, Repair, Header *bool
	Columns                []Column
}

// Remake makes a table again from the newest version of its file, under the
// name, the id and the maker it has. Until the new table is ready the one
// before serves, and a failure leaves it so. src is the file as the caller may
// change it.
func (r *Registrar) Remake(ctx context.Context, caller Caller, id string, src Source, ch Change) (*Result, error) {
	if !r.Available() {
		return nil, ErrUnavailable
	}
	reg, err := r.mayChange(ctx, caller, id, "change")
	if err != nil {
		return nil, err
	}
	as, err := ch.of(*reg)
	if err != nil {
		return nil, err
	}
	var repairFor *Registration
	if as.Repair {
		// A corrected version is written under the person who asked for it.
		by := as
		by.RegisteredBy = caller.Email
		repairFor = &by
	}
	head := r.readHead(ctx, src, 0, repairFor)
	if err := r.remakeFrom(ctx, *reg, as, head, caller); err != nil {
		return nil, repairedFailure(head.repair, err)
	}
	if head.repair != nil {
		head.repair.Followed = r.followOthers(ctx, head.src, head.version, id)
	}
	now, err := r.deps.Store.Get(ctx, id)
	if err != nil {
		return nil, failedf("reading the table that was made", err)
	}
	return &Result{Registration: *now, Source: head.src, Correction: head.repair}, nil
}

// of is the registration as the change asks for it. A table that was all text
// from before columns had types gets the types of its file.
func (ch Change) of(reg Registration) (Registration, error) {
	if !reg.Created() {
		reg.Columns = reg.Asked
	}
	if reg.ColumnsGiven && len(reg.Columns) == 0 && ch.Columns == nil {
		return reg, refusedf("the names and types of the columns were not kept; set them again")
	}
	reg.AllVarchar = false
	if ch.Follow != nil {
		reg.Follow = *ch.Follow
	}
	if ch.Repair != nil {
		reg.Repair = *ch.Repair
	}
	if ch.Header != nil {
		reg.Headerless = !*ch.Header
	}
	if ch.Columns != nil {
		cols, err := fileread.CheckColumns(ch.Columns)
		if err != nil {
			return reg, csvRefusal(err)
		}
		reg.Columns, reg.ColumnsGiven = cols, len(cols) > 0
	}
	return reg, nil
}

// remakeFrom makes the table again as `as` over the head of its file, at once
// or, when the file is converted for it, by the conversion it starts.
func (r *Registrar) remakeFrom(ctx context.Context, reg, as Registration, head *followHead, caller Caller) error {
	if head.err != nil {
		return head.err
	}
	shape := fileread.Recorded(as.Headerless, as.ColumnsGiven, as.Columns)
	if fileread.FormatOf(head.src.ContentType, head.src.HeadKey) != FormatCSV {
		as.Headerless, as.ColumnsGiven, shape = false, false, fileread.Shape{}
	}
	var err error
	if head.copyAs, err = r.newID(); err != nil {
		return err
	}
	head.as, head.actor = &as, caller
	reg.Token = "" // the change is over the revision, whatever conversion runs
	target, err := shapeTarget(as, *head)
	if err != nil {
		return err
	}
	if !target.pending {
		if target.keepColumns {
			target.columns = reg.Columns
		}
		return r.remakeNow(ctx, reg, target)
	}
	if shape.Typed() {
		err := fileread.CheckValues(ctx, r.objectsFor(head.src.Kind), head.src.Bucket, head.src.HeadKey, shape)
		if err != nil {
			return readRefusal(err)
		}
	}
	return r.startConversion(ctx, reg, target, regrecord.OutcomeOf(reg, head.version))
}

// remakeNow points the table at the target and checks the other tables of its
// connection, which a DROP may have taken with it (#1546).
func (r *Registrar) remakeNow(ctx context.Context, reg Registration, target followHead) error {
	if err := r.remakeTable(ctx, reg, target, target.version); err != nil {
		r.followFailed(ctx, reg, regrecord.OutcomeOf(reg, target.version), err)
		return err
	}
	r.reconcileConnection(ctx, reg.Connection, reg.ID, "the table was removed while "+reg.QualifiedName()+" was made again.")
	return nil
}

// SetFollow records whether the table moves to each new version of its file,
// without making it again.
func (r *Registrar) SetFollow(ctx context.Context, caller Caller, id string, c FollowChoice) error {
	if !r.Available() {
		return ErrUnavailable
	}
	reg, err := r.mayChange(ctx, caller, id, "change")
	if err != nil {
		return err
	}
	c.By, c.Revision = caller.Email, reg.Revision
	if err := r.deps.Store.SetFollow(ctx, id, c); err != nil {
		return failedf("recording what the table does when its file changes", err)
	}
	return nil
}
