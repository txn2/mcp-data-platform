//go:build integration

package discussion

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// TestTheDatabaseFailsRealDB: with any one table away every route that reads it
// answers that it failed, and says nothing of what the database said.
func TestTheDatabaseFailsRealDB(t *testing.T) {
	w := newWorld(t)
	id := w.attached(member, "kp_item", "plan.txt", "x")
	thread, event := w.comment(member, "kp_item", "the plan", id)
	base := "/api/v1/portal/threads/" + thread + "/events"
	message := base + "/" + event["id"].(string)
	type call struct {
		method, path string
		body         any
	}
	files, following := call{http.MethodGet, ofPage("files", "kp_item"), nil}, call{http.MethodGet, ofPage("following", "kp_item"), nil}
	follow := call{http.MethodPut, ofPage("following", "kp_item"), map[string]any{"following": true}}
	react, revisions := call{http.MethodPut, message + "/reaction", map[string]any{"reaction": "heart", "on": true}}, call{http.MethodGet, message + "/revisions", nil}
	post := call{http.MethodPost, base, map[string]any{"body": "x", "attachments": []string{id}}}
	for table, calls := range map[string][]call{
		"project_work":                  {files, following, react},
		"portal_thread_files":           {files, {http.MethodGet, base, nil}},
		"resources":                     {files, {http.MethodGet, base, nil}, post},
		"portal_thread_reactions":       {react, {http.MethodGet, base, nil}},
		"portal_page_follows":           {following, follow},
		"portal_thread_event_revisions": {revisions},
		"portal_thread_events":          {react},
	} {
		w.run(`ALTER TABLE ` + table + ` RENAME TO gone`)
		for _, c := range calls {
			status, out := w.ask(member, c.method, c.path, c.body)
			// A page that cannot be judged is closed to its reader.
			assert.Contains(t, []int{http.StatusInternalServerError, http.StatusNotFound}, status, "%s: %s %s", table, c.method, c.path)
			assert.NotContains(t, fmt.Sprint(out), "relation", table)
		}
		w.run(`ALTER TABLE gone RENAME TO ` + table)
	}
	for _, table := range []string{"project_work", "resources", "portal_thread_uploads"} {
		w.run(`ALTER TABLE ` + table + ` RENAME TO gone`)
		held := w.files.keys()
		status, _ := w.upload(member, "kp_item", "b.txt", "x")
		assert.GreaterOrEqual(t, status, http.StatusInternalServerError, table)
		assert.Equal(t, held, w.files.keys(), "nothing is kept when "+table+" is away")
		w.run(`ALTER TABLE gone RENAME TO ` + table)
	}
}

// TestWhatARequestLacksRealDB: nobody signed in, no such message, a body that
// is not one.
func TestWhatARequestLacksRealDB(t *testing.T) {
	w := newWorld(t)
	thread, event := w.comment(member, "kp_item", "hello")
	message := "/api/v1/portal/threads/" + thread + "/events/" + event["id"].(string)
	for path, method := range map[string]string{ofPage("files", "kp_item"): http.MethodGet, ofPage("following", "kp_item"): http.MethodPut, message + "/reaction": http.MethodPut, message + "/revisions": http.MethodGet} {
		rec := httptest.NewRecorder()
		w.mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader("{}")))
		assert.Equal(t, http.StatusUnauthorized, rec.Code, path)
		if method == http.MethodPut {
			status, _ := w.send(member, httptest.NewRequest(method, path, strings.NewReader("{")))
			assert.Equal(t, http.StatusBadRequest, status, path)
		}
	}
	for _, id := range []string{thread + "/events/none", "none/events/none"} {
		status, _ := w.ask(member, http.MethodGet, "/api/v1/portal/threads/"+id+"/revisions", nil)
		assert.Equal(t, http.StatusNotFound, status)
	}
}

// ranged is storage that reads a part of an object.
type ranged struct{ *store }

func (r ranged) GetObjectRange(ctx context.Context, bucket, key string, offset, length int64) ([]byte, int64, error) {
	body, _, err := r.GetObject(ctx, bucket, key)
	if err != nil {
		return nil, 0, err
	}
	return body[offset : offset+length], int64(len(body)), nil
}

type broken struct{ guard }

func (broken) AdmitFile(context.Context, string, filescan.File) error { return errors.New("boom") }

// TestStorageAndScannerRealDB: a file that cannot be read or scanned is not kept.
func TestStorageAndScannerRealDB(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	insert := func(id, key string) {
		w.run(`INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email)
			VALUES ($1, 'user', $2, '', $1 || '.txt', $1, '', 'text/plain', 5, $3, 'mcp://' || $1, $2, '')`, id, "sub-"+member, key)
	}
	insert("lost", "none")
	require.NoError(t, w.files.PutObject(ctx, "b", "bad", []byte("virus"), ""))
	insert("bad", "bad")
	attach := func(ref string) int {
		status, _ := w.ask(member, http.MethodPost, "/api/v1/portal/threads", map[string]any{"kind": "comment", "target_type": "knowledge_page", "knowledge_page_id": "kp_item", "body": "x", "attachments": []string{ref}})
		return status
	}
	held := w.files.keys()
	assert.Equal(t, http.StatusInternalServerError, attach("lost"))
	assert.Equal(t, http.StatusUnprocessableEntity, attach("bad"), "a copy is scanned as an upload is")
	w.svc.cfg.Scanner = broken{}
	assert.Equal(t, http.StatusInternalServerError, attach("bad"))
	status, _ := w.upload(member, "kp_item", "a.txt", "x")
	assert.Equal(t, http.StatusInternalServerError, status)
	assert.Equal(t, held, w.files.keys())
	assert.Zero(t, w.count(`SELECT count(*) FROM portal_threads`))
}

// TestSweepFailsRealDB: one file that cannot be deleted does not keep the
// others, and is tried again.
func TestSweepFailsRealDB(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.attached(viewer, "kp_item", "a.txt", "1")
	w.attached(viewer, "kp_item", "b.txt", "2")
	w.run(`UPDATE portal_thread_uploads SET uploaded_at = NOW() - INTERVAL '25 hours'`)
	w.run(`ALTER TABLE portal_thread_files RENAME TO gone`)
	n, err := w.svc.Sweep(ctx)
	assert.Error(t, err)
	assert.Zero(t, n)
	assert.Equal(t, 2, w.count(`SELECT count(*) FROM portal_thread_uploads`))
	w.run(`ALTER TABLE gone RENAME TO portal_thread_files`)
	n, err = w.svc.Sweep(ctx)
	require.NoError(t, err)
	assert.EqualValues(t, 2, n)
	assert.Zero(t, w.files.keys())
	w.run(`ALTER TABLE portal_thread_uploads RENAME TO gone`)
	_, err = w.svc.Sweep(ctx)
	assert.Error(t, err)
}

// TestFolderRealDB: a title no folder can be called by takes the page's id.
func TestFolderRealDB(t *testing.T) {
	for want, pg := range map[string]page{
		"discussions/ops-42":     {id: "kp1", title: "x", key: "OPS", number: 42},
		"discussions/floor-plan": {id: "kp1", title: "Floor plan"},
		"discussions/kp-1":       {id: "kp_1", title: "計画"},
	} {
		assert.Equal(t, want, pg.folder())
	}
	assert.Empty(t, caller(context.Background()))
	assert.Equal(t, "a@b.io", caller(access.ContextWithUser(context.Background(), &access.User{Email: "A@b.io"})))
}

// TestWithoutResourcesRealDB: where Resources is off, for the deployment or for
// the reader's persona, a discussion is read and written without files, and no
// file is said to be there.
func TestWithoutResourcesRealDB(t *testing.T) {
	w := newWorld(t)
	id := w.attached(member, "kp_item", "plan.txt", "x")
	thread, _ := w.comment(member, "kp_item", "the plan", id)
	post := func() (int, map[string]any) {
		return w.ask(member, http.MethodPost, "/api/v1/portal/threads/"+thread+"/events", map[string]any{"event_type": "comment", "body": "x", "attachments": []string{id}})
	}
	unread := func(why string) {
		f := file(w.events(member, thread)[0], 0)
		assert.NotEmpty(t, f["unavailable"], why)
		assert.Nil(t, f["size_bytes"], why)
		status, got := w.ask(member, http.MethodGet, ofPage("files", "kp_item"), nil)
		assert.Equal(t, http.StatusOK, status, why)
		assert.Equal(t, []any{}, got["files"], why)
	}
	claimed := w.svc.claimed
	w.svc.claimed = func(*http.Request) (*resource.Claims, error) { return nil, resource.ErrForbidden }
	unread("a persona without Resources")
	status, _ := post()
	assert.Equal(t, http.StatusBadRequest, status)
	w.svc.claimed = func(*http.Request) (*resource.Claims, error) { return nil, errors.New("boom") }
	status, out := post()
	assert.Equal(t, http.StatusInternalServerError, status)
	assert.NotContains(t, fmt.Sprint(out), "boom")
	w.svc.claimed = claimed

	kept := w.svc.files
	w.svc.files = resource.Deps{}
	unread("no Resources at all")
	status, _ = post()
	assert.Equal(t, http.StatusServiceUnavailable, status)
	w.svc.files = kept
	status, _ = post()
	assert.Equal(t, http.StatusCreated, status)
}

// TestSweepTellsWhatIsGoneRealDB: a deleted file leaves the lists that hold it,
// and one that was posted meanwhile, or is gone already, is let go.
func TestSweepTellsWhatIsGoneRealDB(t *testing.T) {
	w := newWorld(t)
	alone, posted, gone := w.attached(viewer, "kp_item", "a.txt", "1"), w.attached(viewer, "kp_item", "b.txt", "2"), w.attached(viewer, "kp_item", "c.txt", "3")
	_, event := w.comment(viewer, "kp_item", "", posted)
	require.NotNil(t, event)
	w.run(`INSERT INTO portal_thread_uploads (resource_id, page_id, uploaded_by) VALUES ($1, 'kp_item', 'x')`, posted)
	w.run(`DELETE FROM resources WHERE id = $1`, gone)
	w.run(`UPDATE portal_thread_uploads SET uploaded_at = NOW() - INTERVAL '25 hours'`)
	var uris, ids []string
	w.svc.files.OnDelete = func(uri string) { uris = append(uris, uri) }
	w.svc.files.OnDeleteID = func(_ context.Context, id string) { ids = append(ids, id) }
	n, err := w.svc.Sweep(context.Background())
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
	assert.Equal(t, []string{alone}, ids)
	assert.Len(t, uris, 1)
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM resources`), "the posted one")
	assert.Zero(t, w.count(`SELECT count(*) FROM portal_thread_uploads`))
}
