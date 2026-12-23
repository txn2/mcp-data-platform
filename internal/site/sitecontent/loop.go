package sitecontent

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/advisorylock"
	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/site/sitepath"
	"github.com/txn2/mcp-data-platform/pkg/portal/s3adapter"
)

const (
	// lockID is the advisory lock one replica renders under.
	lockID = 4713210407
	every  = time.Minute
	// settleFor is how long a change waits for others like it.
	settleFor = time.Second
	// unnamedFor is how long an object no render names is kept: a render
	// being made has stored some it has yet to name.
	unnamedFor     = time.Hour
	parallelDelete = 8
)

// Objects is the bucket renders are stored in.
type Objects interface {
	DeleteObject(ctx context.Context, bucket, key string) error
	Walk(ctx context.Context, bucket, prefix string, fn func(s3adapter.WalkedObject) error) error
}

// Loop renders content as it changes, on one replica at a time.
type Loop struct {
	DB *sql.DB
	*Renderer
	wake chan struct{}
	// alarm wakes the loop at the next time a record is shown or hidden, when
	// that is before its next pass (#3253).
	alarm *time.Timer
}

// NewLoop is the loop over r.
func NewLoop(db *sql.DB, r *Renderer) *Loop {
	return &Loop{DB: db, Renderer: r, wake: make(chan struct{}, 1)}
}

// Wake says that something content is made from may have changed.
func (l *Loop) Wake() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// Run renders until ctx ends or stop is closed.
func (l *Loop) Run(ctx context.Context, stop <-chan struct{}) {
	defer l.wakeAt(time.Time{})
	bgloop.Run(ctx, bgloop.Loop{Name: bgloop.NameSiteContent, Every: every, Immediate: true, Wake: l.wake, Stop: stop, Body: func(ctx context.Context) error {
		timer := time.NewTimer(settleFor)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return nil
		case <-stop:
			return nil
		}
		return l.pass(ctx)
	}})
}

// wakeAt sets the one alarm to at, or to none for a time that is zero or past
// the next pass.
func (l *Loop) wakeAt(at time.Time) {
	if l.alarm != nil {
		l.alarm.Stop()
		l.alarm = nil
	}
	if in := time.Until(at); !at.IsZero() && in < every {
		l.alarm = time.AfterFunc(max(in, 0), l.Wake)
	}
}

// pass brings every environment up to date. One that fails is tried again on
// the next.
func (l *Loop) pass(ctx context.Context) error {
	release, ok, err := advisorylock.Try(ctx, l.DB, advisorylock.ID(lockID))
	if err != nil {
		return fmt.Errorf("site content: %w", err)
	}
	if !ok {
		return bgloop.ErrSkipped
	}
	defer release()
	next, err := l.round(ctx)
	l.wakeAt(next)
	return err
}

// Pass is one pass.
func (r *Renderer) Pass(ctx context.Context) error {
	_, err := r.round(ctx)
	return err
}

// round is one pass, and the first time a record is next shown or hidden, zero
// for none.
func (r *Renderer) round(ctx context.Context) (next time.Time, err error) {
	envs, err := r.Store.ContentEnvironments(ctx)
	if err != nil {
		return next, err
	}
	var failed error
	for _, e := range envs {
		due, err := r.reconcile(ctx, e)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("content of %s/%s: %w", e.Site, e.Name, err))
		}
		if !due.IsZero() && (next.IsZero() || due.Before(next)) {
			next = due
		}
	}
	return next, errors.Join(failed, r.sweep(ctx)) //nolint:wrapcheck // each says which
}

// sweep removes the renders no environment serves any longer, and what they
// alone stored.
func (r *Renderer) sweep(ctx context.Context) error {
	sites, err := r.Store.ExpireRenders(ctx)
	if err != nil {
		return err
	}
	for _, id := range sites {
		if err := r.sweepSite(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

func (r *Renderer) sweepSite(ctx context.Context, siteID string) error {
	files, err := r.Store.RenderedFiles(ctx, siteID)
	if err != nil {
		return err
	}
	named := make(map[string]bool, len(files))
	for _, f := range files {
		named[sitepath.ObjectKey(siteID, f, "")] = true
	}
	before := time.Now().Add(-unnamedFor)
	return r.remove(ctx, siteID, func(o s3adapter.WalkedObject) bool {
		key := strings.TrimSuffix(strings.TrimSuffix(o.Key, ".gz"), ".br")
		return !named[key] && o.LastModified.Before(before)
	})
}

// Forget removes everything stored for a deleted site.
func (r *Renderer) Forget(ctx context.Context, siteID string) {
	ctx = context.WithoutCancel(ctx)
	if err := r.remove(ctx, siteID, func(s3adapter.WalkedObject) bool { return true }); err != nil {
		slog.WarnContext(ctx, "sites: removing a deleted site's rendered pages failed", "error", logsan.SanitizeForLog(err.Error()))
	}
}

func (r *Renderer) remove(ctx context.Context, siteID string, which func(s3adapter.WalkedObject) bool) error {
	if r.Objects == nil {
		return nil
	}
	var keys []string
	err := r.Objects.Walk(ctx, r.Bucket, sitepath.RenderObjects(siteID), func(o s3adapter.WalkedObject) error {
		if which(o) {
			keys = append(keys, o.Key)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("listing rendered pages: %w", err)
	}
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(parallelDelete)
	for _, key := range keys {
		g.Go(func() error { return r.Objects.DeleteObject(gctx, r.Bucket, key) })
	}
	if err := g.Wait(); err != nil {
		return fmt.Errorf("removing rendered pages: %w", err)
	}
	return nil
}
