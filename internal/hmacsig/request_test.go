package hmacsig

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"
)

func post(t *testing.T, body io.Reader) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://api.example.com/x", body)
	if err != nil {
		t.Fatal(err)
	}
	return req
}

// TestRequestBody signs what is sent: the request still sends every byte after
// its body was read to sign it, twice for one signed again on a retry.
func TestRequestBody(t *testing.T) {
	for name, tt := range map[string]struct {
		body  io.Reader
		want  string
		empty bool
	}{
		"none":                      {nil, "", true},
		"one that opens again":      {strings.NewReader("a=1"), "a=1", false},
		"one that is read once":     {io.MultiReader(strings.NewReader("a="), strings.NewReader("1")), "a=1", false},
		"one read once, of nothing": {io.MultiReader(), "", true},
	} {
		t.Run(name, func(t *testing.T) {
			req := post(t, tt.body)
			for range 2 {
				body, empty, err := RequestBody(req)
				if err != nil {
					t.Fatal(err)
				}
				got, err := io.ReadAll(body)
				if err != nil || string(got) != tt.want || empty != tt.empty {
					t.Errorf("read %q, empty %t, %v; want %q, empty %t", got, empty, err, tt.want, tt.empty)
				}
			}
			if req.Body == nil {
				return
			}
			sent, err := io.ReadAll(req.Body)
			if err != nil || string(sent) != tt.want {
				t.Errorf("sends %q, %v; want %q", sent, err, tt.want)
			}
		})
	}
}

func TestRequestBodyThatCannotBeRead(t *testing.T) {
	gone := errors.New("the file is gone")
	reads := post(t, iotest.ErrReader(gone))
	opens := post(t, strings.NewReader("a"))
	opens.GetBody = func() (io.ReadCloser, error) { return nil, gone }
	for name, req := range map[string]*http.Request{"read": reads, "opened": opens} {
		if _, _, err := RequestBody(req); !errors.Is(err, gone) {
			t.Errorf("one that cannot be %s answers %v", name, err)
		}
	}
}
