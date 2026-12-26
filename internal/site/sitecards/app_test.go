package sitecards

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/pageframe"
)

const appAddress = "https://orders.pages.example.com/list?a=1"

func instead(a App, r *http.Request, status int, seen Seen) (drew bool, w *httptest.ResponseRecorder) {
	w = httptest.NewRecorder()
	return a.Instead(w, r, status, errors.New("s3://bucket/key"), seen), w
}

// Each refusal of an application has its own page, with its status.
func TestInstead(t *testing.T) {
	a := pages(t).Of("orders")
	for name, c := range map[string]struct {
		status int
		seen   Seen
		says   []string
	}{
		"no page":      {http.StatusNotFound, Seen{}, []string{"Page not found", `href="/"`}},
		"not admitted": {http.StatusForbidden, Seen{Email: "kim@example.com", Other: "/_auth/again"}, []string{"kim@example.com", "This account does not have access to orders.", `href="/_auth/again"`}},
		"unknown":      {http.StatusForbidden, Seen{}, []string{"The account you are signed in with does not have access to orders."}},
		"no sign-in":   {http.StatusForbidden, Seen{NoSignIn: true}, []string{"Sign-in is not available", "help@example.com"}},
		"busy":         {http.StatusTooManyRequests, Seen{}, []string{"is busy", `href="/list?a=1"`}},
		"broken":       {http.StatusBadGateway, Seen{}, []string{"is temporarily unavailable", "Something went wrong on our side", `class="mono"`}},
	} {
		t.Run(name, func(t *testing.T) {
			drew, w := instead(a, ask(http.MethodGet, appAddress), c.status, c.seen)
			assert.True(t, drew)
			assert.Equal(t, c.status, w.Code)
			for _, s := range c.says {
				assert.Contains(t, w.Body.String(), s)
			}
			assert.NotContains(t, w.Body.String(), "bucket", "what broke is told in the log")
		})
	}
	drew, w := instead(a, ask(http.MethodGet, appAddress), http.StatusConflict, Seen{})
	assert.False(t, drew)
	assert.Empty(t, w.Body.String(), "a status without a page is left to the application")
}

// Another account is offered only where there is one to choose.
func TestNoAccessWithoutAnotherAccount(t *testing.T) {
	assert.Empty(t, pages(t).Of("orders").NoAccess("orders.example.com", "kim@example.com", "").Actions)
}

// A program is given its own answer, never a page.
func TestAppAnswersPrograms(t *testing.T) {
	a := pages(t).Of("orders")
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, appAddress, http.NoBody)
	for name, answer := range map[string]func(http.ResponseWriter, func()){
		"refuse": func(w http.ResponseWriter, plain func()) {
			a.Refuse(w, r, http.StatusForbidden, a.NoPage("orders.example.com"), plain)
		},
		"fault": func(w http.ResponseWriter, plain func()) {
			a.Fault(w, r, Failure{http.StatusBadGateway, "reading", errors.New("lost")}, plain)
		},
	} {
		w := httptest.NewRecorder()
		answer(w, func() { http.Error(w, "plain", http.StatusTeapot) })
		assert.Equal(t, http.StatusTeapot, w.Code, name)
		assert.Equal(t, "plain\n", w.Body.String(), name)
	}
}

func TestAppOfNoPages(t *testing.T) {
	var none *Pages
	a := none.Of("orders")
	body := drawn(a.pages, a.NoSignIn("orders.example.com"))
	assert.Contains(t, body, "Contact the person who sent you the address.")
	assert.Empty(t, none.Portal("/sites"))
	assert.Equal(t, "https://data.example.com/sites", pages(t).Portal("/sites"))
	c := a.OnceMore("orders.example.com", "/list")
	assert.NotEmpty(t, c.Heading)
	assert.NotContains(t, drawn(a.pages, c), "this site")
}

func TestRefuse(t *testing.T) {
	p := pages(t)
	w := httptest.NewRecorder()
	p.Refuse(w, ask(http.MethodGet, "http://news.example/a"), http.StatusNotFound, pageframe.Card{Heading: "Not here"}, func() { t.Error("a browser gets the page") })
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Equal(t, "noindex", w.Header().Get("X-Robots-Tag"))
	assert.Equal(t, []string{"Accept", "Sec-Fetch-Dest"}, w.Header().Values("Vary"), "a cache keeps the page and the plain answer apart")
}
