package pathtemplate

import (
	"strings"
	"testing"
)

func TestFill(t *testing.T) {
	cases := []struct {
		name     string
		template string
		params   map[string]string
		want     string
		wantErr  string
	}{
		{
			name:     "no placeholders returns unchanged",
			template: "/v1/things",
			params:   nil,
			want:     "/v1/things",
		},
		{
			name:     "single placeholder substituted",
			template: "/v1/users/{id}",
			params:   map[string]string{"id": "123"},
			want:     "/v1/users/123",
		},
		{
			name:     "multiple placeholders substituted",
			template: "/v1/orgs/{org}/users/{id}",
			params:   map[string]string{"org": "acme", "id": "42"},
			want:     "/v1/orgs/acme/users/42",
		},
		{
			name:     "value is URL-path-escaped",
			template: "/v1/files/{name}",
			params:   map[string]string{"name": "a b/c"},
			want:     "/v1/files/a%20b%2Fc",
		},
		{
			// #3123: an email address in path_params is sent with its
			// "@" escaped, so the finished path passes the gateway's
			// refusal of a raw "@".
			name:     "@ in a value is escaped as %40",
			template: "/v1/members/{email}",
			params:   map[string]string{"email": "ana@example.com"},
			want:     "/v1/members/ana%40example.com",
		},
		{
			name:     "/ ? # in a value stay one segment",
			template: "/v1/files/{name}",
			params:   map[string]string{"name": "a/b?c#d@e"},
			want:     "/v1/files/a%2Fb%3Fc%23d%40e",
		},
		{
			name:     "missing required parameter errors",
			template: "/v1/users/{id}",
			params:   nil,
			wantErr:  "missing required path parameter",
		},
		{
			name:     "empty value errors",
			template: "/v1/users/{id}",
			params:   map[string]string{"id": ""},
			wantErr:  "is empty",
		},
		{
			name:     "unknown parameter errors",
			template: "/v1/users/{id}",
			params:   map[string]string{"id": "1", "typo": "x"},
			wantErr:  "not present in the operation path template",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Fill(c.template, c.params)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err = %v; want substring %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != c.want {
				t.Errorf("got %q; want %q", got, c.want)
			}
		})
	}
}

// TestFill_EscapedAtPassesCallerPathCheck proves the
// escaped value passes the same check that refuses a raw "@" written into
// path, and that the raw form is still refused (#3123).
func TestFill_EscapedAtPassesCallerPathCheck(t *testing.T) {
	got, err := Fill("/v1/members/{email}", map[string]string{"email": "ana@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateCallerPath(got); err != nil {
		t.Fatalf("escaped path %q refused: %v", got, err)
	}
	if err := ValidateCallerPath("/v1/members/ana@example.com"); err == nil {
		t.Fatal("a raw @ in path must stay refused")
	}
}

// TestFill_ReportsAllMissing proves the error names
// every unfilled placeholder in one shot so the caller can fix the
// call in a single retry rather than discovering them one at a time.
func TestFill_ReportsAllMissing(t *testing.T) {
	_, err := Fill("/v1/orgs/{org}/users/{id}", nil)
	if err == nil {
		t.Fatal("expected error for missing params")
	}
	for _, want := range []string{"org", "id"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name missing param %q", err.Error(), want)
		}
	}
}

// TestFill_MultiPlaceholderSegment proves a segment
// carrying two placeholders resolves to the two parameter names the
// spec declares. Before the fix the whole segment was taken as one
// placeholder named "latitude},{longitude", which no caller could
// supply, so every such call died with a missing-parameter error
// naming a parameter nobody wrote.
func TestFill_MultiPlaceholderSegment(t *testing.T) {
	cases := []struct {
		name     string
		template string
		params   map[string]string
		want     string
		wantErr  string
	}{
		{
			name:     "two placeholders joined by a comma",
			template: "/points/{latitude},{longitude}",
			params:   map[string]string{"latitude": "37.41", "longitude": "-94.70"},
			want:     "/points/37.41,-94.70",
		},
		{
			name:     "mixed literal and placeholder segments",
			template: "/gridpoints/{office}/{gridX},{gridY}/forecast",
			params:   map[string]string{"office": "EAX", "gridX": "50", "gridY": "60"},
			want:     "/gridpoints/EAX/50,60/forecast",
		},
		{
			name:     "placeholder with a literal suffix",
			template: "/files/{name}.json",
			params:   map[string]string{"name": "report"},
			want:     "/files/report.json",
		},
		{
			name:     "placeholder with a literal prefix",
			template: "/v1/id-{id}",
			params:   map[string]string{"id": "42"},
			want:     "/v1/id-42",
		},
		{
			name:     "each value is escaped in place, the separator is not",
			template: "/points/{latitude},{longitude}",
			params:   map[string]string{"latitude": "a/b", "longitude": "c d"},
			want:     "/points/a%2Fb,c%20d",
		},
		{
			name:     "one of two supplied still reports the other missing",
			template: "/points/{latitude},{longitude}",
			params:   map[string]string{"latitude": "37.41"},
			wantErr:  "missing required path parameter(s): longitude",
		},
		{
			name:     "empty value in a shared segment is refused",
			template: "/points/{latitude},{longitude}",
			params:   map[string]string{"latitude": "37.41", "longitude": ""},
			wantErr:  `path parameter "longitude" is empty`,
		},
		{
			name:     "stray parameter is still a typo guard",
			template: "/points/{latitude},{longitude}",
			params:   map[string]string{"latitude": "1", "longitude": "2", "lat": "3"},
			wantErr:  "not present in the operation path template: lat",
		},
		{
			name:     "degenerate empty braces are literal",
			template: "/v1/{}",
			params:   nil,
			want:     "/v1/{}",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Fill(c.template, c.params)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err = %v; want substring %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != c.want {
				t.Errorf("got %q; want %q", got, c.want)
			}
		})
	}
}

// TestFill_MultiPlaceholderReportsAllMissing proves both
// names in a shared segment are reported at once, matching the
// one-placeholder-per-segment behavior.
func TestFill_MultiPlaceholderReportsAllMissing(t *testing.T) {
	_, err := Fill("/points/{latitude},{longitude}", nil)
	if err == nil {
		t.Fatal("expected error for missing params")
	}
	for _, want := range []string{"latitude", "longitude"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name missing param %q", err.Error(), want)
		}
	}
	// The mangled name the old whole-segment parse produced must not
	// survive anywhere in the message.
	if strings.Contains(err.Error(), "},{") {
		t.Errorf("error %q still names a merged placeholder", err.Error())
	}
}
