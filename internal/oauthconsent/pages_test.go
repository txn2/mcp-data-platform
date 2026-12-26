package oauthconsent

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// What a person reads when there is nothing to answer.
func TestPagesWithNothingToAnswer(t *testing.T) {
	for name, c := range map[string]struct {
		draw func(Pages, http.ResponseWriter)
		code int
		says []string
	}{
		"over":        {Pages.Over, http.StatusBadRequest, []string{"The application was not connected", "has expired or was opened in another browser", "start again there."}},
		"no sign-in":  {Pages.NotSignedIn, http.StatusBadRequest, []string{"The application was not connected", "The sign-in was not completed."}},
		"asked wrong": {func(p Pages, w http.ResponseWriter) { p.Wrong(w, `<script>alert(1)</script>`) }, http.StatusBadRequest, []string{"The application sent an invalid request.", "&lt;script&gt;"}},
		"withdrawn":   {Pages.Withdrawn, http.StatusBadRequest, []string{"This connection was removed", "help@example.com"}},
		"our fault": {func(p Pages, w http.ResponseWriter) {
			p.Failed(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/oauth/authorize", http.NoBody), errors.New("dial tcp 10.0.0.7: refused"))
		}, http.StatusInternalServerError, []string{"Sign-in could not be started", "Something went wrong on our side"}},
	} {
		w := httptest.NewRecorder()
		c.draw(pages(), w)
		if w.Code != c.code {
			t.Errorf("%s: %d", name, w.Code)
		}
		says(t, w, c.says...)
		for _, never := range []string{"10.0.0.7", "<script>"} {
			if strings.Contains(w.Body.String(), never) {
				t.Errorf("%s: the page holds %q", name, never)
			}
		}
	}
	w := httptest.NewRecorder()
	Pages{}.Withdrawn(w)
	says(t, w, "Contact an administrator if you still need it.")
}

func TestTheQuestionOfAnAccountWithoutAccess(t *testing.T) {
	says(t, drawn(Question{RedirectURI: "http://localhost:8000/cb", Reach: Reach{Known: true}}), "No name provided", "A program on this computer", "None at the moment, because your account has no access yet.")
	w := drawn(Question{RedirectURI: "shift://cb", Client: strings.Repeat("a", 300)})
	says(t, w, "The application can do everything on your behalf that you can do through an assistant", "An app on this device", strings.Repeat("a", nameLimit)+"…")
}
