package foldermove

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/resource"
)

func post(t *testing.T, m Mover, who *resource.Claims, body string) (status int, answer map[string]any) {
	t.Helper()
	mux := http.NewServeMux()
	Handler{Mover: m, Claims: func(*http.Request) (*resource.Claims, error) {
		if who == nil {
			return nil, errors.New("no")
		}
		return who, nil
	}}.Register(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/resources/folders/move", strings.NewReader(body)))
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &answer), rec.Body.String())
	return rec.Code, answer
}

func TestRoute(t *testing.T) {
	const across = `{"scope":"user","scope_id":"dana","from":"drafts/guide","to":"brand/guide","to_scope":"persona","to_scope_id":"marketing"%s}`
	l := brandGuide()
	status, out := post(t, l.mover(), admin(), fmt.Sprintf(across, `,"dry_run":true`))
	assert.Equal(t, http.StatusOK, status)
	assert.InDelta(t, 3, out["files"], 0)
	assert.Equal(t, []any{}, out["moved"], "[] and never null")
	assert.Equal(t, []any{}, out["conflicts"])

	l.mounts["site_1"] = Place{mine, "drafts/guide"}
	status, out = post(t, l.mover(), admin(), fmt.Sprintf(across, ""))
	assert.Equal(t, http.StatusConflict, status)
	plan, _ := out["plan"].(map[string]any)
	assert.Contains(t, out["error"], "1 site you do not have access to")
	status, out = post(t, l.mover(), admin(), fmt.Sprintf(across, fmt.Sprintf(`,"confirm":%q`, plan["confirm"])))
	assert.Equal(t, http.StatusOK, status)
	assert.Len(t, out["moved"], 3)

	// A rename names one library.
	status, _ = post(t, brandGuide().mover(), dana(), `{"scope":"user","scope_id":"dana","from":"drafts","to":"archive"}`)
	assert.Equal(t, http.StatusOK, status)

	status, _ = post(t, l.mover(), nil, `{}`)
	assert.Equal(t, http.StatusUnauthorized, status)
	status, _ = post(t, l.mover(), admin(), `{`)
	assert.Equal(t, http.StatusBadRequest, status)
	l = brandGuide()
	l.moveErr = errDown
	status, out = post(t, l.mover(), admin(), fmt.Sprintf(across, ""))
	assert.Equal(t, http.StatusInternalServerError, status)
	assert.NotContains(t, out["error"], "down")
}

// What the Resources page reads to say what can be moved instead (#3730).
func TestRoute_TooLarge(t *testing.T) {
	l := full(map[string]int{"": 2, "photos": MaxFiles})
	const move = `{"scope":"user","scope_id":"dana","from":"a","to":"b","dry_run":true}`
	status, out := post(t, l.mover(), dana(), move)
	assert.Equal(t, http.StatusConflict, status)
	assert.Equal(t, map[string]any{
		"files": float64(MaxFiles + 2), "limit": float64(MaxFiles), "direct": 2.0, "at_once": 500.0,
		"folders": []any{map[string]any{"path": "a/photos", "files": float64(MaxFiles)}},
	}, out["too_large"])
	assert.NotContains(t, out, "plan")
}

type toolMover struct{ m Mover }

func (w toolMover) MoveFolderTo(ctx context.Context, req Request, sites SiteNames, claims resource.Claims) (*Answer, error) {
	w.m.Sites = sites
	return w.m.Move(ctx, &claims, req)
}

func TestRun(t *testing.T) {
	ctx := context.Background()
	l := brandGuide()
	// The folder's own path is kept when none is given, and a path is one in
	// the caller's own library.
	out, err := Run(ctx, toolMover{l.mover()}, Call{Folder: "/drafts/guide/", Path: "guide", DryRun: true}, nil, *dana())
	require.NoError(t, err)
	assert.Equal(t, resource.ScopeUser, out.ToScope)
	assert.Equal(t, "guide", out.To)
	assert.Contains(t, out.Message, "Nothing was moved. The move carries 3 files (30 bytes) in 3 folders.")

	l.mounts["site_1"] = Place{mine, "drafts/guide"}
	l.file("m1", marketing, "drafts/guide", "guide.md", "x")
	call := Call{Folder: "mcp://user/dana/drafts/guide/", Scope: "persona", ScopeID: "marketing", DryRun: true}
	out, err = Run(ctx, toolMover{l.mover()}, call, nil, *admin())
	require.NoError(t, err)
	assert.Equal(t, "drafts/guide", out.To)
	assert.Contains(t, out.Message, "It would be refused")
	assert.Contains(t, out.Message, "would stop being served by 1 site you do not have access to")

	call.Path, call.DryRun, call.Confirm = "brand", false, "wrong"
	_, err = Run(ctx, toolMover{l.mover()}, call, nil, *admin())
	r := refused(t, err, http.StatusConflict, "confirm")
	call.Confirm = r.Plan.Confirm
	out, err = Run(ctx, toolMover{l.mover()}, call, nil, *admin())
	require.NoError(t, err)
	assert.Contains(t, out.Message, "Moved 3 files")
	assert.Contains(t, out.Message, "stopped being served")
	assert.Zero(t, out.MovedOmitted)

	_, err = Run(ctx, toolMover{l.mover()}, Call{Folder: "http://elsewhere/x"}, nil, *dana())
	require.ErrorContains(t, err, "neither a path in your own library nor an mcp:// folder address")
	_, err = Run(ctx, struct{}{}, Call{}, nil, *dana())
	require.ErrorIs(t, err, resource.ErrFoldersUnsupported)
}

func TestRun_ALongListIsCut(t *testing.T) {
	l := &library{}
	for i := range maxToolMoved + 3 {
		l.file(fmt.Sprint(i), global, "a", fmt.Sprintf("f%d.md", i), "x")
	}
	out, err := Run(context.Background(), toolMover{l.mover()}, Call{Folder: "mcp://global/a/", Scope: "persona", ScopeID: "marketing"}, nil, *admin())
	require.NoError(t, err)
	assert.Len(t, out.Moved, maxToolMoved)
	assert.Equal(t, 3, out.MovedOmitted)
	assert.Contains(t, out.Message, "Write grants on the folder end")
}
