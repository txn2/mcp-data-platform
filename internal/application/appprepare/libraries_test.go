package appprepare

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

const (
	namesIt   = "INSERT_EVENT = \"INSERT INTO orders.events (k) VALUES (:k)\"\n"
	namesNone = "INSERT_EVENT = \"INSERT INTO events (k) VALUES (:k)\"\n"
	loadsOne  = "load(\"lib:shop-sql@1\", \"INSERT_EVENT\")\n"
	loadsTwo  = "load(\"lib:shop-sql@2\", \"INSERT_EVENT\")\n"
)

// versions is a library store that holds each version's own source.
type versions struct {
	scripts *fakeScripts
	of      map[scriptlib.Ref]string
}

func (v versions) LibrarySource(_ context.Context, name string, version int) (string, error) {
	if source, ok := v.of[scriptlib.Ref{Name: name, Version: version}]; ok {
		return source, nil
	}
	return "", errors.New("no such library")
}

func (v versions) LibraryNamed(ctx context.Context, name string) (*script.Script, error) {
	return v.scripts.GetByID(ctx, "lib-"+name)
}

// withVersions is the fixture with the library's versions, the last of them
// the newest, and s2 loading version 1 of it.
func withVersions(sources ...string) prepFixture {
	fx := preparerFixture()
	of := map[scriptlib.Ref]string{}
	for i, source := range sources {
		of[scriptlib.Ref{Name: "shop-sql", Version: i + 1}] = source
	}
	fx.p.Libraries = versions{scripts: fx.scripts, of: of}
	lib := fx.scripts.byID["lib-shop-sql"]
	lib.Version, lib.Source = len(sources), sources[len(sources)-1]
	fx.scripts.byID["s2"].Source = loadsOne
	return fx
}

// A script that loads another version of the library than the one that names
// the schema is not changed: its own version decides (#3584).
func TestSave_AScriptOnAnotherVersionOfTheLibraryStays(t *testing.T) {
	fx := withVersions(namesNone, namesIt)
	shown, err := fx.p.Plan(t.Context(), shop, scriptsave.Caller{})
	require.NoError(t, err)
	assert.Equal(t, Counts{Scripts: 1, Libraries: 1, Migrations: 1}, shown.Counts)
	for _, f := range shown.Files {
		assert.NotEqual(t, "clean", f.Name, "nothing in it changes")
	}
	_, err = fx.p.Save(t.Context(), shop, scriptsave.Caller{}, script.Author{})
	require.NoError(t, err)
	assert.Equal(t, []string{"shop-sql@3 by ", "orders-api@5 by "}, fx.scripts.saved)
	assert.Equal(t, loadsOne, fx.scripts.byID["s2"].Source)
	assert.Contains(t, fx.scripts.byID["s1"].Source, "lib:shop-sql@3")
}

// A script that names the schema itself is saved, and still loads the version
// that names none (#3584).
func TestSave_AChangedScriptKeepsItsVersionOfTheLibrary(t *testing.T) {
	fx := withVersions(namesNone, namesIt)
	fx.scripts.byID["s2"].Source = loadsOne + "Q = \"SELECT id FROM orders.orders\"\n"
	_, err := fx.p.Save(t.Context(), shop, scriptsave.Caller{}, script.Author{})
	require.NoError(t, err)
	assert.Equal(t, loadsOne+"Q = \"SELECT id FROM orders\"\n", fx.scripts.byID["s2"].Source)
}

// An older version that names the schema is refused with the reason, since a
// copy of it would leave out what the newest one changed; nothing is saved
// (#3584).
func TestSave_AnOlderVersionThatNamesTheSchema(t *testing.T) {
	fx := withVersions(namesIt, namesIt+"MORE = 1\n")
	plan, err := fx.p.Save(t.Context(), shop, scriptsave.Caller{}, script.Author{})
	require.ErrorIs(t, err, ErrNotReady)
	refused := map[int]string{}
	for _, f := range plan.Files {
		if f.Kind == KindLibrary {
			refused[f.Version] = f.Refusal
		}
		assert.NotEqual(t, "clean", f.Name, "it is not moved to the copy of a version it does not load")
	}
	assert.Contains(t, refused[1], "loads version 1 of the library shop-sql, and version 2 is the newest; load the newest version first")
	assert.Empty(t, refused[2])
	assert.Empty(t, fx.scripts.saved)
}

// Each script moves from the version whose prepared copy is there: the one on
// version 2 gets it, the one on version 1 stays (#3584).
func TestSave_ThePreparedCopyIsOfOneVersion(t *testing.T) {
	fx := withVersions(namesNone+"OLD = 1\n", namesIt, namesNone)
	fx.scripts.byID["s1"].Source = loadsTwo
	_, err := fx.p.Save(t.Context(), shop, scriptsave.Caller{}, script.Author{})
	require.NoError(t, err)
	assert.Equal(t, []string{"orders-api@5 by "}, fx.scripts.saved)
	assert.Contains(t, fx.scripts.byID["s1"].Source, "lib:shop-sql@3")
	assert.Equal(t, loadsOne, fx.scripts.byID["s2"].Source)

	// The same library, and the script on version 1 whose code that copy is.
	fx = withVersions(namesIt, "OTHER = 1\n", namesNone)
	fx.scripts.byID["s1"].Source = loadsTwo
	_, err = fx.p.Save(t.Context(), shop, scriptsave.Caller{}, script.Author{})
	require.NoError(t, err)
	assert.Equal(t, []string{"clean@2 by "}, fx.scripts.saved)
	assert.Contains(t, fx.scripts.byID["s2"].Source, "lib:shop-sql@3")
	assert.Equal(t, loadsTwo, fx.scripts.byID["s1"].Source)
}

// skipping is a script store that has given out one version of the library
// already, so the next one is not the newest plus one.
type skipping struct{ *fakeScripts }

func (s skipping) UpdateWithVersion(ctx context.Context, sc *script.Script, a script.Author) error {
	if sc.Library {
		sc.Version++
	}
	return s.fakeScripts.UpdateWithVersion(ctx, sc, a)
}

// Scripts load the version that was saved, not the one that was expected
// (#3584).
func TestSave_TheVersionThatWasSavedIsLoaded(t *testing.T) {
	fx := preparerFixture()
	fx.p.Scripts = skipping{fx.scripts}
	_, err := fx.p.Save(t.Context(), shop, scriptsave.Caller{}, script.Author{})
	require.NoError(t, err)
	assert.Contains(t, fx.scripts.byID["s1"].Source, "lib:shop-sql@4")
}
