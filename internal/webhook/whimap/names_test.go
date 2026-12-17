package whimap

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
)

// keptFiles is a Files that keeps every File it is handed, so a test can read
// the name each attachment was filed under beside the name it arrived with.
type keptFiles struct {
	*fakes
	kept []File
}

func (k *keptFiles) PutFile(ctx context.Context, src whsource.Source, f File) (uri, id string, err error) {
	k.kept = append(k.kept, f)
	return k.fakes.PutFile(ctx, src, f)
}

// hostileNames is #3119's message: attachments whose names a sender chose to
// make an address url.Parse refuses, a non-Latin name, two names that make
// one address, a name with nothing safe in it and an executable.
var hostileNames = mail(
	"Authentication-Results: "+mx+"; dkim=pass header.d=vendor.example",
	"From: Vendor AP <ap@vendor.example>", "To: platform@acme.example", "Subject: Names",
	"Date: Tue, 20 Oct 2026 09:00:00 +0000", "Message-ID: <names-1@vendor.example>",
	`Content-Type: multipart/mixed; boundary="b"`, "",
	"--b", "Content-Type: text/plain", "", "See attached.",
	"--b", `Content-Type: image/png`, `Content-Disposition: attachment; filename="Top 10% on FB.png"`, "", "p1",
	"--b", `Content-Type: image/png`, `Content-Disposition: attachment; filename="a%zz.png"`, "", "p2",
	"--b", `Content-Type: application/pdf`, `Content-Disposition: attachment; filename="x y#z?.pdf"`, "", "p3",
	"--b", `Content-Type: application/pdf`, `Content-Disposition: attachment; filename*=UTF-8''%D0%BE%D1%82%D1%87%D1%91%D1%82.pdf`, "", "p4",
	"--b", `Content-Type: image/png`, `Content-Disposition: attachment; filename="top-10-on-fb.png"`, "", "p5",
	"--b", `Content-Type: text/plain`, `Content-Disposition: attachment; filename="%%%.txt"`, "", "p6",
	"--b", `Content-Type: application/octet-stream`, `Content-Disposition: attachment; filename="Setup.EXE"`, "", "p7",
	"--b--",
)

// TestPoll_HostileAttachmentNamesFileAtSafeAddresses is #3119 at the unit:
// each attachment is filed under its name made safe as an upload's is, at an
// address url.Parse accepts, with the name it arrived with kept beside it;
// two names that make one address stay two files; an executable is listed
// with the reason it was not stored.
func TestPoll_HostileAttachmentNamesFileAtSafeAddresses(t *testing.T) {
	srv := startServer(t, hostileNames)
	src := srv.source("app-pw")
	k := &keptFiles{fakes: newFakes(src)}
	p := New(Config{
		Sources: k.fakes, Objects: k.fakes, Bucket: "resources", Recorder: k.fakes, RawWindows: k.fakes, Marks: k.fakes, Files: k,
		Lock: k.lock, Replica: "r1",
	})
	require.NoError(t, p.Poll(context.Background(), src))

	filed := map[string]string{}
	for _, f := range k.kept {
		filed[f.Given] = f.Name
	}
	assert.Equal(t, map[string]string{
		"Top 10% on FB.png": "top-10-on-fb.png",
		"a%zz.png":          "azz.png",
		"x y#z?.pdf":        "x-yz.pdf",
		"отчёт.pdf":         "отчёт.pdf",
		"top-10-on-fb.png":  "top-10-on-fb-2.png",
		"%%%.txt":           "attachment.txt",
	}, filed)

	evs := k.events(t)
	require.Len(t, evs, 1)
	var pl Payload
	require.NoError(t, json.Unmarshal(evs[0].Payload, &pl))
	require.Len(t, pl.Attachments, 7)
	for _, a := range pl.Attachments {
		if a.Name == "Setup.EXE" {
			assert.Empty(t, a.URI)
			assert.Equal(t, "files of this type are not stored", a.Skipped)
			continue
		}
		require.NotEmpty(t, a.URI, a.Name)
		_, err := url.Parse(a.URI)
		require.NoError(t, err, "the address of %q parses", a.Name)
		assert.True(t, strings.HasSuffix(a.URI, "/"+filed[a.Name]), "the event names %q's address: %s", a.Name, a.URI)
	}
}

// TestStoredName: the name an attachment is filed under, for each shape of
// name a sender can write.
func TestStoredName(t *testing.T) {
	for sent, want := range map[string]string{
		"Report.PDF":         "report.pdf",
		"Top 10% on FB.png":  "top-10-on-fb.png",
		"../../etc/passwd":   "passwd",
		"%%%":                "attachment",
		"":                   "attachment",
		"   ":                "attachment",
		".png":               "attachment.png",
		"?#.csv":             "attachment.csv",
		"données été.xlsx":   "données-été.xlsx",
		"a\x00b\r\nc.txt":    "abc.txt",
		"invoice.tar.gz":     "invoice.tar.gz",
		"no-extension":       "no-extension",
		"Mixed_Case-Name.md": "mixed_case-name.md",
	} {
		got, err := storedName(sent)
		require.NoError(t, err, "%q", sent)
		assert.Equal(t, want, got, "%q", sent)
	}
	for _, sent := range []string{"setup.exe", "RUN.SH", "a.b.bat", "x%.ps1"} {
		_, err := storedName(sent)
		assert.ErrorIs(t, err, errTypeNotStored, "%q", sent)
	}
}

// TestUnnamedError_HidesBothNames (#3119): a failed save's text names neither
// the name an attachment is filed under nor the name it arrived with, in
// either order of length, nor their escaped forms.
func TestUnnamedError_HidesBothNames(t *testing.T) {
	for _, tc := range []struct{ name, given string }{
		{"top-10-on-fb.png", "Top 10% on FB.png"},
		{"attachment-2.png", "a.png"},
	} {
		err := &unnamedError{name: tc.name, given: tc.given, err: errors.New(
			"storing " + url.PathEscape(tc.given) + " at " + tc.name + " (" + tc.given + "): bucket down")}
		got := err.Error()
		assert.NotContains(t, got, tc.name)
		assert.NotContains(t, got, url.PathEscape(tc.given))
		if len(tc.given) >= minNameToHide {
			assert.NotContains(t, got, tc.given)
		}
		assert.Contains(t, got, "bucket down")
	}
}
