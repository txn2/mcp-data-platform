//go:build integration

package acceptance

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/embedding"
)

// Acceptance for #3698: what matches by its words is there in under a second,
// whether the embedding server works, is busy or says nothing; what is close in
// meaning is found by the full search; and an agent's search is answered without
// embeddings when they do not come. The criteria run this tree's binary on a
// database of its own holding as many records as a large installation, with an
// embedding server they slow down and stop. That the portal adds the second
// answer below the first without moving it is held by
// ui/src/api/portal/hooks/search.test.tsx, and that a source ignoring its limit
// is left behind by TestRouter_ASourceThatIgnoresItsLimitDoesNotHoldTheAnswer.
//
// Wire forms: the portal's search takes q, by, limit and sources in the query
// string; search takes intent and purpose as strings, sources as a list of
// strings and limit as a number; POST /api/v1/portal/knowledge-pages takes
// title, summary, body and slug as strings and tags as a list of strings.

const (
	keyAdmin3698 = "acceptance-3698-admin"
	keyStaff3698 = "acceptance-3698-staff"
	// first3698 is how soon the first results are there.
	first3698 = time.Second
)

const config3698 = `
server:
  name: acceptance-3698
  transport: http
  address: "%%s"
auth:
  api_keys:
    enabled: true
    keys:
      - key: "` + keyAdmin3698 + `"
        name: "admin3698"
        email: "admin3698@example.com"
        roles: ["admin"]
      - key: "` + keyStaff3698 + `"
        name: "staff3698"
        email: "staff3698@example.com"
        roles: ["staff"]
personas:
  admin:
    display_name: "Administrator"
    roles: ["admin"]
    tools:
      allow: ["*"]
    connections:
      allow: ["*"]
  staff:
    display_name: "Staff"
    roles: ["staff"]
    tools:
      allow: ["*"]
    connections:
      allow: ["*"]
    portal:
      sites: false
database:
  dsn: "%s"
admin:
  enabled: true
portal:
  enabled: true
memory:
  embedding:
    provider: ollama
    ollama:
      url: "%s"
      model: "nomic-embed-text"
knowledge:
  enabled: true
  index_reconcile_interval: 2s
workflow:
  require_search: false
  require_schema: false
scripts:
  worker:
    enabled: false
notifications:
  enabled: false
thumbnails:
  enabled: false
`

// embedder3698 is an embedding server that answers at once, takes its time or
// never answers, as the criterion sets it.
type embedder3698 struct {
	*httptest.Server
	// delay is how long an answer takes; silent3698 is never, refusing3698 is an
	// error at once.
	delay atomic.Int64
	// left counts the requests whose asker went away.
	left atomic.Int64
	at   atomic.Int64
}

const (
	silent3698   = -1
	refusing3698 = -2
)

// alike3698 is words that mean the same to this embedding server.
var alike3698 = map[string]string{"flood": "storm", "gate": "barrier"}

func newEmbedder3698(t *testing.T) *embedder3698 {
	t.Helper()
	e := &embedder3698{}
	vector := func(text string) []float64 {
		v := make([]float64, embedding.DefaultDimension)
		v[0] = 0.01
		for word := range strings.FieldsSeq(strings.ToLower(text)) {
			word = strings.Trim(word, ".,#")
			if same := alike3698[word]; same != "" {
				word = same
			}
			v[crc32.ChecksumIEEE([]byte(word))%embedding.DefaultDimension]++
		}
		return v
	}
	hold := func(w http.ResponseWriter, r *http.Request) bool {
		e.at.Add(1)
		if e.delay.Load() == refusing3698 {
			http.Error(w, "refused", http.StatusServiceUnavailable)
			return false
		}
		var done <-chan time.Time
		if d := time.Duration(e.delay.Load()); d >= 0 {
			done = time.After(d)
		}
		select {
		case <-done:
			return true
		case <-r.Context().Done():
			e.left.Add(1)
			return false
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/embed", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if !hold(w, r) {
			return
		}
		out := make([][]float64, len(in.Input))
		for i, text := range in.Input {
			out[i] = vector(text)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"embeddings": out})
	})
	mux.HandleFunc("POST /api/embeddings", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Prompt string `json:"prompt"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if hold(w, r) {
			_ = json.NewEncoder(w).Encode(map[string]any{"embedding": vector(in.Prompt)})
		}
	})
	e.Server = httptest.NewServer(mux)
	t.Cleanup(func() {
		e.CloseClientConnections()
		e.Close()
	})
	return e
}

// platform3698 is this tree's platform on a database of its own.
type platform3698 struct {
	*embedder3698
	name         string
	db           *sql.DB
	admin, staff *client
	// adminID and staffID are who the keys are, as the owner of what they save.
	adminID, staffID string
}

func newPlatform3698(t *testing.T) *platform3698 {
	t.Helper()
	return newPlatformOf3698(t, config3698)
}

// newPlatformOf3698 is one with another configuration, which has the places for
// the database and the embedder that config3698 has.
func newPlatformOf3698(t *testing.T, config string) *platform3698 {
	t.Helper()
	p := &platform3698{embedder3698: newEmbedder3698(t), name: fmt.Sprintf("acceptance_3698_%d", time.Now().UnixNano())}
	devPSQL(t, "mcp_platform", "CREATE DATABASE "+p.name)
	t.Cleanup(func() { devPSQL(t, "mcp_platform", "DROP DATABASE IF EXISTS "+p.name+" WITH (FORCE)") })
	dsn := "postgres://platform:platform_secret@localhost:" + devPostgresPort() + "/" + p.name + "?sslmode=disable"
	proc := startPlatform(t, fmt.Sprintf(config, dsn, p.URL))
	proc.serving(t, 3*time.Minute)
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	p.db = db
	p.admin = connectAtFor(t, proc.base, keyAdmin3698, 10*time.Minute)
	p.staff = connectAtFor(t, proc.base, keyStaff3698, 10*time.Minute)
	id := func(c *client) string {
		_, me := c.rest(http.MethodGet, "/api/v1/portal/me", http.NoBody)
		if asString(me["user_id"]) == "" {
			t.Fatalf("who the key is: %v", me)
		}
		return asString(me["user_id"])
	}
	p.adminID, p.staffID = id(p.admin), id(p.staff)
	return p
}

// exec runs statements, ADMIN and STAFF standing for the keys' user ids.
func (p *platform3698) exec(t *testing.T, statements ...string) {
	t.Helper()
	who := strings.NewReplacer("ADMIN", p.adminID, "STAFF", p.staffID)
	for _, s := range statements {
		s = who.Replace(s)
		if _, err := p.db.ExecContext(t.Context(), s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

// answer3698 is the portal's answer to a search.
type answer3698 struct {
	Ranking string
	Groups  []struct {
		Source string
		Hits   []hit3589
	}
	Coverage []struct{ Source string }
	Failed   []string `json:"failed_sources"`
}

// refs is each result as its source and what it is called.
func (a answer3698) refs() []string {
	out := []string{}
	for _, g := range a.Groups {
		for _, h := range g.Hits {
			out = append(out, h.Source+" "+h.Ref)
		}
	}
	return out
}

// found3698 is the portal's search as c, and how long it took.
func found3698(t *testing.T, c *client, words, more string) (answer3698, time.Duration) {
	t.Helper()
	start := time.Now()
	status, out := c.rest(http.MethodGet, "/api/v1/portal/search?limit=50&q="+url.QueryEscape(words)+more, http.NoBody)
	took := time.Since(start)
	if status != http.StatusOK {
		t.Fatalf("searching %q: %d %v", words, status, out)
	}
	var a answer3698
	if err := json.Unmarshal([]byte(text2892(out)), &a); err != nil {
		t.Fatal(err)
	}
	return a, took
}

// fill3698 is the records of a large installation.
func (p *platform3698) fill3698(t *testing.T) {
	t.Helper()
	p.exec(t,
		`INSERT INTO portal_assets (id, owner_id, owner_email, name, description, content_type, s3_bucket, s3_key)
		   SELECT 'a' || n, 'ADMIN', 'admin3698@example.com', 'Weekly figures ' || n, 'Stock and orders of store ' || n, 'text/csv', '', '' FROM generate_series(1, 40000) n`,
		`INSERT INTO portal_collections (id, owner_id, owner_email, name) SELECT 'c' || n, 'ADMIN', 'admin3698@example.com', 'Set of stores ' || n FROM generate_series(1, 5000) n`,
		`INSERT INTO portal_knowledge_pages (id, slug, title, body) SELECT 'k' || n, 'page-' || n, 'How store ' || n || ' counts', repeat('Counting the stock is done each week. ', 40) FROM generate_series(1, 5000) n`,
		`INSERT INTO projects (id, name, description, created_by) SELECT 'prj_' || n, 'Opening of store ' || n, 'Plans and dates.', 'admin3698@example.com' FROM generate_series(1, 2000) n`,
		`INSERT INTO project_members (project_id, email, role, added_by) SELECT id, 'admin3698@example.com', 'lead', 'admin3698@example.com' FROM projects`,
		`INSERT INTO sites (id, name, owner_email, created_by) SELECT 's' || n, 'store-' || n, 'admin3698@example.com', 'admin3698@example.com' FROM generate_series(1, 500) n`,
		`INSERT INTO call_records (event_id, kind, tool_name, purpose) SELECT 'e' || n, 'sql', 'trino_query', 'Read the stock of store ' || n FROM generate_series(1, 60000) n`,
		`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES ('quay', 'ADMIN', 'admin3698@example.com', 'Quayside plan', 'text/csv', '', '')`,
		`INSERT INTO projects (id, name, created_by) VALUES ('prj_quay', 'Quayside', 'admin3698@example.com')`,
		`INSERT INTO project_members (project_id, email, role, added_by) VALUES ('prj_quay', 'admin3698@example.com', 'lead', 'admin3698@example.com')`,
		`ANALYZE`,
	)
}

// TestIssue3698_TheFirstResultsDoNotWaitForTheEmbeddingServer: on the data of a
// large installation the words' matches are there in under a second, whatever
// the embedding server does.
func TestIssue3698_TheFirstResultsDoNotWaitForTheEmbeddingServer(t *testing.T) {
	p := newPlatform3698(t)
	p.fill3698(t)
	for _, server := range []struct {
		name  string
		delay int64
	}{{"works", 0}, {"is busy", int64(8 * time.Second)}, {"does not answer", silent3698}} {
		p.delay.Store(server.delay)
		for _, words := range []string{"quayside", "quay", "store", "weekly figures 77"} {
			// A loaded machine may be slow once, and a source that is slow is
			// left out of the first answer: the quickest of three that every
			// source answered is the platform's own time.
			var took, whole []time.Duration
			var a answer3698
			var failed [][]string
			for range 3 {
				one, d := found3698(t, p.admin, words, "&by=words")
				took = append(took, d)
				if len(one.Failed) > 0 {
					failed = append(failed, one.Failed)
					continue
				}
				a, whole = one, append(whole, d)
			}
			if len(whole) == 0 {
				t.Errorf("%s while the server %s: each of three answers lacks a source: %v", words, server.name, failed)
				continue
			}
			for _, want := range map[string][]string{"quayside": {"projects prj_quay", "assets quay"}, "quay": {"projects prj_quay"}}[words] {
				if !slices.Contains(a.refs(), want) {
					t.Errorf("%s while the server %s found %v", words, server.name, a.refs())
				}
			}
			if best := slices.Min(whole); best > first3698 {
				t.Errorf("%s while the server %s took %s", words, server.name, took)
			}
			t.Logf("%q while the server %s: %s, %d results, without a source: %v", words, server.name, took, len(a.refs()), failed)
		}
	}

	// The full search gives up on the server after its limit, and an agent's
	// says that it compared words.
	start := time.Now()
	out := p.admin.call("search", map[string]any{"intent": "quayside", "limit": 20, "purpose": "Acceptance #3698: a search while nothing is embedded."})
	took := time.Since(start)
	if out["ranking"] != "lexical" || asString(out["ranking_note"]) == "" || took > 12*time.Second {
		t.Errorf("an agent's search took %s and was ranked %v: %v", took, out["ranking"], out["ranking_note"])
	}
	t.Logf("an agent's search while the server does not answer: %s", took)
}

// TestIssue3698_WhatIsCloseInMeaningIsFoundByTheFullSearch: a page that shares
// no word with the question is in the full answer and not in the first.
func TestIssue3698_WhatIsCloseInMeaningIsFoundByTheFullSearch(t *testing.T) {
	p := newPlatform3698(t)
	write := func(title, body string) string {
		status, out := p.admin.rest(http.MethodPost, "/api/v1/portal/knowledge-pages", jsonBody(t, map[string]any{
			"slug": strings.ToLower(strings.ReplaceAll(title, " ", "-")), "title": title, "summary": "", "body": body, "tags": []string{}, "force_new": true,
		}))
		if !succeeded(status) {
			t.Fatalf("writing %s: %d %v", title, status, out)
		}
		return asString(out["id"])
	}
	named := write("Flood gate", "Opened by the harbour office.")
	near := write("Storm barrier", "Storm barrier.")
	const words = "flood gate"
	// Asked of the database: searches go ahead of indexing at the embedding
	// server, so asking the search again and again would hold it up.
	pollUntil(t, "both pages embedded", 5*time.Minute, func() (bool, string) {
		var n int
		err := p.db.QueryRowContext(t.Context(), `SELECT count(DISTINCT page_id) FROM portal_knowledge_page_embedding_chunks WHERE page_id IN ($1, $2)`, named, near).Scan(&n)
		return err == nil && n == 2, fmt.Sprintf("%d of 2 (%v)", n, err)
	})
	first, _ := found3698(t, p.admin, words, "&by=words")
	if first.Ranking != "lexical" || !slices.Contains(first.refs(), "knowledge_pages "+named) || slices.Contains(first.refs(), "knowledge_pages "+near) {
		t.Fatalf("by words: %s %v", first.Ranking, first.refs())
	}
	full, _ := found3698(t, p.admin, words, "")
	at, after := slices.Index(full.refs(), "knowledge_pages "+named), slices.Index(full.refs(), "knowledge_pages "+near)
	if full.Ranking != "hybrid" || at < 0 || after <= at {
		t.Errorf("in full, %s, the page of that name is at %d and the one close in meaning at %d: %v", full.Ranking, at, after, full.refs())
	}
}

// ended3698 waits for the embedding server to see an asker leave.
func (p *platform3698) ended(t *testing.T, before int64, within time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), within)
	defer cancel()
	for p.left.Load() <= before {
		select {
		case <-ctx.Done():
			t.Fatalf("the search still works for nobody after %s", within)
		case <-time.After(20 * time.Millisecond):
		}
	}
}
