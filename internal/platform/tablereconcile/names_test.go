package tablereconcile

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/tablelist"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
)

// known is what people know the tables and files of a test by.
type known struct {
	rows              map[string]*tablelist.Row
	files             map[tablelist.Source]string
	rowsErr, filesErr error
}

func (k *known) Rows(_ context.Context, ids []string) (map[string]*tablelist.Row, error) {
	out := map[string]*tablelist.Row{}
	for _, id := range ids {
		if r := k.rows[id]; r != nil {
			out[id] = r
		}
	}
	return out, k.rowsErr
}

func (k *known) FileNames(_ context.Context, files []tablelist.Source) (map[tablelist.Source]string, error) {
	out := map[tablelist.Source]string{}
	for _, f := range files {
		if name := k.files[f]; name != "" {
			out[f] = name
		}
	}
	return out, k.filesErr
}

// What was found is told by the names people know, not by ids (#3431).
func TestReconcile_NamesWhatItFound(t *testing.T) {
	r := newRig()
	names := &known{
		rows:  map[string]*tablelist.Row{"gone": {ID: "gone", Name: "targets"}, "moved": {ID: "moved", Name: "stores"}},
		files: map[tablelist.Source]string{{Kind: held.Kind, ID: held.ID}: "targets.csv"},
	}
	r.rec.deps.Names = names
	r.engine.tables["left_over"] = "s3://portal-assets/artifacts/u1/asset_1/"
	r.engine.tables["by_hand"] = "s3://elsewhere/data/"
	r.add(reg("gone", "analyst_gone", tableregister.KindAsset, "s3://b/"), false)
	r.add(reg("moved", "analyst_moved", tableregister.KindAsset, "s3://b/one/"), true)
	r.add(reg("nameless", "analyst_nameless", tableregister.KindAsset, "s3://b/two/"), false)
	r.engine.tables["analyst_moved"] = "s3://b/other/"

	got, err := r.rec.Reconcile(ctx, "scratch")
	require.NoError(t, err)
	missing := map[string]*tablelist.Row{}
	for _, m := range got.Missing {
		missing[m.Registration.ID] = m.Table
	}
	require.Len(t, missing, 2)
	require.NotNil(t, missing["gone"])
	assert.Equal(t, "targets", missing["gone"].Name)
	assert.Nil(t, missing["nameless"], "one nobody can name keeps its id")
	require.Len(t, got.Drifted, 1)
	assert.Equal(t, "stores", got.Drifted[0].Table.Name)
	orphans := map[string]*SourceRef{}
	for _, o := range got.Orphans {
		orphans[o.Table] = o.Source
	}
	require.Len(t, orphans, 2)
	assert.Equal(t, "targets.csv", orphans["left_over"].Name)
	assert.Nil(t, orphans["by_hand"])

	names.filesErr = errors.New("down")
	_, err = r.rec.Reconcile(ctx, "scratch")
	require.ErrorIs(t, err, names.filesErr)
	names.rowsErr = errors.New("rows are down")
	_, err = r.rec.Reconcile(ctx, "scratch")
	assert.ErrorIs(t, err, names.rowsErr)
}
