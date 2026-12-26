//go:build integration

package acceptance

import (
	"fmt"
	"mime"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Issue #3538: an email says in its subject what happened and who did it, holds
// one button, needs nothing fetched, and says the same as plain text. What a
// person wrote stays text.
//
// Wire forms: the share and the thread take JSON strings. No parameter touched
// admits a second form.

// plain3538 fails unless a mail holds together without a picture or a link of
// its own from another host, and its text part says what its HTML says.
func plain3538(t *testing.T, mail mail2743, says ...string) {
	t.Helper()
	for _, never := range []string{"<script", "<link", `src="http`, "url(", "var(", "@import"} {
		if strings.Contains(mail.html, never) {
			t.Errorf("the email holds %q", never)
		}
	}
	if n := len(regexp.MustCompile(`(?i)<h1`).FindAllString(mail.html, -1)); n != 1 {
		t.Errorf("the email has %d headings", n)
	}
	for _, want := range says {
		if !strings.Contains(mail.html, want) || !strings.Contains(mail.text, want) {
			t.Errorf("%q is not in both parts:\n%.900s", want, mail.text)
		}
	}
}

func TestIssue3538_AShareAndACommentSayWhatHappened(t *testing.T) {
	admin := connect(t)
	p := newPersona2290(t, admin, "3538mail", nil)
	owner := newPerson2906(t, admin, p, "3538o")
	reader := newPerson2906(t, admin, p, "3538r")
	id, name := asset2906(t, owner, "3538", reader.email)

	shared := mailTo2743(t, name, reader.email)
	plain3538(t, shared, name)
	subject, err := new(mime.WordDecoder).DecodeHeader(strings.Join(headerValues2903(shared, "Subject"), ""))
	if err != nil {
		t.Fatalf("the share's subject cannot be read: %v", err)
	}
	if !strings.Contains(subject, "shared") || !strings.Contains(subject, name) {
		t.Errorf("the share's subject is %q", subject)
	}

	said := fmt.Sprintf("acc-3538 %d is it weekly?", time.Now().UnixNano())
	thread2906(t, reader.externalSession, id, said+" <img src=x>")
	mail := mailTo2743(t, name, owner.email)
	plain3538(t, mail, said)
	if strings.Contains(mail.html, "<img src=x") {
		t.Error("what a person wrote is markup in the email")
	}
	if !strings.Contains(mail.html, "Change your notification settings") || !strings.Contains(mail.html, "stop these emails") {
		t.Error("the email does not say how it is stopped")
	}
}
