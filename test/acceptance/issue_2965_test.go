//go:build integration

package acceptance

import (
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

// Acceptance for #2965: site serving under load and through a database outage.
// The load figures are test/load's, published in the tuning guide.
//
// Wire forms: manage_site set_environment and the portal route PUT
// /api/v1/portal/sites/{site}/environments/{environment} take
// shared_cache_seconds as a number. A request to a site is an HTTP GET naming
// the hostname in Host.

// pauseDatabase2965 stalls the platform's database, as a network that stops
// carrying it does, until the returned function is called or the test ends.
func pauseDatabase2965(t *testing.T) func() {
	t.Helper()
	container := os.Getenv("ISSUE_2965_DB_CONTAINER")
	if container == "" {
		container = "acme-dev-postgres"
	}
	docker := func(action string) {
		if out, err := exec.Command("docker", action, container).CombinedOutput(); err != nil { // #nosec G204 -- the dev stack's own database
			t.Errorf("docker %s %s: %v\n%s", action, container, err, out)
		}
	}
	docker("pause")
	var once sync.Once
	resume := func() { once.Do(func() { docker("unpause") }) }
	t.Cleanup(resume)
	return resume
}

// TestIssue2965_APublicPageOutlivesTheDatabase: with the database stalled a
// warm public page answers at once, a signed-in reader of a private one is
// refused, and both answer again when it is back.
func TestIssue2965_APublicPageOutlivesTheDatabase(t *testing.T) {
	s := mediaSite2591(t)
	public := publicHost2619(s, "stage")
	private := s.host("dev")
	cookie := signIn2604(t, private, emailAdminKC2604, passAdminKC2604)
	opens2604(t, private, cookie, "v1")
	// Each replica holds what it has itself served.
	served := replicas(t)
	for _, rep := range served {
		for _, p := range []string{"/", "/missing"} {
			onHostAt2878(t, rep.base, public, http.MethodGet, p, nil)
		}
	}

	resume := pauseDatabase2965(t)
	time.Sleep(3 * time.Second) // past every bound a route is held for while the database answers
	for _, rep := range served {
		for p, want := range map[string]int{"/": http.StatusOK, "/missing": http.StatusNotFound} {
			start := time.Now()
			r := onHostAt2878(t, rep.base, public, http.MethodGet, p, nil)
			if r.status != want || time.Since(start) > 2*time.Second {
				t.Errorf("%s: public %s with the database stalled: %d after %s", rep.name, p, r.status, time.Since(start))
			}
		}
	}
	if r := onHost(t, private, http.MethodGet, "/", withCookie2559(cookie), ""); r.status == http.StatusOK || strings.Contains(r.body, "v1") {
		t.Errorf("a private page was served with access unchecked: %d", r.status)
	}
	resume()
	opens2604(t, private, cookie, "v1")
}

// TestIssue2965_SharedCachingIsChosenAndNeverForAPrivatePage: only a public
// page of an environment that allows it may be held by a shared cache.
func TestIssue2965_SharedCachingIsChosenAndNeverForAPrivatePage(t *testing.T) {
	s := mediaSite2591(t)
	public := publicHost2619(s, "stage")
	if r := onHost(t, public, http.MethodGet, "/", nil, ""); strings.Contains(r.header.Get("Cache-Control"), "s-maxage") {
		t.Errorf("shared caching is on by default: %v", r.header)
	}
	connectAs(t, keyOwner2604).call("manage_site", map[string]any{"command": "set_environment", "site": s.name, "environment": "stage", "shared_cache_seconds": 10})
	r := pollUntil2518(t, func() (pageResponse, bool) {
		r := onHost(t, public, http.MethodGet, "/", nil, "")
		return r, strings.Contains(r.header.Get("Cache-Control"), "s-maxage=10")
	})
	if !strings.Contains(r.header.Get("Cache-Control"), "public") {
		t.Errorf("the public page: %v", r.header)
	}
	cookie := signIn2604(t, s.host("stage"), emailAdminKC2604, passAdminKC2604)
	for what, p := range map[string]pageResponse{
		"a private page": onHost(t, s.host("stage"), http.MethodGet, "/", withCookie2559(cookie), ""),
		"a sign-in":      onHost(t, s.host("stage"), http.MethodGet, "/", nil, ""),
		"the viewer":     onHost(t, public, http.MethodGet, "/_viewer", nil, ""),
		"an endpoint":    onHost(t, public, http.MethodGet, "/endpoints/none", nil, ""),
	} {
		if got := p.header.Get("Cache-Control"); strings.Contains(got, "s-maxage") || strings.Contains(got, "public") {
			t.Errorf("%s may be held by a shared cache: %q", what, got)
		}
	}
	for _, bad := range []any{61, -1} {
		if status, got := s.rest(t, keyOwner2604, http.MethodPut, "/environments/stage", map[string]any{"shared_cache_seconds": bad}); status != http.StatusUnprocessableEntity {
			t.Errorf("shared_cache_seconds %v: %d %v", bad, status, got)
		}
	}
	s.setEnv(t, keyOwner2604, "stage", map[string]any{"shared_cache_seconds": 0})
	pollUntil2518(t, func() (pageResponse, bool) {
		r := onHost(t, public, http.MethodGet, "/", nil, "")
		return r, !strings.Contains(r.header.Get("Cache-Control"), "s-maxage")
	})
}

// TestIssue2965_AccessIsHeldNoLongerThanBefore: an environment taken offline
// stops answering on every replica within the bound it did.
func TestIssue2965_AccessIsHeldNoLongerThanBefore(t *testing.T) {
	s := mediaSite2591(t)
	public := publicHost2619(s, "stage")
	served := replicas(t)
	for range 20 {
		for _, r := range served {
			at2956(t, r.base, public, "/")
		}
	}
	s.setEnv(t, keyAdmin2604, "stage", map[string]any{"status": "offline"})
	time.Sleep(2 * time.Second)
	for _, r := range served {
		if got := at2956(t, r.base, public, "/"); got.status == http.StatusOK {
			t.Errorf("%s still serves an environment taken offline", r.name)
		}
	}
}
