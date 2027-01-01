//go:build integration

package acceptance

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// Acceptance for #3601: one event stream tells an open portal page that
// something is new, across replicas, and the page reads it as it always did. It
// carries a kind and an id and no text, ends with the session it was opened with,
// and never says that something was kept from the reader.
//
// Wire forms: GET /api/v1/portal/live takes watch as a query parameter given
// once, several times and not at all, each "<type>:<id>", and app as "1" and left
// out; it is asked for with an API key and with the portal's session cookie. The
// answer is an event stream whose data lines are JSON objects with kind a string
// and id a string or left out.

const live3601 = "/api/v1/portal/live"

type event3601 struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// stream3601 is the stream as an open page holds it.
type stream3601 struct {
	events chan event3601
	// over is closed when the platform ended the stream.
	over chan struct{}

	mu  sync.Mutex
	raw strings.Builder
}

// said is every byte the stream carried until now.
func (s *stream3601) said() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.raw.String()
}

// open3601 opens the stream and waits until it is ready. ask signs the request in.
func open3601(t *testing.T, base string, ask func(*http.Request) (*http.Response, error), query url.Values) *stream3601 {
	t.Helper()
	s, status := try3601(t, base, ask, query)
	if status != http.StatusOK {
		t.Fatalf("opening the stream on %s answered %d", base, status)
	}
	s.await(t, "the stream is ready", event3601{Kind: "ready"})
	return s
}

func try3601(t *testing.T, base string, ask func(*http.Request) (*http.Response, error), query url.Values) (stream *stream3601, status int) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+live3601+"?"+query.Encode(), http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	res, err := ask(req)
	if err != nil {
		t.Fatalf("opening the stream on %s: %v", base, err)
	}
	if res.StatusCode != http.StatusOK {
		_ = res.Body.Close()
		return nil, res.StatusCode
	}
	s := &stream3601{events: make(chan event3601, 1000), over: make(chan struct{})}
	go s.read(res.Body)
	return s, res.StatusCode
}

func (s *stream3601) read(body io.ReadCloser) {
	defer close(s.over)
	defer body.Close() //nolint:errcheck // nothing is left to read
	lines := bufio.NewScanner(body)
	for lines.Scan() {
		line := lines.Text()
		s.mu.Lock()
		s.raw.WriteString(line + "\n")
		s.mu.Unlock()
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		var e event3601
		if json.Unmarshal([]byte(data), &e) == nil {
			s.events <- e
		}
	}
}

// await waits for one event, passing over others.
func (s *stream3601) await(t *testing.T, what string, want event3601) {
	t.Helper()
	if !s.next(want, 20*time.Second) {
		t.Fatalf("%s: no %v within 20 seconds; the stream said:\n%s", what, want, s.said())
	}
}

func (s *stream3601) next(want event3601, within time.Duration) bool {
	late := time.After(within)
	for {
		select {
		case e := <-s.events:
			if e == want {
				return true
			}
		case <-s.over:
			return false
		case <-late:
			return false
		}
	}
}

// ended waits until the platform ends the stream.
func (s *stream3601) ended(t *testing.T, what string, within time.Duration) {
	t.Helper()
	select {
	case <-s.over:
	case <-time.After(within):
		t.Fatalf("%s: the stream is still open after %s", what, within)
	}
}

// withKey3601 signs a request in with an API key.
func withKey3601(key string) func(*http.Request) (*http.Response, error) {
	return func(r *http.Request) (*http.Response, error) {
		r.Header.Set("X-API-Key", key)
		return http.DefaultClient.Do(r) // #nosec G704 -- the platform under test
	}
}

func watch3601(pages ...string) url.Values {
	out := url.Values{}
	for _, p := range pages {
		out.Add("watch", "knowledge_page:"+p)
	}
	return out
}

func discussion3601(page string) event3601 {
	return event3601{Kind: "discussion", ID: "knowledge_page:" + page}
}

// TestIssue3601_AChangeOnOneReplicaIsOnThePagesOfTheOther covers criterion 1: of
// 100 comments written on one replica, 95 are told to a page held by the other
// within a second.
func TestIssue3601_AChangeOnOneReplicaIsOnThePagesOfTheOther(t *testing.T) {
	found := replicas(t)
	w := newWork3711(t, "Live")
	page := asString(w.item(t, map[string]any{"title": "Order the tills"})["id"])
	lead := connectAt(t, found[0].base, keyOwner2892)
	s := open3601(t, found[1].base, withKey3601(keyPeer2892), watch3601(page))
	const writes, enough = 100, 95
	inTime := 0
	for i := range writes {
		say3596(t, lead, page, fmt.Sprintf("Count %d", i), nil)
		if s.next(discussion3601(page), time.Second) {
			inTime++
		}
	}
	if inTime < enough {
		t.Errorf("%d of %d comments were told within a second, want %d", inTime, writes, enough)
	}
}

// TestIssue3601_APageThatWasCutOffShowsWhatCame covers criteria 2 and 7 in a
// browser: while the stream is blocked the page says so and still shows a comment
// within its interval, and once it is let through it shows what came meanwhile,
// each comment once and in order.
func TestIssue3601_APageThatWasCutOffShowsWhatCame(t *testing.T) {
	w := newWork3711(t, "Live")
	it := w.item(t, map[string]any{"title": "Order the tills"})
	env := []string{"LIVE_ITEM=/portal/projects/" + w.id + "/work/" + asString(it["reference"]), "LIVE_PAGE=" + asString(it["id"]), "LIVE_WRITER_KEY=" + keyOwner2892, "LIVE_MENTION=" + mentionOf(emailPeer2892)}
	for _, name := range []string{"a comment shows by itself", "a page that was cut off shows what came", "with the stream blocked a comment still shows"} {
		t.Run(name, func(t *testing.T) { browser3601(t, keyPeer2892, name, env...) })
	}
}

// browser3601 runs one case of ui/e2e/live with key.
func browser3601(t *testing.T, key, grep string, extra ...string) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/live/playwright.config.ts", "--grep", regexp.QuoteMeta(grep)+"$")
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(append(os.Environ(), "LIVE_BASE_URL="+baseURL(), "PORTAL_API_KEY="+key), extra...)
	out, err := cmd.CombinedOutput()
	t.Logf("playwright against %s:\n%s", baseURL(), out)
	if err != nil {
		t.Fatalf("the browser case %q failed: %v", grep, err)
	}
}

// TestIssue3601_TakenOffTheProject covers criterion 3: a person taken off a
// project is told nothing about it afterwards, though the stream is still open,
// and somebody who was never on it learns nothing either.
func TestIssue3601_TakenOffTheProject(t *testing.T) {
	w := newWork3711(t, "Live")
	page := asString(w.item(t, map[string]any{"title": "Order the tills"})["id"])
	own := newWork3711(t, "Still theirs")
	other := asString(own.item(t, map[string]any{"title": "Count the float"})["id"])
	s := open3601(t, w.peer.base, withKey3601(keyPeer2892), watch3601(page, other))
	stranger := open3601(t, w.peer.base, withKey3601(keyOutsider2892), watch3601(page))

	say3596(t, w.lead, page, "Before", nil)
	s.await(t, "on the team", discussion3601(page))
	w.do(t, "remove_member", map[string]any{"email": emailPeer2892})
	mark := len(s.said())
	say3596(t, w.lead, page, "After, for "+mentionOf(emailPeer2892), nil)
	say3596(t, own.lead, other, "Elsewhere", nil)
	// The later one of the two has come, so the earlier one was decided.
	s.await(t, "the project they are still on", discussion3601(other))
	if said := s.said()[mark:]; strings.Contains(said, page) || strings.Contains(said, `"inbox"`) {
		t.Errorf("after they were taken off the project the stream said:\n%s", said)
	}
	if said := stranger.said(); strings.Contains(said, page) || strings.Contains(said, "discussion") || strings.Contains(said, "again") {
		t.Errorf("somebody who cannot open the project is told:\n%s", said)
	}
}

// TestIssue3601_SigningOutEndsTheStream covers criterion 4: signing out ends the
// streams opened with that session, on the other replica too, and a key that is
// deleted ends its own.
func TestIssue3601_SigningOutEndsTheStream(t *testing.T) {
	found := replicas(t)
	person := browserSignIn(t, found[0].base, issue1759AnalystEmail, issue1759AnalystPass)
	person.Timeout = 0
	here := open3601(t, found[0].base, person.Do, nil)
	there := open3601(t, found[1].base, person.Do, nil)
	res, err := person.Get(found[0].base + "/portal/auth/logout")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	here.ended(t, "signed out on the same replica", 10*time.Second)
	there.ended(t, "signed out on the other replica", 10*time.Second)
	if _, status := try3601(t, found[0].base, person.Do, nil); status != http.StatusUnauthorized {
		t.Errorf("opening the stream after signing out answered %d", status)
	}

	admin := connect(t)
	name := "acc-live-" + unique1579()
	status, made := admin.rest(http.MethodPost, "/api/v1/admin/auth/keys", jsonBody(t, map[string]any{"name": name, "user_email": emailPeer2892, "description": "Acceptance: live updates"}))
	key := asString(made["key"])
	if key == "" {
		t.Fatalf("making a key: %d %v", status, made)
	}
	s := open3601(t, admin.base, withKey3601(key), nil)
	admin.rest(http.MethodDelete, "/api/v1/admin/auth/keys/"+name, http.NoBody)
	s.ended(t, "its key was deleted", 60*time.Second)
}

// TestIssue3601_NoTextOnTheStream covers criterion 5: a captured stream holds
// nothing of what was written: no text, no title, no name and no address.
func TestIssue3601_NoTextOnTheStream(t *testing.T) {
	w := newWork3711(t, "Quiet harbor "+unique1579())
	marks := []string{"tills" + unique1579(), "ledger" + unique1579()}
	it := w.item(t, map[string]any{"title": "Order " + marks[0]})
	page := asString(it["id"])
	q := watch3601(page)
	q.Set("app", "1")
	s := open3601(t, w.peer.base, withKey3601(keyPeer2892), q)
	say3596(t, w.lead, page, "Please read "+marks[1]+", "+mentionOf(emailPeer2892), nil)
	// Either of the two may come first.
	waitFor(t, "the comment, and the mention in their Inbox", func() (bool, string) {
		said := s.said()
		return strings.Contains(said, `"id":"knowledge_page:`+page+`"`) && strings.Contains(said, `"kind":"inbox"`), said
	})
	said := s.said()
	for _, never := range append(marks, "Quiet harbor", "Order", asString(it["reference"]), "@", "example.com", "Please") {
		if strings.Contains(said, never) {
			t.Errorf("the stream holds %q:\n%s", never, said)
		}
	}
	for line := range strings.Lines(said) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "data:") && !strings.HasPrefix(line, ":") {
			t.Errorf("a line of the stream is %q, neither data nor a sign of life", line)
		}
	}
}

// TestIssue3601_ARolloutWith200OpenPages covers criterion 6: a replica with 200
// open pages stops in the usual time, each page's stream ends early in it, and
// all of them are connected to another replica again at once.
func TestIssue3601_ARolloutWith200OpenPages(t *testing.T) {
	const pages, each = 200, 10
	admin := connectFor(t, 5*time.Minute)
	keys := make([]string, 0, pages/each)
	for i := range pages / each {
		// A key that acts as itself: each is somebody else to the platform, which
		// lets one person hold a dozen streams on a replica.
		name := fmt.Sprintf("acc-live-%s-%d", unique1579(), i)
		status, made := admin.rest(http.MethodPost, "/api/v1/admin/auth/keys", jsonBody(t, map[string]any{"name": name, "roles": []string{"collaborator"}, "expires_in": "1h"}))
		if asString(made["key"]) == "" {
			t.Fatalf("making a key: %d %v", status, made)
		}
		t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/admin/auth/keys/"+name, http.NoBody) })
		keys = append(keys, asString(made["key"]))
	}
	r := issue2121Start(t, t.TempDir(), issue2121NewStore(t))
	open := make([]*stream3601, 0, pages)
	for i := range pages {
		open = append(open, open3601(t, r.base, withKey3601(keys[i%len(keys)]), nil))
	}
	exited := make(chan struct{})
	process := r.cmd.Process
	if err := process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	go func() {
		pollUntil(t, "the replica has stopped", 40*time.Second, func() (bool, string) {
			return process.Signal(syscall.Signal(0)) != nil, "still running"
		})
		close(exited)
	}()
	for i, s := range open {
		s.ended(t, fmt.Sprintf("page %d of the replica that stops", i), 15*time.Second)
	}
	var again sync.WaitGroup
	refused := make(chan int, pages)
	for i := range pages {
		again.Go(func() {
			if _, status := try3601(t, admin.base, withKey3601(keys[i%len(keys)]), nil); status != http.StatusOK {
				refused <- status
			}
		})
	}
	again.Wait()
	if n := len(refused); n > 0 {
		t.Errorf("%d of %d pages were not connected again, one with %d", n, pages, <-refused)
	}
	<-exited
}

// TestIssue3601_NobodySignedOutIsAnswered: the stream is behind the portal's own
// sign-in.
func TestIssue3601_NobodySignedOutIsAnswered(t *testing.T) {
	base := connect(t).base
	if _, status := try3601(t, base, http.DefaultClient.Do, nil); status != http.StatusUnauthorized {
		t.Errorf("without signing in the stream answered %d", status)
	}
	if _, status := try3601(t, base, withKey3601("acme-no-such-key"), nil); status != http.StatusUnauthorized {
		t.Errorf("with an unknown key the stream answered %d", status)
	}
}
