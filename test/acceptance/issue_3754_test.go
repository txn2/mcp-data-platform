//go:build integration

package acceptance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/upstreamauth/awssig/awssigtest"
)

// Acceptance for #3754: a connection with auth_mode aws_sigv4 signs each request
// with an access key, for AWS and for whatever checks the same signature.
//
// AWS is not something the dev stack can run. The dev stack's own SeaweedFS
// checks the same signature, so the criteria read and write files there; the
// rest asks a server in this test that checks a signature by AWS's published
// rules and refuses in AWS's words. It shares no code with the signer.
//
// Wire forms: api_invoke_endpoint's body admits an object and a string of JSON,
// and its query_params takes strings, numbers and lists; the first criterion
// sends both forms of the body and each form of a value as literal params. The
// admin API takes one JSON object per route.

const (
	issue3754Purpose = "Acceptance for #3754: a request signed for AWS."
	issue3754KeyID   = "AKIDACCEPTANCE3754"
	issue3754Secret  = "acc3754/K7MDENG+bPxRfiCYacceptance3754key"
)

func issue3754Service(t *testing.T) (*awssigtest.Service, string) {
	t.Helper()
	s := &awssigtest.Service{Region: "eu-central-1", Name: "execute-api", KeyID: issue3754KeyID, Secret: issue3754Secret, Then: func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"path": r.RequestURI, "body": string(body), "authorization": r.Header.Get("Authorization")})
	}}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	return s, srv.URL
}

func issue3754Config(base string) map[string]any {
	return map[string]any{
		"base_url": base, "auth_mode": "aws_sigv4", "aws_region": "eu-central-1", "aws_service": "execute-api",
		"aws_access_key_id": issue3754KeyID, "aws_secret_access_key": issue3754Secret,
		"connect_timeout": "5s", "call_timeout": "20s", "trust_level": "untrusted",
	}
}

func (c *client) invoked3754(conn string, args map[string]any) map[string]any {
	c.t.Helper()
	call := map[string]any{"connection": conn, "purpose": issue3754Purpose}
	for k, v := range args {
		call[k] = v
	}
	return c.call("api_invoke_endpoint", call)
}

func TestIssue3754_ARequestIsSignedAsAWSChecksIt(t *testing.T) {
	c := connect(t)
	service, base := issue3754Service(t)
	conn := c.connected("api", "acc3754", issue3754Config(base))
	calls := []map[string]any{
		{"method": "POST", "path": "/v1/orders", "body": map[string]any{"name": "Zürich, 5 €", "lines": []int{1, 2}}},
		{"method": "POST", "path": "/v1/orders", "body": `{"name":"Zürich, 5 €","lines":[1,2]}`},
		{"method": "GET", "path": "/v1/orders", "query_params": map[string]any{"where": "a b/c+d", "limit": 10, "tag": []string{"b", "a"}, "page[size]": "5", "pageToken": "x=="}},
		{"method": "GET", "path": "/v1/files/a%2Fb%20c/caf%C3%A9"},
	}
	for _, call := range calls {
		if out := c.invoked3754(conn, call); out["status"] != float64(http.StatusOK) {
			t.Errorf("%v: %v", call, out)
		}
	}
	if said := service.Refused(); len(said) > 0 {
		t.Errorf("refused: %v", said)
	}
	if n := len(service.Accepted()); n != len(calls) {
		t.Errorf("%d of %d requests arrived", n, len(calls))
	}
}

// The dev stack's file store is not a stand-in: it refuses a request whose
// signature is wrong, which the last part proves.
func TestIssue3754_TheFileStoreTakesTheSignature(t *testing.T) {
	c := connect(t)
	port := os.Getenv("DEV_S3_PORT")
	if port == "" {
		port = "9000"
	}
	config := with(issue3754Config("http://localhost:"+port), map[string]any{
		"aws_service": "s3", "aws_region": "us-east-1", "aws_access_key_id": "dev-access-key", "aws_secret_access_key": "dev-secret-key",
	})
	conn := c.connected("api", "acc3754-store", config)
	path := "/" + devBusinessBucket + "/acc3754/" + unique1579() + "%20a%2Bb.json"
	c.t.Cleanup(func() {
		_, _, _ = c.callRaw("api_invoke_endpoint", map[string]any{"connection": conn, "method": "DELETE", "path": path, "purpose": issue3754Purpose})
	})
	if out := c.invoked3754(conn, map[string]any{"method": "PUT", "path": path, "body": map[string]any{"n": 1}}); out["status"] != float64(http.StatusOK) {
		t.Fatalf("writing a file: %v", out)
	}
	if out := c.invoked3754(conn, map[string]any{"method": "GET", "path": path}); out["status"] != float64(http.StatusOK) || !strings.Contains(fmt.Sprint(out["body"]), "n") {
		t.Errorf("reading it: %v", out)
	}
	list := c.invoked3754(conn, map[string]any{"method": "GET", "path": "/" + devBusinessBucket, "query_params": map[string]any{"list-type": 2, "prefix": "acc3754/"}})
	if list["status"] != float64(http.StatusOK) {
		t.Errorf("listing the files: %v", list)
	}
	wrong := c.connected("api", "acc3754-wrong", with(config, map[string]any{"aws_secret_access_key": "another"}))
	if out := c.invoked3754(wrong, map[string]any{"method": "GET", "path": path}); out["status"] != float64(http.StatusForbidden) {
		t.Errorf("a wrong key reads the file: %v", out)
	}
}

// One byte of the body is changed between the platform and the service.
func TestIssue3754_ARequestChangedOnTheWayIsRefused(t *testing.T) {
	c := connect(t)
	service, base := issue3754Service(t)
	target, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	change := false
	between := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if change {
			body = bytes.Replace(body, []byte("1"), []byte("2"), 1)
		}
		out := r.Clone(r.Context())
		out.RequestURI = ""
		out.URL.Scheme, out.URL.Host = target.Scheme, target.Host
		out.Body, out.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
		resp, err := http.DefaultTransport.RoundTrip(out)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer func() { _ = resp.Body.Close() }()
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	t.Cleanup(between.Close)
	conn := c.connected("api", "acc3754-between", issue3754Config(between.URL))
	send := map[string]any{"method": "POST", "path": "/v1/orders", "body": map[string]any{"n": 1}}
	if out := c.invoked3754(conn, send); out["status"] != float64(http.StatusOK) {
		t.Fatalf("unchanged: %v", out)
	}
	change = true
	if out := c.invoked3754(conn, send); out["status"] == float64(http.StatusOK) {
		t.Errorf("a changed request was taken: %v", out)
	}
	if len(service.Accepted()) != 1 || len(service.Refused()) != 1 {
		t.Errorf("accepted %d, refused %v", len(service.Accepted()), service.Refused())
	}
}

func TestIssue3754_AScriptCallsAndSeesNoKey(t *testing.T) {
	c := connect(t)
	_, base := issue3754Service(t)
	conn := c.connected("api", "acc3754-script", issue3754Config(base))
	_, name := c.automation("acc3754", fmt.Sprintf(`def main():
    """Asks a service that checks AWS signatures, and hands back all it answers."""
    res = platform.call("api_invoke_endpoint", {
        "connection": %q, "method": "GET", "path": "/v1/orders", "purpose": %q,
    })
    platform.result({"answer": res})
`, conn, issue3754Purpose), nil, nil)
	id := c.ran(name, "succeeded", nil)
	run := fmt.Sprint(c.call("manage_script", map[string]any{"command": "get_run", "run_id": id}))
	if !strings.Contains(run, "/v1/orders") {
		t.Fatalf("the run holds no answer: %s", run)
	}
	if strings.Contains(run, issue3754Secret) || strings.Contains(run, "Signature=") && !strings.Contains(run, "Signature=[REDACTED") {
		t.Errorf("the run holds the key or a signature: %s", run)
	}
}

func TestIssue3754_ACallerSetsNoSigningHeader(t *testing.T) {
	c := connect(t)
	service, base := issue3754Service(t)
	conn := c.connected("api", "acc3754-headers", issue3754Config(base))
	for _, name := range []string{"Authorization", "X-Amz-Date", "x-amz-content-sha256", "X-Amz-Security-Token"} {
		_, said, err := c.callRaw("api_invoke_endpoint", map[string]any{
			"connection": conn, "method": "GET", "path": "/v1/orders", "headers": map[string]string{name: "x"}, "purpose": issue3754Purpose,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(said, "reserved") {
			t.Errorf("%s: %s", name, said)
		}
	}
	if len(service.Accepted())+len(service.Refused()) > 0 {
		t.Error("a refused call reached the service")
	}
	status, out := c.rest(http.MethodPut, adminInstances+"api/"+conn, jsonBody(t, map[string]any{
		"config": with(issue3754Config(base), map[string]any{"static_headers": map[string]any{"X-Amz-Date": "x"}}),
	}))
	if status != http.StatusBadRequest {
		t.Errorf("a fixed signing header was saved: %d %v", status, out)
	}

	// A service such as DynamoDB takes the name of its operation in a header.
	c.invoked3754(conn, map[string]any{
		"method": "POST", "path": "/", "headers": map[string]string{"X-Amz-Target": "Orders_20260101.ListOrders"}, "body": map[string]any{"limit": 1},
	})
	got := service.Accepted()
	if len(got) != 1 || got[0].Header.Get("X-Amz-Target") != "Orders_20260101.ListOrders" || !strings.Contains(got[0].Header.Get("Authorization"), "x-amz-target") {
		t.Errorf("the operation did not arrive signed: accepted %d, refused %v", len(got), service.Refused())
	}
}

func TestIssue3754_TheSecretKeyIsNowhere(t *testing.T) {
	c := connect(t)
	service, base := issue3754Service(t)
	conn := c.connected("api", "acc3754-secret", issue3754Config(base))
	answer := fmt.Sprint(c.invoked3754(conn, map[string]any{"method": "GET", "path": "/v1/echo-3754"}))
	sent := service.Accepted()
	if len(sent) != 1 {
		t.Fatalf("%d requests arrived: %v", len(sent), service.Refused())
	}
	_, signature, _ := strings.Cut(sent[0].Header.Get("Authorization"), "Signature=")
	never := func(where, text string) {
		t.Helper()
		if strings.Contains(text, issue3754Secret) {
			t.Errorf("%s holds the secret key", where)
		}
		if strings.Contains(text, signature) {
			t.Errorf("%s holds the signature", where)
		}
	}
	never("the answer, which repeats the request", answer)
	for _, path := range []string{adminInstances + "api/" + conn, adminInstances + "api/" + conn + "/state", "/api/v1/admin/config/export"} {
		_, out := c.rest(http.MethodGet, path, http.NoBody)
		never(path, fmt.Sprint(out))
	}
	_, saved := c.rest(http.MethodGet, adminInstances+"api/"+conn, http.NoBody)
	config, _ := saved["config"].(map[string]any)
	if config["aws_secret_access_key"] != placeholder || config["aws_access_key_id"] != issue3754KeyID {
		t.Errorf("the connection reads back as %v", config)
	}

	db := devDB(t)
	var stored string
	if err := db.QueryRow(`SELECT config::text FROM connection_instances WHERE kind = 'api' AND name = $1`, conn).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	never("the database", stored)
	if !strings.Contains(stored, "enc:") {
		t.Errorf("the key is not encrypted: %s", stored)
	}
	recorded(t, "api_invoke_endpoint", "/v1/echo-3754", issue3754Secret)
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM audit_logs a WHERE a::text LIKE '%' || $1 || '%' OR a::text LIKE '%' || $2 || '%'`, issue3754Secret, signature).Scan(&n); err != nil || n > 0 {
		t.Errorf("%d audit records hold the key or the signature: %v", n, err)
	}
}

func TestIssue3754_TheTestTellsWhatIsWrong(t *testing.T) {
	c := connect(t)
	_, base := issue3754Service(t)
	free := "acc3754-" + unique1579()
	right := with(issue3754Config(base), map[string]any{"probe_path": "/v1/orders"})
	stateIs(t, "the right settings", c.tried("api", free, right), "works")
	for setting, c2 := range map[string]struct{ value, says string }{
		"aws_secret_access_key": {"another-secret-key", "aws_secret_access_key does not match"},
		"aws_region":            {"us-east-1", "aws_region is not the region"},
		"aws_service":           {"sqs", "aws_service is not the name"},
		"aws_access_key_id":     {"AKIDOTHER", "does not know aws_access_key_id"},
	} {
		out := c.tried("api", free, with(right, map[string]any{setting: c2.value}))
		stateIs(t, setting, out, "refused")
		if !strings.Contains(fmt.Sprint(out["detail"]), c2.says) {
			t.Errorf("%s: %v", setting, out)
		}
		if strings.Contains(fmt.Sprint(out), "another-secret-key") {
			t.Errorf("the test shows the key: %v", out)
		}
	}
	c.notStored("api", free)
}

func TestIssue3754_TheKeyNamesAStoredSecret(t *testing.T) {
	c := connect(t)
	service, base := issue3754Service(t)
	conn := "acc3754-" + unique1579()
	secret := issue2066Secret(t, c, conn, issue3754Secret)
	path := adminInstances + "api/" + conn
	t.Cleanup(func() { c.rest(http.MethodDelete, path, http.NoBody) })
	config := with(issue3754Config(base), map[string]any{"aws_secret_access_key": "{{secret:" + secret + "}}"})
	if status, out := c.rest(http.MethodPut, path, jsonBody(t, map[string]any{"config": config})); status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("saving: %d %v", status, out)
	}
	if out := c.invoked3754(conn, map[string]any{"method": "GET", "path": "/v1/orders"}); out["status"] != float64(http.StatusOK) {
		t.Errorf("a stored key: %v, %v", out, service.Refused())
	}
}
