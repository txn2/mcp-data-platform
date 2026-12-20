package resourcelayer

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// The guard and the first two tests below were contributed in #3120: they
// register a resource whose address carries an invalid escape, which the SDK
// panics on in AddResource, and expect a plain return (#3119).

// captureLog sends the default logger to a buffer for the test's length.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

// nativeURIs lists the URIs in server's native resource list, read by a real
// client over an in-memory transport.
func nativeURIs(t *testing.T, server *mcp.Server) []string {
	t.Helper()
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "v0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	res, err := cs.ListResources(ctx, nil)
	if err != nil {
		t.Fatalf("list resources: %v", err)
	}
	out := make([]string, 0, len(res.Resources))
	for _, r := range res.Resources {
		out = append(out, r.URI)
	}
	return out
}

// TestRegisterSkipsURIThatWouldPanicTheSDK: registering a resource filed
// under an address url.Parse refuses returns without panicking, logs one
// sanitized line, and leaves the resource out of the native list.
func TestRegisterSkipsURIThatWouldPanicTheSDK(t *testing.T) {
	logs := captureLog(t)
	h := &Handle{}
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "v0"}, nil)
	res := &resource.Resource{
		URI:         "mcp://persona/p/webhooks/mail/attachments/2019-07-04/h/Top 10% on FB\n\x1b[31m.png",
		DisplayName: "Top 10% on FB.png",
		MIMEType:    "image/png",
	}
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Register panicked on an unparseable URI: %v", r)
		}
	}()
	h.Register(server, res)

	out := logs.String()
	if n := strings.Count(out, "skipping a resource whose URI the SDK would refuse"); n != 1 {
		t.Fatalf("want one skip line, got %d:\n%s", n, out)
	}
	if strings.Count(out, "\n") != 1 || strings.Contains(out, "\x1b") {
		t.Fatalf("the skip line carries a control character from the name:\n%q", out)
	}
	if got := nativeURIs(t, server); len(got) != 0 {
		t.Fatalf("an unparseable address reached the native list: %v", got)
	}
}

// TestRegisterKeepsParseableURI: an ordinary address is registered as before,
// and a long one is still registered (only its log form is bounded).
func TestRegisterKeepsParseableURI(t *testing.T) {
	h := &Handle{}
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "v0"}, nil)
	plain := "mcp://persona/p/webhooks/mail/attachments/2019-07-04/h/top-10-on-fb.png"
	long := "mcp://persona/p/" + strings.Repeat("x", 300) + ".png"
	h.Register(server, &resource.Resource{URI: plain, DisplayName: "top-10-on-fb.png", MIMEType: "image/png"})
	h.Register(server, &resource.Resource{URI: long, DisplayName: "x", MIMEType: "image/png"})
	got := strings.Join(nativeURIs(t, server), " ")
	if !strings.Contains(got, plain) || !strings.Contains(got, long) {
		t.Fatalf("native list = %q, want both addresses", got)
	}
}

// A read of a registered file that the middleware did not serve answers in
// the words of an address with nothing at it: that the file is registered is
// not told (#3191).
func TestRegisteredReadSaysNoMoreThanAnAbsentOne(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	newTestHandle(&countingStore{}).Register(server, &resource.Resource{URI: "mcp://user/bob/x/a.csv", DisplayName: "A"})
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	if _, err := server.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "v0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	_, hidden := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "mcp://user/bob/x/a.csv"})
	_, absent := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "mcp://user/bob/x/b.csv"})
	if hidden == nil || absent == nil {
		t.Fatalf("registered: %v, absent: %v, want both refused", hidden, absent)
	}
	if got := strings.ReplaceAll(hidden.Error(), "a.csv", "b.csv"); got != absent.Error() {
		t.Errorf("registered file answers %q, absent one %q", hidden, absent)
	}
}
