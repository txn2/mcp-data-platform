package handlerhttp

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
	"github.com/txn2/mcp-data-platform/internal/platform/scripthandler"
)

// oneFile keeps the data event handler of one file, jane's locations.csv.
type oneFile struct {
	scripthandler.DataEvents
	held []scriptevents.DataHandler
}

const locations = "mcp:resource:r1"

func (*oneFile) StoredFile(_ context.Context, ref string) (scriptevents.StoredFile, bool, error) {
	return scriptevents.StoredFile{Kind: "resource", ID: "r1", Name: "locations.csv", Owner: jane}, ref == locations, nil
}

func (f *oneFile) DataHandlers(context.Context, string) ([]scriptevents.DataHandler, error) {
	return f.held, nil
}

func (f *oneFile) AddDataHandler(_ context.Context, h *scriptevents.DataHandler, _ string, enabled *bool) (scriptevents.DataHandler, bool, error) {
	got := *h
	got.ID, got.File, got.Enabled = "de_1", "locations.csv", enabled == nil || *enabled
	f.held = append(f.held, got)
	return got, true, nil
}

// TestAdd_ADataEvent is a data event handler added on the portal (#2439): the
// file's owner adds it with its approvers, and a file that is not theirs is
// refused as one that is not there is.
func TestAdd_ADataEvent(t *testing.T) {
	g := newRig()
	files := &oneFile{}
	g.svc.Data = files
	path := "/api/v1/portal/scripts/s1/handlers"

	rec := g.do(t, http.MethodPost, path, `{"kind":"data","file":"`+locations+`","approvers":["Dana@example.com","operations"]}`, jane)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	got := fields(t, rec)
	assert.Equal(t, locations, got["file"])
	assert.Equal(t, "locations.csv", got["file_name"])
	assert.Equal(t, []any{"dana@example.com", "operations"}, got["approvers"])
	require.Len(t, files.held, 1)
	assert.Equal(t, "s1", files.held[0].ScriptID)

	rec = g.do(t, http.MethodPost, path, `{"kind":"data","file":"mcp:resource:other"}`, jane)
	require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "only the owner of mcp:resource:other or an administrator")
	rec = g.do(t, http.MethodPost, path, `{"kind":"data"}`, jane)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	assert.Len(t, files.held, 1)
}
