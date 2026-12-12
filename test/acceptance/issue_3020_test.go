//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"sync"
	"testing"
)

// Acceptance for #3020: session dedup state is shared by every replica, so a
// table one replica sent a session is not sent again by another.
//
// Wire forms: trino_query takes connection and sql as JSON strings; the
// session's calls go through the deployment's load balancer, which hands
// them to whichever replica it picks.

// instances3020 records the replica that answered each tools/call.
type instances3020 struct {
	mu   sync.Mutex
	last string
	base http.RoundTripper
}

func (r *instances3020) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := r.base.RoundTrip(req)
	if err == nil && req.Method == http.MethodPost {
		if name := res.Header.Get(instanceHeader); name != "" {
			r.mu.Lock()
			r.last = name
			r.mu.Unlock()
		}
	}
	return res, err //nolint:wrapcheck // the transport's own error
}

func (r *instances3020) served() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.last
}

// TestIssue3020_AnotherReplicaDoesNotSendAgain is the ticket's criteria: in
// one session through the balancer, a table sent once is a reference on every
// later call, whichever replica serves it, and its audit row says so.
func TestIssue3020_AnotherReplicaDoesNotSendAgain(t *testing.T) {
	setup := connect(t)
	orders, _ := tables3018(t, setup)
	key := "memory.default." + orders

	rec := &instances3020{base: http.DefaultTransport}
	c := connectVia(t, baseURL(), devAPIKey(), rec, sessionTimeout)

	first := blocks3018(t, c, "SELECT * FROM "+orders)
	if sc := keyed3018(first, "semantic_context"); !strings.Contains(sc, orders) {
		t.Fatalf("call 1: semantic context %s; want %s's", sc, orders)
	}
	sentBy := rec.served()
	others := 0
	for call := 2; call <= 7; call++ {
		got := blocks3018(t, c, "SELECT * FROM "+orders)
		by := rec.served()
		if by != sentBy {
			others++
		}
		if sc := keyed3018(got, "semantic_context"); sc != "" {
			t.Errorf("call %d on %s (call 1 on %s): context sent again: %s", call, by, sentBy, sc)
		}
		if ref := keyed3018(got, "metadata_reference"); !strings.Contains(ref, key) {
			t.Errorf("call %d on %s: metadata_reference %s; want it to name %s", call, by, ref, key)
		}
	}
	if others == 0 {
		t.Fatalf("all 7 calls were served by %s: this criterion needs the balancer to hand the session to a second replica (run `make dev` without DEV_REPLICAS=1)", sentBy)
	}

	rows := audit3018(t, orders, 7)
	for i, row := range rows[1:] {
		if row[0] != "reference" {
			t.Errorf("call %d audit row: %v; want mode reference", i+2, row)
		}
	}
}
