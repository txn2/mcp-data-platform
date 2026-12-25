//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3473: a file store is tried, its buckets can be chosen, and
// half of a key pair is not saved.
//
// Wire forms: check and the save take one JSON object. No parameter admits a
// second form.

func TestIssue3473_AFileStore(t *testing.T) {
	c := connect(t)
	free := "acc3473-" + unique1579()
	out := c.tried("s3", free, s3Config())
	stateIs(t, "the dev stack's store", out, "works")
	contains(t, "its buckets", asMap(out["names"])["buckets"], "portal-lake")
	stateIs(t, "a wrong key", c.tried("s3", free, with(s3Config(), map[string]any{"secret_access_key": "wrong"})), "refused")
	c.notStored("s3", free)

	half := s3Config()
	delete(half, "secret_access_key")
	status, saved := c.rest(http.MethodPut, adminInstances+"s3/"+free, jsonBody(t, map[string]any{"config": half}))
	if status != http.StatusBadRequest {
		t.Errorf("half of a key pair is saved: %d %v", status, saved)
		c.rest(http.MethodDelete, adminInstances+"s3/"+free, http.NoBody)
	}
}
