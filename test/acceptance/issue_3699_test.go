//go:build integration

package acceptance

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"
)

// Acceptance for #3699: a search names the sources that did not answer, with
// results and without; it names none when all answered; it names nothing the
// reader does not use; and a search whose reader typed on ends on the server.
// What the field and the page say of it, and that "No results" is said only when
// all answered, is held by ui/src/pages/search/SearchPage.test.tsx.
//
// Wire forms: the portal's search takes q, by and limit in the query string;
// search takes intent and purpose as strings and limit as a number.

// TestIssue3699_ASearchNamesWhatDidNotAnswer: two kinds cannot be read, which is
// said to who uses them.
func TestIssue3699_ASearchNamesWhatDidNotAnswer(t *testing.T) {
	p := newPlatform3698(t)
	// Without embeddings every search compares words, and an invented word finds
	// nothing.
	p.delay.Store(refusing3698)
	p.exec(t, `INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES
		('mine', 'ADMIN', 'admin3698@example.com', 'Quayside plan', 'text/csv', '', ''), ('theirs', 'STAFF', 'staff3698@example.com', 'Quayside notes', 'text/csv', '', '')`)
	for _, by := range []string{"", "&by=words"} {
		if a, _ := found3698(t, p.admin, "nothingcalledthis", by); len(a.refs()) > 0 || len(a.Failed) > 0 {
			t.Errorf("all answered, and the search says %+v", a)
		}
	}
	p.exec(t, `ALTER TABLE sites RENAME TO sites_away`, `ALTER TABLE applications RENAME TO applications_away`)
	for _, by := range []string{"", "&by=words"} {
		for _, c := range []struct {
			who   *client
			words string
			finds int
			want  []string
		}{
			{p.admin, "nothingcalledthis", 0, []string{"applications", "sites"}},
			{p.admin, "quayside", 1, []string{"applications", "sites"}},
			// This person's persona has no Sites.
			{p.staff, "quayside", 1, []string{"applications"}},
			{p.staff, "nothingcalledthis", 0, []string{"applications"}},
		} {
			a, _ := found3698(t, c.who, c.words, by)
			slices.Sort(a.Failed)
			if len(a.refs()) < c.finds || (c.finds == 0) != (len(a.refs()) == 0) || !slices.Equal(a.Failed, c.want) {
				t.Errorf("%s%s: found %v, without %v, want %v", c.words, by, a.refs(), a.Failed, c.want)
			}
		}
	}
	out := p.staff.call("search", map[string]any{"intent": "quayside", "limit": 10, "purpose": "Acceptance #3699: what did not answer."})
	if got, _ := out["failed_sources"].([]any); len(got) != 1 || got[0] != "applications" {
		t.Errorf("an agent is told %v did not answer", out["failed_sources"])
	}
}

// TestIssue3699_ASearchTypedOverEndsOnTheServer: the browser drops a search when
// another word is typed, and the server's work for it ends at once and not at the
// search's own limit of five seconds.
func TestIssue3699_ASearchTypedOverEndsOnTheServer(t *testing.T) {
	p := newPlatform3698(t)
	p.delay.Store(silent3698)
	asked, left := p.at.Load(), p.left.Load()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.admin.base+"/api/v1/portal/search?q=quayside", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+keyAdmin3698)
	done := make(chan error, 1)
	go func() {
		res, err := http.DefaultClient.Do(req) // #nosec G704 -- the platform under test
		if err == nil {
			_ = res.Body.Close()
		}
		done <- err
	}()
	pollUntil(t, "the search at the embedding server", 10*time.Second, func() (bool, string) { return p.at.Load() > asked, "not asked" })
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("the search ended with %v before it was dropped", err)
	}
	p.ended(t, left, 2*time.Second)
}
