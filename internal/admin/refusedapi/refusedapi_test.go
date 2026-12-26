package refusedapi

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/egressguard"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

type auditLog struct{ events []middleware.AuditEvent }

func (l *auditLog) Log(_ context.Context, e middleware.AuditEvent) error {
	l.events = append(l.events, e)
	return nil
}

func admin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "admin" {
			httpjson.WriteError(w, http.StatusForbidden, "admin access required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func ask(t *testing.T, h *handler, key, address string) (code int, out Result, body string) {
	t.Helper()
	mux := http.NewServeMux()
	register(mux, admin, h)
	raw, err := json.Marshal(Input{Address: address})
	require.NoError(t, err)
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, checkPath, strings.NewReader(string(raw)))
	r.Header.Set("X-API-Key", key)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	}
	return w.Code, out, w.Body.String()
}

func newHandler(explain func(context.Context, string) (egressguard.Verdict, error)) (*handler, *auditLog) {
	log := &auditLog{}
	return &handler{trail: adminchange.Trail{Audit: log}, actor: func(*http.Request) string { return "dana@example.com" }, explain: explain}, log
}

func TestLiteralAddressesAndNames(t *testing.T) {
	h, log := newHandler(egressguard.Explain)
	cases := map[string]string{
		"169.254.169.254":            "169.254.169.254 is blocked. It is a link-local address. Cloud providers use such addresses to provide server credentials. It can only be allowed in the configuration file.",
		"http://10.4.0.9:8080/a?b=c": "10.4.0.9 is blocked. It is in a private network. It can only be allowed in the configuration file.",
		"[::1]:443":                  "::1 is blocked. It is a loopback address of the server. It can only be allowed in the configuration file.",
		"https://DB.cluster.local/x": "db.cluster.local is blocked. It is an internal host name. It can only be allowed in the configuration file.",
		"93.184.215.14":              "93.184.215.14 is not blocked. If the connection still fails, there is another cause.",
	}
	for typed, says := range cases {
		code, got, body := ask(t, h, "admin", typed)
		require.Equal(t, http.StatusOK, code, body)
		assert.Equal(t, says, got.Says, typed)
	}
	require.Len(t, log.events, len(cases))
	assert.Equal(t, "dana@example.com", log.events[0].UserEmail)
	assert.Equal(t, auditTool, log.events[0].ToolName)
}

func TestWhatANameLeadsTo(t *testing.T) {
	h, _ := newHandler(func(_ context.Context, host string) (egressguard.Verdict, error) {
		switch host {
		case "files.exmaple.com":
			return egressguard.Verdict{Host: host}, &net.DNSError{IsNotFound: true}
		case "slow.example.com":
			return egressguard.Verdict{Host: host}, errors.New("lookup slow.example.com on 10.0.0.2:53: i/o timeout")
		case "denied.example.com":
			return egressguard.Verdict{Host: host, Address: "203.0.113.24", Refused: true, Class: egressguard.ClassDenied, Range: "203.0.113.0/24"}, nil
		}
		return egressguard.Verdict{Host: host, Address: "10.4.0.9", Refused: true, Class: egressguard.ClassPrivate, Range: "10.0.0.0/8"}, nil
	})
	_, got, _ := ask(t, h, "admin", "intranet.example.com")
	assert.Equal(t, "intranet.example.com is blocked. It resolves to 10.4.0.9. It is in a private network. It can only be allowed in the configuration file.", got.Says)
	assert.True(t, got.Allowable)
	_, got, _ = ask(t, h, "admin", "denied.example.com")
	assert.Contains(t, got.Says, "It is in the range 203.0.113.0/24, which is always blocked.")
	assert.False(t, got.Allowable)
	_, got, _ = ask(t, h, "admin", "files.exmaple.com")
	assert.True(t, got.NotFound)
	assert.False(t, got.Refused)
	code, _, body := ask(t, h, "admin", "slow.example.com")
	assert.Equal(t, http.StatusServiceUnavailable, code)
	assert.NotContains(t, body, "10.0.0.2")
}

func TestOnlyAnAdministratorMayAsk(t *testing.T) {
	h, log := newHandler(func(context.Context, string) (egressguard.Verdict, error) {
		t.Fatal("nothing is looked up for somebody else")
		return egressguard.Verdict{}, nil
	})
	code, _, _ := ask(t, h, "member", "intranet.example.com")
	assert.Equal(t, http.StatusForbidden, code)
	assert.Empty(t, log.events)
}

func TestNotAnAddress(t *testing.T) {
	h, _ := newHandler(func(context.Context, string) (egressguard.Verdict, error) {
		t.Fatal("nothing is looked up")
		return egressguard.Verdict{}, nil
	})
	for _, typed := range []string{"", "   ", "hello", "300.1.2.3", "a b.example.com", "http://", strings.Repeat("a", 64) + ".example.com", strings.Repeat("a.", 1500)} {
		code, _, body := ask(t, h, "admin", typed)
		assert.Equal(t, http.StatusBadRequest, code, typed)
		assert.Contains(t, body, "This is not a valid address.")
	}
}
