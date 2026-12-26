package sitemounts

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
)

// library has the folder it is asked for, with two files, unless err.
type library struct{ err error }

func (l library) Look(_ context.Context, m site.Mount) (Seen, error) {
	if m.Folder == sitetest.Closed {
		return Seen{State: StateClosed}, l.err
	}
	return Seen{State: StateOpen, Files: 2}, l.err
}

func (l library) Files(context.Context, site.Mount) (map[string]string, error) {
	return map[string]string{"news/a.json": "res_a"}, l.err
}

type pages struct{ err error }

func (p pages) Behind(context.Context, string, string) (bool, error) { return true, p.err }

func newMounts() (*sitetest.World, *Service) {
	w := sitetest.New()
	return w, &Service{Ops: w.Ops, Library: library{}, Pages: pages{}, Changed: func(context.Context, string) (string, time.Time) { return sitetest.Mo.Email, time.Now() }}
}

func TestRead(t *testing.T) {
	w, s := newMounts()
	st := w.Store.Sites[sitetest.ShopID]
	at := time.Now()
	st.Media = []site.Mount{{Prefix: "/content/", Scope: "global", Folder: "news", Content: true, CreatedBy: "jane@example.com"}, {Prefix: "/x/", Scope: "user", ScopeID: "u", Folder: sitetest.Closed}}
	dev := st.Environment("dev")
	dev.Release, dev.Content = 1, &site.ContentStatus{Records: 2, Pages: 3, RenderedAt: &at, Failures: []site.ContentFailure{{Record: "news/a.json", Message: "ends early"}, {Record: "gone.json"}}}
	st.Environment("prod").Media = []site.Mount{{Prefix: "/content/", Scope: "global", Folder: "approved", Content: true}}
	got, err := s.Read(t.Context(), w.Site())
	require.NoError(t, err)
	assert.Equal(t, 20, got.Most)
	assert.Equal(t, Seen{State: StateOpen, Files: 2}, got.Items[0].Seen)
	assert.Equal(t, StateClosed, got.Items[1].State)
	require.Len(t, got.Items[0].Own, 1)
	assert.Equal(t, "approved", got.Items[0].Own[0].Folder)
	require.NotEmpty(t, got.Pages)
	assert.Equal(t, "dev", got.Pages[0].Environment)
	assert.True(t, got.Pages[0].Updating)
	assert.Equal(t, 3, got.Pages[0].Pages)
	assert.Equal(t, "res_a", got.Pages[0].Failures[0].Resource)
	assert.Empty(t, got.Pages[0].Failures[1].Resource)

	for _, broken := range []*Service{{Library: library{err: errors.New("down")}}, {Library: library{}, Pages: pages{err: errors.New("down")}}} {
		_, err = broken.Read(t.Context(), w.Site())
		assert.Error(t, err)
	}
}

func TestSetAndRemove(t *testing.T) {
	w, s := newMounts()
	ctx := t.Context()
	set := func(ctx context.Context, in Change, there bool) error {
		return s.Set(ctx, sitetest.Jane, w.Site(), in, there)
	}
	photos := Change{Prefix: "/photos/", Scope: "global", Folder: "stores"}
	first := Version(w.Site())
	require.NoError(t, set(ctx, photos, false))
	assert.NotEqual(t, first, Version(w.Site()))
	assert.ErrorContains(t, set(ctx, photos, false), "already has a folder at /photos/")
	photos.Folder = "other"
	require.NoError(t, set(ctx, photos, true))
	assert.Equal(t, "other", w.Site().Media[0].Folder)
	assert.ErrorContains(t, set(ctx, Change{Prefix: "/gone/", Scope: "global", Folder: "a"}, true), "The folder at /gone/ no longer exists")
	assert.Error(t, set(ctx, Change{Prefix: "/../"}, false))
	assert.Error(t, set(ctx, Change{Prefix: "/x/", Scope: "user", ScopeID: "u", Folder: sitetest.Closed}, false))

	stale, ok := errors.AsType[*basedon.StaleError](set(basedon.With(ctx, first), photos, true))
	require.True(t, ok)
	assert.Equal(t, sitetest.Mo.Email, stale.By)
	require.NoError(t, set(basedon.With(ctx, Version(w.Site())), photos, true))

	opened := w.Site()
	w.Store.Sites[sitetest.ShopID].Media = append(w.Store.Sites[sitetest.ShopID].Media, site.Mount{Prefix: "/theirs/", Scope: "global", Folder: "a"})
	mine := Change{Prefix: "/mine/", Scope: "global", Folder: "b"}
	assert.ErrorIs(t, s.Set(ctx, sitetest.Jane, opened, mine, false), site.ErrFoldersMoved, "somebody added one since it was read")
	_, ok = errors.AsType[*basedon.StaleError](s.Set(basedon.With(ctx, Version(opened)), sitetest.Jane, opened, mine, false))
	assert.True(t, ok, "who sent a version is told who was first")
	assert.Len(t, w.Site().Media, 2)
	w.Store.Sites[sitetest.ShopID].Media = opened.Media

	remove := func(prefix string) error { return s.Remove(ctx, sitetest.Jane, w.Site(), prefix) }
	assert.ErrorContains(t, remove("/none/"), "no longer exists")
	require.NoError(t, remove(" /photos/ "))
	assert.Empty(t, w.Site().Media)
	assert.ErrorIs(t, s.Set(ctx, sitetest.Vi, w.Site(), photos, false), site.ErrNotAllowed)

	full := w.Site()
	for i := range site.MaxMounts {
		full.Media = append(full.Media, site.Mount{Prefix: "/" + string(rune('a'+i)) + "/"})
	}
	refused, ok := errors.AsType[*sitesvc.RefusedError](s.Set(ctx, sitetest.Jane, full, photos, false))
	require.True(t, ok)
	assert.Equal(t, "A site can have up to 20 folders. Remove one first.", refused.Msg)
}
