package csvcell

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestText(t *testing.T) {
	for in, want := range map[string]string{
		"":                     "",
		"plain":                "plain",
		"a=b":                  "a=b",
		"=HYPERLINK(\"http\")": "'=HYPERLINK(\"http\")",
		"+1":                   "'+1",
		"-1":                   "-1",
		"-12.50":               "-12.50",
		"-1+2":                 "'-1+2",
		"-A1":                  "'-A1",
		"-1\n":                 "'-1\n",
		"@SUM(A1)":             "'@SUM(A1)",
		"\t=1":                 "'\t=1",
		"\r=1":                 "'\r=1",
		"é":                    "é",
	} {
		assert.Equal(t, want, Text(in), "%q", in)
	}
}

func TestServe(t *testing.T) {
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/list", http.NoBody)
	w := httptest.NewRecorder()
	Serve(w, r, "stores", []string{"Name", "Note"}, func(line Line) error { return line("North", "=1+1") })
	assert.Equal(t, "Name,Note\nNorth,'=1+1\n", w.Body.String())
	assert.Equal(t, `attachment; filename="stores.csv"`, w.Header().Get("Content-Disposition"))

	assert.PanicsWithValue(t, http.ErrAbortHandler, func() {
		Serve(httptest.NewRecorder(), r, "stores", []string{"Name"}, func(Line) error { return errors.New("the database is gone") })
	}, "half a file does not end like a whole one")
}

func TestTime(t *testing.T) {
	at := time.Date(2026, 12, 24, 9, 30, 0, 0, time.FixedZone("", 3600))
	assert.Equal(t, "2026-12-24T08:30:00Z", Time(&at))
	assert.Empty(t, Time(nil))
	assert.Empty(t, Time(new(time.Time)))
}
