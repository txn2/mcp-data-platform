package resource

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// deleteLog records the deletes audited.
type deleteLog struct {
	events []*Resource
	by     []Claims
}

func (d *deleteLog) RecordDelete(_ context.Context, res *Resource, by Claims) {
	d.events, d.by = append(d.events, res), append(d.by, by)
}

// The portal's delete route audits the file it deleted, once, naming who
// deleted it (#3081); a refused delete audits nothing.
func TestHandleDelete_AuditsTheFileDeleted(t *testing.T) {
	store := newMockStore()
	s3 := newMockS3()
	log := &deleteLog{}
	h := NewHandler(Deps{Store: store, S3Client: s3, S3Bucket: "test-bucket", URIScheme: "mcp", DeleteRecorder: log}, okExtractor, nil)
	seedResource(store, s3, "res-1", ScopeGlobal, "", "user-123")

	req := httptest.NewRequestWithContext(context.Background(), http.MethodDelete, "/api/v1/resources/res-1", http.NoBody)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(log.events) != 1 || log.events[0].ID != "res-1" || log.events[0].Scope != ScopeGlobal || log.by[0].Sub == "" {
		t.Fatalf("audited %+v, want one event for res-1 naming who deleted it", log.events)
	}

	req = httptest.NewRequestWithContext(context.Background(), http.MethodDelete, "/api/v1/resources/res-1", http.NoBody)
	h.ServeHTTP(httptest.NewRecorder(), req)
	if len(log.events) != 1 {
		t.Errorf("a delete of a file that is gone was audited: %+v", log.events)
	}
	Deps{}.RecordDeleted(context.Background(), &Resource{ID: "x"}, Claims{}) // no recorder: nothing, no panic
}
