package notifyhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/notification/smtp"
)

// fakePrefsHTTPStore serves the PrefsAPI tests.
type fakePrefsHTTPStore struct {
	prefs  map[string]notification.Prefs
	getErr error
	setErr error
	last   *notification.PrefsUpdate
}

func (f *fakePrefsHTTPStore) Get(_ context.Context, email string) (notification.Prefs, error) {
	if f.getErr != nil {
		return notification.Prefs{}, f.getErr
	}
	if p, ok := f.prefs[email]; ok {
		return p, nil
	}
	return notification.DefaultPrefs(email), nil
}

func (f *fakePrefsHTTPStore) Set(_ context.Context, email string, u notification.PrefsUpdate) (notification.Prefs, error) {
	if f.setErr != nil {
		return notification.Prefs{}, f.setErr
	}
	f.last = &u
	p := notification.DefaultPrefs(email)
	u.Apply(&p)
	return p, nil
}

func prefsTestMux(store notification.PrefsStore, email string) *http.ServeMux {
	api := &PrefsAPI{Store: store, UserEmail: func(*http.Request) string { return email }}
	mux := http.NewServeMux()
	api.Register(mux)
	return mux
}

func doPrefsReq(t *testing.T, mux *http.ServeMux, method string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req := httptest.NewRequestWithContext(context.Background(), method, "/api/v1/portal/notification-prefs", rd)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	return w
}

func TestPrefsAPI_Get_Defaults(t *testing.T) {
	mux := prefsTestMux(&fakePrefsHTTPStore{}, "A@B.io")
	res := doPrefsReq(t, mux, http.MethodGet, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d; want 200", res.Code)
	}
	var got PrefsResponse
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Categories) != len(notification.EmailCategories) {
		t.Fatalf("categories = %v; want every one the page lists", got.Categories)
	}
	for c, m := range got.Categories {
		if m != notification.ModeImmediate {
			t.Errorf("%s defaults to %q", c, m)
		}
	}
	if _, ok := got.Categories[notification.CategoryAccount]; ok {
		t.Error("account email is always sent and has no setting")
	}
}

func TestPrefsAPI_Get_SaysHowLongTheInboxKeeps(t *testing.T) {
	api := &PrefsAPI{Store: &fakePrefsHTTPStore{}, UserEmail: func(*http.Request) string { return "a@b.io" }, InboxRetention: 90 * 24 * time.Hour}
	mux := http.NewServeMux()
	api.Register(mux)
	var got PrefsResponse
	if err := json.Unmarshal(doPrefsReq(t, mux, http.MethodGet, nil).Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.InboxRetentionDays != 90 {
		t.Errorf("inbox_retention_days = %d, want 90", got.InboxRetentionDays)
	}
}

func TestPrefsAPI_Get_Unauthorized(t *testing.T) {
	mux := prefsTestMux(&fakePrefsHTTPStore{}, "")
	if res := doPrefsReq(t, mux, http.MethodGet, nil); res.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d; want 401", res.Code)
	}
}

func TestPrefsAPI_Get_NilUserResolver(t *testing.T) {
	api := &PrefsAPI{Store: &fakePrefsHTTPStore{}}
	mux := http.NewServeMux()
	api.Register(mux)
	if res := doPrefsReq(t, mux, http.MethodGet, nil); res.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d; want 401", res.Code)
	}
}

func TestPrefsAPI_Get_StoreError(t *testing.T) {
	mux := prefsTestMux(&fakePrefsHTTPStore{getErr: context.DeadlineExceeded}, "a@b.io")
	if res := doPrefsReq(t, mux, http.MethodGet, nil); res.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d; want 500", res.Code)
	}
}

func TestPrefsAPI_Put(t *testing.T) {
	store := &fakePrefsHTTPStore{}
	mux := prefsTestMux(store, "A@B.io")
	res := doPrefsReq(t, mux, http.MethodPut, PrefsRequest{Categories: map[string]string{
		notification.CategoryComment: notification.ModeDaily,
		notification.CategoryAlert:   notification.ModeOff,
	}})
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d; want 200 (%s)", res.Code, res.Body.String())
	}
	if store.last == nil || store.last.Categories[notification.CategoryComment] != notification.ModeDaily {
		t.Errorf("store did not receive the update: %+v", store.last)
	}
	var got PrefsResponse
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Categories[notification.CategoryComment] != notification.ModeDaily ||
		got.Categories[notification.CategoryAlert] != notification.ModeOff ||
		got.Categories[notification.CategoryShare] != notification.ModeImmediate {
		t.Errorf("response categories = %v", got.Categories)
	}
}

// TestPrefsAPI_Put_Refusals: a mode or category the page does not offer, and
// account, which is always emailed, are refused with the reason and never
// reach the store.
func TestPrefsAPI_Put_Refusals(t *testing.T) {
	for name, tc := range map[string]struct {
		modes map[string]string
		says  string
	}{
		"weekly":  {map[string]string{notification.CategoryShare: "weekly"}, "must be off, immediate or daily"},
		"account": {map[string]string{notification.CategoryAccount: notification.ModeOff}, "always sent"},
		"unknown": {map[string]string{"fax": notification.ModeOff}, "unknown category"},
	} {
		t.Run(name, func(t *testing.T) {
			store := &fakePrefsHTTPStore{}
			res := doPrefsReq(t, prefsTestMux(store, "a@b.io"), http.MethodPut, PrefsRequest{Categories: tc.modes})
			if res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), tc.says) {
				t.Fatalf("status = %d body %s; want 400 saying %q", res.Code, res.Body.String(), tc.says)
			}
			if store.last != nil {
				t.Error("a refused update reached the store")
			}
		})
	}
}

func TestPrefsAPI_Put_BadBody(t *testing.T) {
	mux := prefsTestMux(&fakePrefsHTTPStore{}, "a@b.io")
	req := httptest.NewRequestWithContext(context.Background(),
		http.MethodPut, "/api/v1/portal/notification-prefs", strings.NewReader("{bad"))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d; want 400", w.Code)
	}
}

func TestPrefsAPI_Put_Unauthorized(t *testing.T) {
	mux := prefsTestMux(&fakePrefsHTTPStore{}, "")
	if res := doPrefsReq(t, mux, http.MethodPut, PrefsRequest{}); res.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d; want 401", res.Code)
	}
}

func TestPrefsAPI_Put_StoreError(t *testing.T) {
	mux := prefsTestMux(&fakePrefsHTTPStore{setErr: context.DeadlineExceeded}, "a@b.io")
	if res := doPrefsReq(t, mux, http.MethodPut, PrefsRequest{}); res.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d; want 500", res.Code)
	}
}

// fakeDeliverySettings serves the SMTP state behind delivery_available. A nil
// smtp with a nil err models the store contract for "never configured" by
// returning smtp.ErrNotFound.
type fakeDeliverySettings struct {
	smtp *smtp.Settings
	err  error
}

func (f *fakeDeliverySettings) Get(context.Context) (*smtp.Settings, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.smtp == nil {
		return nil, smtp.ErrNotFound
	}
	return f.smtp, nil
}

func (*fakeDeliverySettings) Set(context.Context, smtp.Settings, string) error { return nil }

func deliveryTestMux(settings smtp.SettingsStore) *http.ServeMux {
	api := &PrefsAPI{
		Store:     &fakePrefsHTTPStore{},
		Settings:  settings,
		UserEmail: func(*http.Request) string { return "a@b.io" },
	}
	mux := http.NewServeMux()
	api.Register(mux)
	return mux
}

// The preferences page must be able to say that nothing it stores can be
// delivered, without the caller needing the admin-only SMTP endpoint (#1099).
func TestPrefsAPI_DeliveryAvailable(t *testing.T) {
	tests := []struct {
		name     string
		settings smtp.SettingsStore
		want     bool
	}{
		{
			name:     "never configured",
			settings: &fakeDeliverySettings{},
			want:     false,
		},
		{
			name:     "configured but disabled",
			settings: &fakeDeliverySettings{smtp: &smtp.Settings{Enabled: false, Host: "smtp.example.com"}},
			want:     false,
		},
		{
			name:     "enabled with no host",
			settings: &fakeDeliverySettings{smtp: &smtp.Settings{Enabled: true, Host: ""}},
			want:     false,
		},
		{
			name:     "enabled with a host",
			settings: &fakeDeliverySettings{smtp: &smtp.Settings{Enabled: true, Host: "smtp.example.com"}},
			want:     true,
		},
		{
			name:     "no settings store wired",
			settings: nil,
			want:     true,
		},
		{
			name:     "read failure reports available",
			settings: &fakeDeliverySettings{err: context.DeadlineExceeded},
			want:     true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mux := deliveryTestMux(tt.settings)
			for _, method := range []string{http.MethodGet, http.MethodPut} {
				var body any
				if method == http.MethodPut {
					body = map[string]any{"categories": map[string]string{notification.CategoryShare: notification.ModeDaily}}
				}
				res := doPrefsReq(t, mux, method, body)
				if res.Code != http.StatusOK {
					t.Fatalf("%s status = %d (%s)", method, res.Code, res.Body.String())
				}
				var got PrefsResponse
				if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
					t.Fatal(err)
				}
				if got.DeliveryAvailable != tt.want {
					t.Errorf("%s delivery_available = %v; want %v", method, got.DeliveryAvailable, tt.want)
				}
			}
		})
	}
}

// The signal is derived, so the non-admin response must carry no SMTP detail:
// asserted on the encoded shape rather than on the struct fields, because it
// is the wire format a non-admin caller sees.
func TestPrefsAPI_ExposesNoSMTPDetail(t *testing.T) {
	mux := deliveryTestMux(&fakeDeliverySettings{smtp: &smtp.Settings{
		Enabled: true, Host: "smtp.internal.example.com", Port: 2525,
		Username: "mailer@example.com", Password: "s3cret",
		From: "platform@example.com", FromName: "Platform", TLSMode: smtp.TLSModeStartTLS,
		UpdatedBy: "admin@example.com",
	}})
	res := doPrefsReq(t, mux, http.MethodGet, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d", res.Code)
	}

	var fields map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &fields); err != nil {
		t.Fatal(err)
	}
	allowed := []string{"categories", "daily_at", "delivery_available", "inbox_retention_days"}
	for key := range fields {
		if !slices.Contains(allowed, key) {
			t.Errorf("unexpected field %q in the non-admin preferences response", key)
		}
	}
	for _, secret := range []string{
		"smtp.internal.example.com", "2525", "mailer@example.com", "s3cret",
		"platform@example.com", "Platform", smtp.TLSModeStartTLS, "admin@example.com",
	} {
		if strings.Contains(res.Body.String(), secret) {
			t.Errorf("SMTP value %q leaked into the non-admin response: %s", secret, res.Body.String())
		}
	}
}
