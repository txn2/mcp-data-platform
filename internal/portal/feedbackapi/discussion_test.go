package feedbackapi

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// talk is what a project's page adds to its discussion (#3595, #3596).
type talk struct {
	standing                     threads.Standing
	standErr, fillErr, attachErr error
	page                         string
	asked                        []string
}

func (d *talk) Standing(context.Context, string) (threads.Standing, error) {
	return d.standing, d.standErr
}

func (d *talk) Fill(_ *http.Request, events []threads.ThreadEvent) error {
	for i := range events {
		events[i].Reactions = []threads.Reaction{{Reaction: "heart", By: []string{"a@b.io"}}}
	}
	return d.fillErr
}

func (d *talk) Attach(_ *http.Request, page string, m threads.Attaching) (threads.Attached, error) {
	d.page, d.asked = page, m.References
	if d.attachErr != nil {
		return threads.Attached{}, d.attachErr
	}
	return threads.Attached{Files: []threads.EventFile{{ResourceID: "r1", Name: "plan.pdf"}}, Body: m.Body}, nil
}

type onePage struct{ knowledgepage.Store }

func (onePage) Get(context.Context, string) (*knowledgepage.Page, error) {
	return &knowledgepage.Page{ID: "kp1", Title: "Order the tills"}, nil
}

func pageThread() *threads.Thread {
	return &threads.Thread{ID: "t1", Kind: "comment", TargetType: "knowledge_page", KnowledgePageID: "kp1", AuthorID: "u1", AuthorEmail: "a@b.io", Status: "open"}
}

func discussionServer(store *mockThreadStore, d threads.Discussion, user string) http.Handler {
	return newTestServer(Config{Threads: store, KnowledgePages: onePage{}, Discussion: d}, &access.User{UserID: user, Email: user + "@b.io"})
}

func TestAMessageTakesFilesAndSaysHowItReads(t *testing.T) {
	create := map[string]any{"kind": "comment", "target_type": "knowledge_page", "knowledge_page_id": "kp1", "body": "", "format": "markdown", "attachments": []string{"r1"}}
	reply := map[string]any{"body": "", "format": "plain", "attachments": []string{"r1"}}
	for _, c := range []struct {
		name   string
		d      threads.Discussion
		change map[string]any
		want   int
	}{
		{"kept", &talk{}, nil, http.StatusCreated},
		{"another format", &talk{}, map[string]any{"format": "html"}, http.StatusBadRequest},
		{"no files, no text", &talk{}, map[string]any{"attachments": nil}, 0},
		{"no library", nil, nil, http.StatusBadRequest},
		{"a file they cannot open", &talk{attachErr: &threads.RefusedError{Status: http.StatusBadRequest, Msg: "there is no file"}}, nil, http.StatusBadRequest},
		{"an archived item", &talk{attachErr: threads.ErrArchived}, nil, http.StatusConflict},
		{"the library is away", &talk{attachErr: errors.New("boom")}, nil, http.StatusInternalServerError},
	} {
		t.Run(c.name, func(t *testing.T) {
			for path, body := range map[string]map[string]any{"/api/v1/portal/threads": create, "/api/v1/portal/threads/t1/events": reply} {
				sent := map[string]any{}
				maps.Copy(sent, body)
				maps.Copy(sent, c.change)
				store := &mockThreadStore{getResult: pageThread()}
				rec := doThreadReq(t, discussionServer(store, c.d, "u1"), http.MethodPost, path, sent)
				if c.want != 0 {
					assert.Equal(t, c.want, rec.Code, "%s: %s", path, rec.Body)
				}
				assert.NotContains(t, rec.Body.String(), "boom")
				if c.want == http.StatusCreated {
					d, ok := c.d.(*talk)
					require.True(t, ok)
					assert.Equal(t, "kp1", d.page)
					assert.Equal(t, []string{"r1"}, d.asked)
				} else if c.want != 0 {
					assert.Nil(t, store.lastAppended)
					assert.Nil(t, store.lastCreated)
				}
			}
		})
	}
	store := &mockThreadStore{getResult: &threads.Thread{ID: "t1", TargetType: "standalone", AuthorID: "u1", Status: "open"}}
	rec := doThreadReq(t, discussionServer(store, &talk{}, "u1"), http.MethodPost, "/api/v1/portal/threads/t1/events", reply)
	assert.Equal(t, http.StatusBadRequest, rec.Code, "a post about nothing has no library to keep a file in")
}

// What a page makes of its reader decides the thread: closed reads as no
// thread to whoever would change it (reading it asks the page's own store),
// everybody on the team resolves, and only its author and a Lead delete.
func TestAProjectsPageDecidesItsThreads(t *testing.T) {
	status := map[string]any{"status": "resolved"}
	for _, c := range []struct {
		name        string
		d           *talk
		user        string
		resolve, rm int
	}{
		{"somebody on the team", &talk{standing: threads.Standing{ProjectID: "p1"}}, "u2", http.StatusOK, http.StatusForbidden},
		{"the author", &talk{standing: threads.Standing{ProjectID: "p1"}}, "u1", http.StatusOK, http.StatusOK},
		{"a Lead", &talk{standing: threads.Standing{ProjectID: "p1", Leads: true}}, "u2", http.StatusOK, http.StatusOK},
		{"the author, who left", &talk{standing: threads.Standing{ProjectID: "p1", Closed: true}}, "u1", http.StatusNotFound, http.StatusNotFound},
		{"nobody can say", &talk{standErr: errors.New("boom")}, "u1", http.StatusNotFound, http.StatusNotFound},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := discussionServer(&mockThreadStore{getResult: pageThread(), events: []threads.ThreadEvent{{ID: "e1"}}}, c.d, c.user)
			ok := func(want, got int) {
				if want == http.StatusOK {
					assert.Less(t, got, 300)
					return
				}
				assert.Equal(t, want, got)
			}
			ok(c.resolve, doThreadReq(t, h, http.MethodPatch, "/api/v1/portal/threads/t1", status).Code)
			ok(c.rm, doThreadReq(t, h, http.MethodDelete, "/api/v1/portal/threads/t1", nil).Code)
		})
	}
	rec := doThreadReq(t, discussionServer(&mockThreadStore{getResult: pageThread(), events: []threads.ThreadEvent{{ID: "e1"}}}, &talk{}, "u1"), http.MethodGet, "/api/v1/portal/threads/t1/events", nil)
	assert.Contains(t, rec.Body.String(), `"heart"`)
	rec = doThreadReq(t, discussionServer(&mockThreadStore{getResult: pageThread(), events: []threads.ThreadEvent{{ID: "e1"}}}, &talk{fillErr: errors.New("boom")}, "u1"), http.MethodGet, "/api/v1/portal/threads/t1/events", nil)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "boom")
}
