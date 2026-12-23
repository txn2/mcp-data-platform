package sitecontent

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitepath"
)

// everything is all an environment serves and all it says about itself: each
// page's address and text, the render's state, and its failures.
func (w *world) everything() string {
	r := w.renders[w.env.RenderID]
	said := make([]string, 0, len(r.Files)+len(w.failed))
	for _, f := range r.Files {
		said = append(said, f.Path+"\n"+w.objects[sitepath.ObjectKey("s1", f, "")])
	}
	state, err := json.Marshal(r.State)
	require.NoError(w.t, err)
	failures, err := json.Marshal(w.failed)
	require.NoError(w.t, err)
	for _, f := range w.failed {
		said = append(said, f.Message)
	}
	return strings.Join(said, "\n") + string(state) + string(failures)
}

// secret is the record under test: its title, its address and its file are all
// the one word.
func (w *world) secret() {
	w.folder["posts/zephyr.json"] = `{"title":"Zephyr","price":4,"size":2,"slug":"zephyr"}`
}

func (w *world) assertHidden(why string) {
	w.t.Helper()
	assert.NotContains(w.t, strings.ToLower(w.everything()), "zephyr", why)
}

func TestARecordIsNowhereOutsideItsTimes(t *testing.T) {
	w := newWorld(t)
	w.secret()
	from, until := w.now.Add(time.Hour), w.now.Add(2*time.Hour)
	w.from["posts/zephyr.json"], w.until["posts/zephyr.json"] = from, until
	w.pass()
	w.assertHidden("before its time")
	assert.Contains(t, w.page("posts/a/index.html"), "Alpha")
	require.NotNil(t, w.env.Next)
	assert.Equal(t, from, *w.env.Next)
	names, err := w.r.Collections(t.Context(), &site.Site{ID: "s1"}, "prod")
	require.NoError(t, err)
	assert.Equal(t, []string{"posts"}, names)
	preview, err := w.r.Preview(t.Context(), &site.Site{ID: "s1", Name: "news"}, "prod", w.trees)
	require.NoError(t, err)
	for _, p := range preview.Pages {
		assert.NotContains(t, p, "zephyr", "nor in a dry run")
	}

	w.now = from
	w.pass()
	assert.Contains(t, w.page("posts/zephyr/index.html"), "Zephyr", "shown from the moment it names")
	assert.Contains(t, w.page("index.html"), "Zephyr")
	assert.False(t, w.hid)
	assert.Equal(t, until, *w.env.Next)

	w.now = until
	w.pass()
	w.assertHidden("from the moment its time ends")
	assert.True(t, w.hid, "the picture of the site is taken again")
	assert.Nil(t, w.env.Next)
}

// A collection whose every record is hidden is not named either.
func TestACollectionOfHiddenRecordsIsNotNamed(t *testing.T) {
	w := newWorld(t)
	w.folder["zephyr/one.json"] = `{"title":"Zephyr"}`
	w.from["zephyr/one.json"] = w.now.Add(time.Hour)
	w.pass()
	w.assertHidden("a hidden collection")
	names, err := w.r.Collections(t.Context(), &site.Site{ID: "s1"}, "prod")
	require.NoError(t, err)
	assert.Equal(t, []string{"posts"}, names)
}

// Moving a time that changes nothing shown renders nothing and keeps when the
// pages next change.
func TestATimeThatMovesAloneIsKept(t *testing.T) {
	w := newWorld(t)
	w.secret()
	w.from["posts/zephyr.json"] = w.now.Add(time.Hour)
	w.pass()
	id := w.env.RenderID
	later := w.now.Add(3 * time.Hour)
	w.from["posts/zephyr.json"] = later
	w.pass()
	assert.Equal(t, id, w.env.RenderID)
	assert.Equal(t, later, *w.env.Next)
}

// A hidden file at a path another folder's file stands at is no conflict.
func TestAHiddenFileDoesNotConflict(t *testing.T) {
	w := newWorld(t)
	w.mounts = append(w.mounts, site.Mount{Prefix: "/more/", Scope: "global", Folder: "more", Content: true})
	for p := range w.folder {
		w.until[p] = w.now
	}
	w.pass()
	assert.Empty(t, w.failed)
	assert.NotContains(t, w.everything(), "Alpha")
}

// Whatever keeps the site from rendering, a record whose time ended is not
// served, and every page that did not read it still is.
func TestARecordsTimeEndsWithoutAGoodRender(t *testing.T) {
	storage := errors.New("storage down")
	for name, tt := range map[string]struct {
		breaks func(w *world)
		// says is a failure the site's owner is told; otherwise the pass fails
		// and is tried again.
		says string
	}{
		"two folders hold one file": {says: "two content folders", breaks: func(w *world) {
			w.mounts = append(w.mounts, site.Mount{Prefix: "/more/", Scope: "global", Folder: "more", Content: true})
		}},
		"the release cannot be read": {breaks: func(w *world) { w.treesErr = storage }},
		"a record cannot be read": {breaks: func(w *world) {
			w.folder["posts/new.json"], w.unreadable = `{"title":"New","price":4,"size":2}`, storage
		}},
		"a template no longer renders": {says: "division by zero", breaks: func(w *world) {
			files := maps.Clone(site1)
			files["about.html"] = "---\nlayout: base\ntitle: About\n---\n{{ 1 | divided_by: 0 }}"
			w.trees.Source = nil
			for name, body := range files {
				f := fileOf(name, body)
				w.trees.Source = append(w.trees.Source, f)
				w.objects[sitepath.ObjectKey("s1", f, "")] = body
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.secret()
			w.until["posts/zephyr.json"] = w.now.Add(time.Hour)
			w.pass()
			require.Contains(t, w.page("posts/zephyr/index.html"), "Zephyr")

			w.now = w.now.Add(time.Hour)
			tt.breaks(w)
			err := w.r.Pass(context.Background())
			if tt.says == "" {
				require.ErrorIs(t, err, storage)
			} else {
				require.NoError(t, err)
				require.NotEmpty(t, w.failed)
				assert.Contains(t, w.failed[0].Message, tt.says)
			}
			w.assertHidden("though the site did not render")
			assert.True(t, w.hid)
			assert.Contains(t, w.page("posts/a/index.html"), "Alpha", "a page that did not read it stays")
			assert.Contains(t, w.page("about.html"), "about")

			// Once it renders again, everything still shown is back.
			w.treesErr, w.unreadable, w.mounts = nil, nil, w.mounts[:2]
			w.publish(site1)
			w.env.Stamp = ""
			w.pass()
			w.assertHidden("nor after")
			assert.Contains(t, w.page("index.html"), "Alpha")
			assert.Contains(t, w.page("posts/b/index.html"), "Beta")
			assert.Empty(t, w.failed)
		})
	}
}

func TestAPageGivesWayToTheReleasesOwn(t *testing.T) {
	w := newWorld(t)
	w.secret()
	w.until["posts/zephyr.json"] = w.now.Add(time.Hour)
	w.pass()
	w.now = w.now.Add(time.Hour)
	w.folder["posts/new.json"], w.unreadable = `{"title":"New"}`, errors.New("down")
	require.Error(t, w.r.Pass(context.Background()))
	assert.Contains(t, w.page("index.html"), "<title>Home</title>", "the home page as the release has it")
	assert.NotContains(t, w.page("index.html"), "Alpha")
}

// A withdrawal that cannot be stored is reported and tried again: the stamp is
// what the environment had.
func TestAWithdrawalThatFailsIsTriedAgain(t *testing.T) {
	w := newWorld(t)
	w.secret()
	w.until["posts/zephyr.json"] = w.now.Add(time.Hour)
	w.pass()
	id, stamp := w.env.RenderID, w.env.Stamp
	w.now = w.now.Add(time.Hour)
	w.saveErr = errors.New("database down")
	require.ErrorContains(t, w.r.Pass(context.Background()), "database down")
	assert.Equal(t, []string{id, stamp}, []string{w.env.RenderID, w.env.Stamp})
	w.saveErr = nil
	w.pass()
	w.assertHidden("once the database is back")
}

// A failure with nothing to hide leaves what is served and its stamp alone.
func TestAFaultWithNothingToHideChangesNothing(t *testing.T) {
	w := newWorld(t)
	w.pass()
	before := w.env
	w.folder["posts/new.json"], w.unreadable = `{"title":"New"}`, errors.New("down")
	require.Error(t, w.r.Pass(context.Background()))
	assert.Equal(t, before, w.env)
}

func TestEnded(t *testing.T) {
	now := time.Date(2027, 3, 1, 8, 0, 0, 0, time.UTC)
	past, ahead := now.Add(-time.Second), now.Add(time.Hour)
	mounts := []site.Mount{{Prefix: "/content/", Folder: "news", Content: true}}
	f := &folder{mounts: mounts, hidden: map[string]bool{"h": true}, at: now}
	s := state{Mounts: mountsKey(mounts), Records: map[string]record{"h": {}, "gone": {}, "late": {Until: &ahead}}}
	gone, hid := f.ended(s)
	assert.Equal(t, []string{"gone", "h", "late"}, gone)
	assert.True(t, hid)

	s.Mounts = "others"
	s.Records["old"] = record{Until: &past}
	gone, _ = f.ended(s)
	assert.Equal(t, []string{"h", "old"}, gone, "in other folders, only what time ended")

	assert.WithinDuration(t, time.Now(), (&folder{}).now(), time.Minute)
}

func TestTheLoopWakesAtTheNextTime(t *testing.T) {
	l := NewLoop(nil, nil)
	l.wakeAt(time.Now().Add(-time.Second))
	<-l.wake
	l.wakeAt(time.Now().Add(2 * every))
	assert.Nil(t, l.alarm, "the next pass comes first")
	l.wakeAt(time.Now().Add(every / 2))
	assert.NotNil(t, l.alarm)
	l.wakeAt(time.Time{})
	assert.Nil(t, l.alarm)
}
