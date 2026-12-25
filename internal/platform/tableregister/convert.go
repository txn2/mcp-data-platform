package tableregister

import (
	"cmp"
	"context"
	"errors"
	"log/slog"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/convjob"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/fileread"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/regrecord"
)

// DefaultMaxConvertBytes bounds the file a conversion to Parquet reads,
// decompressed, when the deployment sets no bound: the upload default (#3147).
const DefaultMaxConvertBytes = 1 << 30

// needsConversion reports whether a CSV is converted rather than read in
// place: compressed, over the bound read whole, or with typed columns.
func (r *Registrar) needsConversion(src Source, size int64, shape fileread.Shape) bool {
	return tablecsv.IsGzipName(src.HeadKey) || size > r.deps.MaxBytes || shape.Typed()
}

// csvColumns is fileread.Columns with its refusals made the registrar's.
func csvColumns(shape fileread.Shape, record []string) ([]Column, error) {
	cols, err := fileread.Columns(shape, record)
	return cols, csvRefusal(err)
}

// csvRefusal makes a fileread refusal a registration refusal; any other error
// is returned as it came.
func csvRefusal(err error) error {
	if refusal, ok := errors.AsType[*fileread.RefusalError](err); ok {
		return &refused{refusal: refusal}
	}
	return err
}

// refused is a refusal of the file or of how it was asked to be read.
type refused struct{ refusal *fileread.RefusalError }

func (e *refused) Error() string { return e.refusal.Error() }

// Is makes a refusal ErrRefused to its callers.
func (*refused) Is(target error) bool { return target == ErrRefused }
func (e *refused) Unwrap() error      { return e.refusal }

// PlaceOf is the line and the column of the value a refusal is about, zero and
// empty for any other error (#3432).
func PlaceOf(err error) (line int, column string) {
	if refusal, ok := errors.AsType[*fileread.RefusalError](err); ok {
		return refusal.Line, refusal.Column
	}
	return 0, ""
}

// readRefusal makes a fileread refusal a registration refusal, and a read the
// store failed the platform's failure.
func readRefusal(err error) error {
	if failed, ok := errors.AsType[*fileread.ReadError](err); ok {
		return failedf("reading the file", failed.Err)
	}
	return csvRefusal(err)
}

// cannotConvert refuses a conversion on a store that cannot write its file.
func cannotConvert(format string) error {
	if format == FormatParquet {
		return refusedf("the file stores unsigned 32- or 64-bit integers, which the query engine reads back " +
			"wrongly, and this deployment cannot write a converted copy; store them as signed integers")
	}
	return refusedf("this deployment cannot convert a large or compressed CSV to a table; " +
		"upload it as Parquet, or as a CSV under the size a registration reads")
}

// head reads a CSV source's first record.
func (r *Registrar) head(ctx context.Context, src Source) ([]string, error) {
	record, err := fileread.Head(ctx, r.objectsFor(src.Kind), src.Bucket, src.HeadKey)
	if err = csvRefusal(err); err == nil || errors.Is(err, ErrRefused) || errors.Is(err, ErrEmptyHeader) {
		return record, err
	}
	return nil, failedf("reading the file", err)
}

// convert streams a source into a Parquet file at key, telling prog how
// far through the file it is. A failure leaves no file behind.
func (r *Registrar) convert(
	ctx context.Context, src Source, shape fileread.Shape, key string, prog *convjob.Progress,
) (*fileread.Converted, error) {
	store, ok := r.objectsFor(src.Kind).(fileread.Store)
	if !ok {
		return nil, cannotConvert(fileread.FormatOf(src.ContentType, src.HeadKey))
	}
	conv, err := fileread.ConvertObject(ctx, store, fileread.ConvertRequest{
		Bucket: src.Bucket, HeadKey: src.HeadKey, Key: key, Format: fileread.FormatOf(src.ContentType, src.HeadKey),
		MaxBytes: r.maxConvertBytes(ctx), Shape: shape, Progress: prog.Set,
	})
	if err = csvRefusal(err); err == nil || errors.Is(err, ErrRefused) || errors.Is(err, ErrEmptyHeader) {
		return conv, err
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return nil, refusedf("the conversion ran longer than the %s one may run; split the file", convjob.DefaultTimeout)
	}
	return nil, failedf("converting the file", err)
}

func (r *Registrar) maxConvertBytes(ctx context.Context) int64 {
	if r.deps.MaxConvertBytes == nil {
		return DefaultMaxConvertBytes
	}
	return cmp.Or(max(r.deps.MaxConvertBytes(ctx), 0), DefaultMaxConvertBytes)
}

// startRegistration records a registration that waits on its conversion and
// starts it (#3147): the caller is answered at once with the record in state
// converting. A registration that replaces another leaves that one's table
// serving, its record showing the conversion, until the new table is in place.
func (r *Registrar) startRegistration(ctx context.Context, a attempt) (*Result, error) {
	p, holder := a.p, a.p.reg.ID
	var err error
	if p.existing != nil {
		holder = p.existing.ID
		err = r.deps.Store.ClaimConversion(ctx, holder, Claim{
			Token: p.reg.Token, Total: p.reg.TotalBytes, Revision: p.existing.Revision,
		})
	} else {
		err = r.deps.Store.Insert(ctx, p.reg)
	}
	if err != nil {
		return nil, failedf("recording the registration", err)
	}
	res := &Result{Registration: p.reg, Source: p.src, Correction: p.repair, Warnings: p.warnings}
	// The conversion completes its own copy of the plan; the answer is the
	// record as it is now.
	job := *p
	a.p, a.held = &job, p.existing == nil
	r.jobs.Go(ctx, r.reporter(holder, p.reg.Token), func(ctx context.Context, prog *convjob.Progress) {
		r.finishRegistration(ctx, a, holder, prog)
	})
	return res, nil
}

// finishRegistration converts the file a registration waits on and creates
// its table, or records why it could not.
func (r *Registrar) finishRegistration(ctx context.Context, a attempt, holder string, prog *convjob.Progress) {
	p := a.p
	key, token := p.reg.ConvertedKey, p.reg.Token
	conv, err := r.converted(ctx, conversionRun{holder: holder, token: token, prog: prog}, p.src, p.shape, key)
	if conv == nil && err == nil {
		return
	}
	if err == nil {
		p.reg.Columns, p.reg.Rows, p.reg.Conversion = conv.Columns, conv.Rows, Conversion{}
		if a.held {
			p.reg.Token = token // completed only while it still waits on this one
		}
		if _, err = r.createTable(ctx, a); err == nil {
			if p.existing != nil && p.existing.ConvertedKey != key {
				r.removeConverted(ctx, p.existing.SourceKind, p.existing.Location, p.existing.ConvertedKey)
			}
			return
		}
	} else {
		r.audit(ctx, auditRecord{caller: a.caller, reg: p.reg, source: a.req.Source, err: err})
	}
	r.removeConverted(ctx, p.src.Kind, p.reg.Location, key)
	r.failConversion(ctx, holder, token, err)
}

// conversionRun is one conversion: the registration that waits on it, the
// token it holds the registration by, and the progress it reports.
type conversionRun struct {
	holder, token string
	prog          *convjob.Progress
}

// converted runs a conversion the registration run.holder waits on, and
// answers nil, nil when the registration no longer waits on it -- a later
// conversion took its place, or the registration was removed -- having
// removed its file.
func (r *Registrar) converted(
	ctx context.Context, run conversionRun, src Source, shape fileread.Shape, key string,
) (*fileread.Converted, error) {
	location := LocationURI(src.Bucket, DirectoryOf(key))
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, refusedf("the conversion waited longer than the %s one may take; register the file again",
			convjob.DefaultTimeout)
	}
	conv, err := r.convert(ctx, src, shape, key, run.prog)
	if errors.Is(ctx.Err(), context.Canceled) {
		r.removeConverted(ctx, src.Kind, location, key)
		return nil, nil //nolint:nilnil // a later conversion took its place
	}
	if err != nil {
		return nil, err
	}
	if read, total := run.prog.Get(); !r.reporter(run.holder, run.token)(ctx, read, total) {
		r.removeConverted(ctx, src.Kind, location, key)
		return nil, nil //nolint:nilnil // nothing waits on this conversion any more
	}
	return conv, nil
}

// reporter records a running conversion's progress on the registration that
// waits on it, and is false once it waits on another. A write that failed is
// not a replaced conversion.
func (r *Registrar) reporter(id, token string) convjob.Report {
	return func(ctx context.Context, read, total int64) bool {
		ok, err := r.deps.Store.ReportConversion(ctx, id,
			Conversion{State: StateConverting, ReadBytes: read, TotalBytes: total, Token: token})
		return ok || err != nil
	}
}

// failConversion records why the conversion a registration waits on failed.
func (r *Registrar) failConversion(ctx context.Context, id, token string, cause error) {
	ctx, cancel := cleanupContext(ctx)
	defer cancel()
	if _, err := r.deps.Store.ReportConversion(ctx, id,
		Conversion{State: StateFailed, Error: cause.Error(), Token: token}); err != nil {
		slog.WarnContext(ctx, "table registration: a failed conversion could not be recorded",
			"registration", logsan.SanitizeForLog(id), logFieldError, logsan.SanitizeForLog(err.Error()))
	}
}

// startFollow starts the conversion a following registration's new version
// needs (#3147), which takes the place of any it was waiting on.
func (r *Registrar) startFollow(ctx context.Context, reg Registration, target followHead, outcome FollowOutcome) FollowOutcome {
	if err := r.startConversion(ctx, reg, target, outcome); err != nil {
		return r.followFailed(ctx, reg, outcome, err)
	}
	outcome.Converting = true
	return outcome
}

// startConversion records that the registration waits on the conversion of its
// target and starts it.
func (r *Registrar) startConversion(ctx context.Context, reg Registration, target followHead, outcome FollowOutcome) error {
	token, err := r.newID()
	if err == nil {
		c := Claim{Token: token, Total: target.size, Revision: reg.Revision}
		if target.as != nil {
			c.Follow, c.Repair, c.By = target.as.Follow, target.as.Repair, target.actor.Email
		}
		err = r.deps.Store.ClaimConversion(ctx, reg.ID, c)
	}
	if err != nil {
		return err
	}
	r.jobs.Go(ctx, r.reporter(reg.ID, token), func(ctx context.Context, prog *convjob.Progress) {
		r.finishFollow(ctx, reg, target, outcome, conversionRun{holder: reg.ID, token: token, prog: prog})
	})
	return nil
}

// finishFollow converts a following registration's new version and moves its
// table onto it, or records why it could not; the table reads the version
// before until then.
func (r *Registrar) finishFollow(
	ctx context.Context, reg Registration, target followHead, outcome FollowOutcome, run conversionRun,
) {
	conv, err := r.converted(ctx, run, target.src, target.shape, target.convertedKey)
	if conv == nil && err == nil {
		return
	}
	if err == nil {
		reg.Token = run.token
		target.columns, target.rows = conv.Columns, conv.Rows
		outcome.ColumnsChanged = !regrecord.SameColumns(reg.Columns, target.columns)
		outcome.ColumnChanges = tablecsv.ColumnChanges(reg.Columns, target.columns)
		if outcome, _ = r.moveTable(ctx, reg, target, outcome); outcome.Followed {
			return
		}
		err = errors.New(outcome.Reason)
	} else {
		r.followFailed(ctx, reg, outcome, err)
	}
	r.failConversion(ctx, reg.ID, run.token, err)
}

// record writes a created registration: inserted, or the record it held while
// it waited on its conversion completed.
func (r *Registrar) record(ctx context.Context, a attempt) error {
	if a.held {
		return r.deps.Store.Relocate(ctx, a.p.reg.ID, a.p.reg)
	}
	return r.deps.Store.Insert(ctx, a.p.reg)
}

// putBack makes a table as the record of its name says, after the statements of
// a change ran whose record another change kept from being written, so it never
// reads what nobody recorded. Without a record the table goes.
func (r *Registrar) putBack(ctx context.Context, changed Registration) {
	ctx, cancel := cleanupContext(ctx)
	defer cancel()
	cur, err := r.deps.Store.ByName(ctx, changed.Connection, changed.Catalog, changed.Schema, changed.Table)
	ddl := []string{regrecord.DropDDL(changed)}
	if cur != nil {
		// A first registration still waiting on its conversion has no table to
		// put back yet: that conversion makes it.
		if len(cur.Columns) == 0 {
			return
		}
		ddl = regrecord.BuildDDL(*cur, true)
	}
	if err == nil {
		_, err = r.runDDL(ctx, changed.Connection, ddl)
	}
	if err != nil {
		slog.WarnContext(ctx, "table registration: a table could not be put back on its record",
			"registration", logsan.SanitizeForLog(changed.ID), logFieldError, logsan.SanitizeForLog(err.Error()))
	}
}

// removeConverted deletes a converted file, best-effort: a file left behind is
// in a directory no table reads, and is logged.
func (r *Registrar) removeConverted(ctx context.Context, kind, location, key string) {
	if store, ok := r.objectsFor(kind).(fileread.Store); ok && key != "" {
		ctx, cancel := cleanupContext(ctx)
		defer cancel()
		fileread.Remove(ctx, store, location, key)
	}
}
