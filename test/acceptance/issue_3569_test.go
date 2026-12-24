//go:build integration

package acceptance

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

// Acceptance for #3569: the built-in pages answer two connection questions.
// The connection page says the platform encodes a sign-in's password, and its
// examples make a connection that signs in, as written, with a password that
// needs encoding. The application databases page says how someone reads an
// application's tables for a report, and its statements do what it says. The
// servers signed in to are this test's own: no upstream of the dev stack
// takes a login form.
//
// Wire forms: search and fetch take strings. api_invoke_endpoint takes its
// connection, method and path as strings and no body. The connection route
// takes the page's JSON object with the server's address and the secret's
// name written in. No untyped parameter is touched.

const (
	connPage3569  = "platform-adding-a-connection"
	appDBPage3569 = "platform-application-databases"
	purpose3569   = "Acceptance #3569: what the built-in pages answer."
	// password3569 changes under form encoding and under JSON escaping.
	password3569 = `p&s+w%20=r d"\7`
)

// page3569 is a built-in page's text.
func page3569(t *testing.T, c *client, slug string) string {
	t.Helper()
	body := text3576(c.call("fetch", map[string]any{"reference": "mcp:knowledge_page:" + slug, "purpose": purpose3569}))
	if !strings.Contains(body, "\n## ") {
		t.Fatalf("fetch of %s returned no page: %s", slug, body)
	}
	return body
}

// pageID3569 is the id search answers a built-in page with.
func pageID3569(t *testing.T, slug string) string {
	t.Helper()
	var id string
	if err := devDB(t).QueryRowContext(t.Context(), `SELECT id FROM portal_knowledge_pages WHERE slug = $1`, slug).Scan(&id); err != nil {
		t.Fatalf("the id of %s: %v", slug, err)
	}
	return id
}

func TestIssue3569_SearchFindsThePagesAndTheyAnswer(t *testing.T) {
	c := connect(t)
	for _, tc := range []struct {
		intent, slug string
		answers      []string
	}{
		{
			"does the platform encode the password in a login form", connPage3569,
			[]string{"The platform encodes the password for you.", "Store it exactly as it is", "then waits 30 seconds"},
		},
		{
			"let someone query an application's tables", appDBPage3569,
			[]string{
				"## Reports on an application's data", "connector.name=postgresql", "never the application's own login or an owner role",
				"Everyone who can use the connection has that user's access.",
			},
		},
	} {
		found := asJSON(c.call("search", map[string]any{"intent": tc.intent, "sources": []string{"knowledge_pages"}, "purpose": purpose3569}))
		if !strings.Contains(found, pageID3569(t, tc.slug)) {
			t.Errorf("search %q did not return %s: %s", tc.intent, tc.slug, found)
		}
		body := page3569(t, c, tc.slug)
		for _, want := range tc.answers {
			if !strings.Contains(body, want) {
				t.Errorf("%s does not say %q", tc.slug, want)
			}
		}
	}
}

// login3569 is a system with a login: it reads the posted username and
// password as its content type says, and answers a token for the right ones.
type login3569 struct {
	attempts, reads atomic.Int32
	password        string
}

func (l *login3569) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		l.reads.Add(1)
		if r.Header.Get("X-Session") != "t-3569" && r.Header.Get("Authorization") != "Bearer t-3569" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"orders":3569}`)
		return
	}
	l.attempts.Add(1)
	user, password := "", ""
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
		user, password = r.PostFormValue("username"), r.PostFormValue("password")
	} else {
		var body struct{ User, Password string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		user, password = body.User, body.Password
	}
	if user != "platform" || password != l.password {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"token":"t-3569","auth":{"token":"t-3569"}}`)
}

// connectAsWritten3569 saves the page's sign-in example that names secret,
// with only the server's address and the secret's name written in, and the
// secret holding stored.
func connectAsWritten3569(t *testing.T, admin *client, secret, base, stored string) (srv *httptest.Server, l *login3569, conn string) {
	t.Helper()
	l = &login3569{password: password3569}
	srv = httptest.NewServer(http.HandlerFunc(l.serve))
	t.Cleanup(srv.Close)
	stamp := strings.ToLower(unique1579())
	conn, name := "acc-3569-"+stamp, "acc3569_"+stamp
	if status := admin.restJSON(http.MethodPut, "/api/v1/admin/secrets/"+name, map[string]any{
		"description": "Acceptance #3569", "value": stored, "allow_connections": []string{conn}, "allow_personas": []string{},
	}); status != http.StatusCreated {
		t.Fatalf("storing the password: HTTP %d", status)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/admin/secrets/"+name, http.NoBody) })
	example := ""
	for _, b := range blocks2413(page3569(t, admin, connPage3569), "json") {
		if strings.Contains(b, "{{secret:"+secret+"}}") {
			example = b
		}
	}
	if !strings.Contains(example, base) {
		t.Fatalf("the page has no sign-in example with %s at %s", secret, base)
	}
	example = strings.NewReplacer(base, srv.URL, "{{secret:"+secret+"}}", "{{secret:"+name+"}}").Replace(example)
	var body map[string]any
	if err := json.Unmarshal([]byte(example), &body); err != nil {
		t.Fatalf("the page's example is not JSON: %v\n%s", err, example)
	}
	if status := admin.restJSON(http.MethodPut, "/api/v1/admin/connection-instances/api/"+conn, body); status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("saving the page's example: HTTP %d", status)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/admin/connection-instances/api/"+conn, http.NoBody) })
	return srv, l, conn
}

func TestIssue3569_TheSignInExamplesSignInAsWritten(t *testing.T) {
	admin := connect(t)
	for _, tc := range []struct{ name, secret, base string }{
		{"a login form", "orders-portal-password", "https://orders.example.com"},
		{"a JSON login", "warehouse-password", "https://warehouse.example.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, l, conn := connectAsWritten3569(t, admin, tc.secret, tc.base, password3569)
			_, text, err := admin.callRaw("api_invoke_endpoint", map[string]any{"connection": conn, "method": "GET", "path": "/orders", "purpose": purpose3569})
			if err != nil || !strings.Contains(text, "3569") || l.attempts.Load() != 1 || l.reads.Load() != 1 {
				t.Fatalf("the call after sign-in: %v %s (%d sign-ins, %d reads)", err, text, l.attempts.Load(), l.reads.Load())
			}
			quoted, _ := json.Marshal(password3569)
			status, saved := admin.rest(http.MethodGet, "/api/v1/admin/connection-instances/api/"+conn, http.NoBody)
			if status != http.StatusOK {
				t.Fatalf("reading the connection: HTTP %d", status)
			}
			for _, f := range []string{password3569, url.QueryEscape(password3569), strings.Trim(string(quoted), `"`), base64.StdEncoding.EncodeToString([]byte(password3569)), hex.EncodeToString([]byte(password3569))} {
				if strings.Contains(text, f) || strings.Contains(text3576(saved), f) {
					t.Errorf("the call's answer or the saved connection holds the password as %q", f)
				}
				var n int
				if err := devDB(t).QueryRowContext(t.Context(), `SELECT COUNT(*) FROM audit_logs a WHERE a.timestamp > now() - interval '10 minutes' AND position($1 IN row_to_json(a)::text) > 0`, f).Scan(&n); err != nil {
					t.Fatalf("searching the audit log: %v", err)
				}
				if n != 0 {
					t.Errorf("%d audit rows hold the password as %q", n, f)
				}
			}
		})
	}
}

// A password encoded before it is stored is encoded twice and refused, and the
// refused sign-in is not repeated by the next call.
func TestIssue3569_AnEncodedPasswordIsRefusedAndNotTriedAgainAtOnce(t *testing.T) {
	admin := connect(t)
	_, l, conn := connectAsWritten3569(t, admin, "orders-portal-password", "https://orders.example.com", url.QueryEscape(password3569))
	for range 6 {
		_, text, err := admin.callRaw("api_invoke_endpoint", map[string]any{"connection": conn, "method": "GET", "path": "/orders", "purpose": purpose3569})
		if err != nil || strings.Contains(text, `"orders":3569`) {
			t.Fatalf("a password encoded twice signed in: %v %s", err, text)
		}
	}
	// Each replica holds a refused sign-in for itself.
	if n := l.attempts.Load(); n < 1 || n > 2 {
		t.Errorf("six calls made %d sign-ins, want one a replica: the page says a refused one waits 30 seconds", n)
	}
}

func TestIssue3569_TheConnectionKindSaysToStoreThePasswordAsItIs(t *testing.T) {
	admin := connect(t)
	status, kind := admin.rest(http.MethodGet, "/api/v1/admin/connection-kinds/api", http.NoBody)
	if status != http.StatusOK || !strings.Contains(asJSON(kind), "Store the value as it is: the platform escapes it for session_login_content_type.") {
		t.Errorf("GET connection-kinds/api (HTTP %d) does not say it on session_login_secret", status)
	}
}

// The reporting steps do what the page says on the application database's own
// server: the reporting user reads every order through the view, and neither
// reads the table nor writes.
func TestIssue3569_TheReportingStatementsGiveReadsOfTheViewAlone(t *testing.T) {
	c := connect(t)
	stamp := strings.ToLower(unique1579())
	schema, owner, reader := "acc3569_"+stamp, "acc3569_owner_"+stamp, "acc3569_reports_"+stamp
	named := strings.NewReplacer("shop_reports", reader, "SCHEMA shop ", "SCHEMA "+schema+" ", "search_path = shop;", "search_path = "+schema+";")
	step := func(marker string) string {
		for _, b := range blocks2413(strings.ReplaceAll(page3569(t, c, appDBPage3569), "   ", ""), "sql no-run") {
			if strings.Contains(b, marker) {
				return named.Replace(b)
			}
		}
		t.Fatalf("the page has no statement holding %q", marker)
		return ""
	}
	t.Cleanup(func() {
		targetPSQL(t, fmt.Sprintf(`DROP SCHEMA IF EXISTS %s CASCADE; DROP ROLE IF EXISTS %s; DROP ROLE IF EXISTS %s`, schema, reader, owner))
	})
	targetPSQL(t, fmt.Sprintf(`CREATE ROLE %[2]s; CREATE SCHEMA %[1]s AUTHORIZATION %[2]s; SET ROLE %[2]s; SET search_path = %[1]s;
CREATE TABLE orders (id bigint PRIMARY KEY, customer_email text, total numeric, placed_at timestamptz DEFAULT now());
INSERT INTO orders VALUES (1, 'a@example.com', 5), (2, 'b@example.com', 7);
ALTER TABLE orders ENABLE ROW LEVEL SECURITY; ALTER TABLE orders FORCE ROW LEVEL SECURITY;
CREATE POLICY own ON orders USING (customer_email = current_setting('mcp.email', true));
%[3]s`, schema, owner, step("CREATE VIEW order_report")))
	targetPSQL(t, step("CREATE ROLE shop_reports"))
	read := fmt.Sprintf(`SET ROLE %s; SELECT 'rows=' || count(*) FROM %s.order_report`, reader, schema)
	if got := targetPSQL(t, read); !strings.Contains(got, "rows=0") {
		t.Errorf("before the policy the reporting user reads %q, and the page says nothing", got)
	}
	targetPSQL(t, fmt.Sprintf(`SET ROLE %s; SET search_path = %s; %s`, owner, schema, step("CREATE POLICY orders_reports")))
	if got := targetPSQL(t, read); !strings.Contains(got, "rows=2") {
		t.Errorf("with the policy the reporting user reads %q, want both orders", got)
	}
	for what, privilege := range map[string]string{
		"the table":           fmt.Sprintf(`has_table_privilege('%s', '%s.orders', 'SELECT')`, reader, schema),
		"writes to the view":  fmt.Sprintf(`has_table_privilege('%s', '%s.order_report', 'INSERT, UPDATE, DELETE')`, reader, schema),
		"creating in the app": fmt.Sprintf(`has_schema_privilege('%s', '%s', 'CREATE')`, reader, schema),
	} {
		if got := strings.TrimSpace(targetPSQL(t, "SELECT "+privilege)); got != "f" {
			t.Errorf("the reporting user is allowed %s: %q", what, got)
		}
	}
}
