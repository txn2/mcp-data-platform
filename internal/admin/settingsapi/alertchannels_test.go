package settingsapi

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/notification/notifyalert"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptalert"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// fakeScriptRunAlert models the real store: unwritten reads as ErrNotFound.
type fakeScriptRunAlert struct {
	settings *scriptalert.Settings
	getErr   error
	setErr   error
}

func (f *fakeScriptRunAlert) Get(context.Context) (*scriptalert.Settings, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	if f.settings == nil {
		return nil, scriptalert.ErrNotFound
	}
	clone := *f.settings
	return &clone, nil
}

func (f *fakeScriptRunAlert) Set(_ context.Context, s scriptalert.Settings, _ string) error {
	if f.setErr != nil {
		return f.setErr
	}
	f.settings = &s
	return nil
}

// opsChannelStore holds one channel, ops.
func opsChannelStore() *fakeChannels {
	return newFakeChannels(notification.Channel{
		Name: "ops", Kind: notification.ChannelKindMattermost, Enabled: true,
		Mode: notification.ChannelModeImmediate, Connection: "c", Target: "T",
	})
}

// recipientsChecker checks against the ops channel and the ops persona,
// whose one member is ana@example.com.
func recipientsChecker(t *testing.T) RecipientChecker {
	t.Helper()
	enq := notification.NewEnqueuer(nil, nil, notification.DailyAt{Hour: 13})
	t.Cleanup(enq.Close)
	return notifyalert.New(opsChannelStore(), enq, notifyalert.Personas{
		Known:   func(name string) bool { return name == "ops" },
		Members: func(context.Context, string) []string { return []string{"ana@example.com"} },
	})
}

// recipientsOfBody reads the recipients a settings response carries.
func recipientsOfBody(t *testing.T, body []byte) notification.Routing {
	t.Helper()
	var v struct {
		Recipients *notification.Routing `json:"recipients"`
	}
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatal(err)
	}
	if v.Recipients == nil {
		t.Fatalf("no recipients in %s", body)
	}
	return *v.Recipients
}

// TestAlertRecipients_EveryWireForm is #2909's wire forms on every alert
// route that merges: people, personas and channels each sent as a one-item
// list (stored, normalized), absent (the stored list kept) and an empty list
// (cleared to []), and a persona or channel that does not exist refused.
func TestAlertRecipients_EveryWireForm(t *testing.T) {
	routes := []struct {
		name string
		path string
		cfg  func() Config
		body map[string]any
	}{
		{"review queue", reviewAlertPath, func() Config { return Config{ReviewAlert: &fakeReviewAlert{}} }, map[string]any{"enabled": true, "oldest_pending_days": 30}},
		{"approvals", approvalAlertPath, func() Config { return Config{ApprovalAlert: &fakeReviewAlert{}} }, map[string]any{"enabled": true, "oldest_pending_days": 30}},
		{"connection", connAlertPath, func() Config { return Config{ConnectionAlert: &fakeConnAlert{}} }, map[string]any{"enabled": true}},
		{"scheduled run", scriptRunAlertPath, func() Config { return Config{ScriptRunAlert: &fakeScriptRunAlert{}} }, map[string]any{}},
		{"storage", storagePath, func() Config { return Config{Storage: &fakeStorage{}} }, map[string]any{"history_days": 90}},
		{"webhook", webhookAlertPath, func() Config { return Config{WebhookAlert: &fakeWebhookAlert{}} }, map[string]any{"not_reporting_seconds": 60}},
	}
	lists := []struct {
		key, one, want, missing string
		of                      func(notification.Routing) []string
	}{
		{"people", "Ana <ANA@example.com>", "ana@example.com", "not-an-address", func(r notification.Routing) []string { return r.People }},
		{"personas", " ops ", "ops", "no-such-persona", func(r notification.Routing) []string { return r.Personas }},
		{"channels", " ops ", "ops", "no-such-channel", func(r notification.Routing) []string { return r.Channels }},
	}
	for _, rt := range routes {
		for _, l := range lists {
			t.Run(rt.name+"/"+l.key, func(t *testing.T) {
				cfg := rt.cfg()
				cfg.Channels, cfg.Recipients, cfg.Mutable = opsChannelStore(), recipientsChecker(t), true
				mux := testMux(cfg)
				with := func(list any) map[string]any {
					out := maps.Clone(rt.body)
					if list != nil {
						out["recipients"] = map[string]any{l.key: list}
					}
					return out
				}

				res := doJSON(t, mux, http.MethodPut, rt.path, with([]string{l.one}))
				if got := l.of(recipientsOfBody(t, res.Body.Bytes())); res.Code != http.StatusOK || len(got) != 1 || got[0] != l.want {
					t.Fatalf("one item: %d %s", res.Code, res.Body.String())
				}
				res = doJSON(t, mux, http.MethodPut, rt.path, with(nil))
				if got := l.of(recipientsOfBody(t, res.Body.Bytes())); res.Code != http.StatusOK || len(got) != 1 || got[0] != l.want {
					t.Fatalf("absent did not keep the stored list: %d %s", res.Code, res.Body.String())
				}
				res = doJSON(t, mux, http.MethodPut, rt.path, with([]string{}))
				if got := l.of(recipientsOfBody(t, res.Body.Bytes())); res.Code != http.StatusOK || got == nil || len(got) != 0 {
					t.Fatalf("empty did not clear the list to []: %d %s", res.Code, res.Body.String())
				}
				res = doJSON(t, mux, http.MethodPut, rt.path, with([]string{l.missing}))
				if res.Code != http.StatusBadRequest {
					t.Fatalf("%s was accepted: %d %s", l.missing, res.Code, res.Body.String())
				}
				res = doJSON(t, mux, http.MethodGet, rt.path, nil)
				if got := recipientsOfBody(t, res.Body.Bytes()); res.Code != http.StatusOK || got.People == nil || got.Personas == nil || got.Channels == nil {
					t.Fatalf("GET: %d %s", res.Code, res.Body.String())
				}
			})
		}
	}
}

func TestAlertChannels_FailuresAndModes(t *testing.T) {
	broken := newFakeChannels()
	broken.getErr = errors.New("db down")
	mux := testMux(Config{ScriptRunAlert: &fakeScriptRunAlert{}, Channels: broken, Mutable: true})
	if res := doJSON(t, mux, http.MethodPut, scriptRunAlertPath, map[string]any{"recipients": map[string]any{"channels": []string{"ops"}}}); res.Code != http.StatusInternalServerError {
		t.Errorf("a channel store failure: %d", res.Code)
	}
	noStore := testMux(Config{ScriptRunAlert: &fakeScriptRunAlert{}, Mutable: true})
	if res := doJSON(t, noStore, http.MethodPut, scriptRunAlertPath, map[string]any{"recipients": map[string]any{"channels": []string{"ops"}}}); res.Code != http.StatusBadRequest {
		t.Errorf("a channel named with no channel store: %d", res.Code)
	}
	if res := doJSON(t, noStore, http.MethodPut, scriptRunAlertPath, map[string]any{"recipients": map[string]any{"personas": []string{"ops"}}}); res.Code != http.StatusBadRequest {
		t.Errorf("a persona named with no checker: %d", res.Code)
	}
	if res := doJSON(t, noStore, http.MethodPut, scriptRunAlertPath, map[string]any{"recipients": map[string]any{"channels": "ops"}}); res.Code != http.StatusBadRequest {
		t.Errorf("a string where a list belongs: %d", res.Code)
	}
	if res := doJSON(t, noStore, http.MethodPut, scriptRunAlertPath, map[string]any{"channels": []string{"ops"}}); res.Code != http.StatusBadRequest {
		t.Errorf("the old top-level channels list: %d", res.Code)
	}
	many := make([]string, 11)
	for i := range many {
		many[i] = string(rune('a' + i))
	}
	if res := doJSON(t, noStore, http.MethodPut, scriptRunAlertPath, map[string]any{"recipients": map[string]any{"channels": many}}); res.Code != http.StatusBadRequest {
		t.Errorf("too many channels: %d", res.Code)
	}
	unreadable := testMux(Config{ScriptRunAlert: &fakeScriptRunAlert{getErr: errors.New("db down")}, Mutable: true})
	if res := doJSON(t, unreadable, http.MethodGet, scriptRunAlertPath, nil); res.Code != http.StatusInternalServerError {
		t.Errorf("GET with an unreadable store: %d", res.Code)
	}
	if res := doJSON(t, unreadable, http.MethodPut, scriptRunAlertPath, map[string]any{}); res.Code != http.StatusInternalServerError {
		t.Errorf("PUT absent with an unreadable store: %d", res.Code)
	}
	unwritable := testMux(Config{ScriptRunAlert: &fakeScriptRunAlert{setErr: errors.New("db down")}, Mutable: true})
	if res := doJSON(t, unwritable, http.MethodPut, scriptRunAlertPath, map[string]any{"recipients": map[string]any{"channels": []string{}}}); res.Code != http.StatusInternalServerError {
		t.Errorf("PUT with an unwritable store: %d", res.Code)
	}
	fileMode := testMux(Config{ScriptRunAlert: &fakeScriptRunAlert{}})
	if res := doJSON(t, fileMode, http.MethodPut, scriptRunAlertPath, map[string]any{}); res.Code != http.StatusMethodNotAllowed {
		t.Errorf("file config mode: %d", res.Code)
	}
	if res := doJSON(t, testMux(Config{}), http.MethodGet, scriptRunAlertPath, nil); res.Code == http.StatusOK {
		t.Error("the route answered with no store")
	}
	reviewBroken := testMux(Config{ReviewAlert: &fakeReviewAlert{getErr: errors.New("db down")}, Mutable: true})
	if res := doJSON(t, reviewBroken, http.MethodPut, reviewAlertPath, map[string]any{"enabled": true}); res.Code != http.StatusInternalServerError {
		t.Errorf("review PUT absent with an unreadable store: %d", res.Code)
	}
	connBroken := testMux(Config{ConnectionAlert: &fakeConnAlert{getErr: errors.New("db down")}, Mutable: true})
	if res := doJSON(t, connBroken, http.MethodPut, connAlertPath, map[string]any{"enabled": true}); res.Code != http.StatusInternalServerError {
		t.Errorf("connection PUT absent with an unreadable store: %d", res.Code)
	}
}
