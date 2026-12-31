package gates

// The mockups of a page are the page itself, approved as pictures (#3741). CI
// compares the portal with them, and scripts/approved-commit.py holds the
// pictures to the commit the epic names, so neither side is changed to fit the
// other without a new approval.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const (
	approvedScript = "scripts/approved-commit.py"
	picturesDir    = "ui/e2e/approved/pictures"
)

// approvedRepo is a repository with two pictures and a gh that answers a pull
// request with prText, epic 7 naming commit abc1234, and the pictures that
// commit holds.
func approvedRepo(t *testing.T, prText string, approved map[string]string) (root, base string, env []string) {
	t.Helper()
	root = newGitRepo(t, approvedScript, map[string]string{
		picturesDir + "/1-page-1440.png": "page one",
		picturesDir + "/2-page-1440.png": "page two",
	})
	base = deltaGit(t, root, "rev-parse", "HEAD")
	fake := t.TempDir()
	type held struct {
		Path string `json:"path"`
		SHA  string `json:"sha"`
	}
	files := make([]held, 0, len(approved))
	for name, body := range approved {
		writeFile(t, fake, "blob", body)
		files = append(files, held{Path: picturesDir + "/" + name, SHA: deltaGit(t, root, "hash-object", filepath.Join(fake, "blob"))})
	}
	listing, err := json.Marshal(files)
	require(t, err)
	writeFile(t, fake, "contents.json", string(listing))
	writeFile(t, fake, "pull.txt", prText)
	writeFile(t, fake, "bin/gh", `#!/bin/sh
case "$2" in
  */pulls/5) cat "$FAKE/pull.txt" ;;
  */issues/7) echo 'Approved pictures: `+"`abc1234`"+`. CI holds them.' ;;
  */issues/*) echo 'an epic without pictures' ;;
  */contents/*ref=abc1234) cat "$FAKE/contents.json" ;;
  *) echo "unexpected: $*" >&2; exit 1 ;;
esac
`)
	require(t, os.Chmod(filepath.Join(fake, "bin", "gh"), 0o700)) // #nosec G302 -- the fake must be executable
	return root, base, []string{"FAKE=" + fake, "PATH=" + filepath.Join(fake, "bin") + string(os.PathListSeparator) + os.Getenv("PATH")}
}

func TestAPictureIsChangedByANewApprovalOnly(t *testing.T) {
	same := map[string]string{"1-page-1440.png": "page one", "2-page-1440.png": "page two"}
	with := func(name, body string) map[string]string {
		out := map[string]string{name: body}
		for k, v := range same {
			if k != name {
				out[k] = v
			}
		}
		return out
	}
	cases := []struct {
		name     string
		change   map[string]string
		remove   string
		pull     string
		approved map[string]string
		ok       bool
		said     string
	}{
		{"no picture changed", map[string]string{"ui/src/app.ts": "x"}, "", "no epic", same, true, "no approved picture changed"},
		{"changed as approved", map[string]string{picturesDir + "/1-page-1440.png": "new"}, "", "Epic: #7", with("1-page-1440.png", "new"), true, "1 pictures, all as approved"},
		{"added as approved", map[string]string{picturesDir + "/3-page-390.png": "three"}, "", "Epic #7", with("3-page-390.png", "three"), true, "all as approved"},
		{"changed to pass", map[string]string{picturesDir + "/1-page-1440.png": "new"}, "", "Epic: #7", same, false, "1-page-1440.png"},
		{"added without approval", map[string]string{picturesDir + "/3-page-390.png": "three"}, "", "Epic: #7", same, false, "3-page-390.png"},
		{"removed", nil, picturesDir + "/2-page-1440.png", "Epic: #7", same, false, "2-page-1440.png"},
		{"no epic named", map[string]string{picturesDir + "/1-page-1440.png": "new"}, "", "a change", same, false, "names no epic"},
		{"an epic without pictures", map[string]string{picturesDir + "/1-page-1440.png": "new"}, "", "Epic: #8", same, false, "#8 names no commit"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, base, env := approvedRepo(t, tc.pull, tc.approved)
			for rel, body := range tc.change {
				writeFile(t, root, rel, body)
			}
			if tc.remove != "" {
				require(t, os.Remove(filepath.Join(root, tc.remove)))
			}
			commitAll(t, root, "change")
			out, ok := runScript(t, root, []string{approvedScript, "5", base}, env)
			if ok != tc.ok || !strings.Contains(out, tc.said) {
				t.Errorf("passed %v, want %v saying %q:\n%s", ok, tc.ok, tc.said, out)
			}
		})
	}
}

// TestCIComparesThePagesWithTheApprovedPictures: every part of the browser job
// compares its share, in the image of the Playwright the portal's tests use,
// and nothing there makes a picture.
func TestCIComparesThePagesWithTheApprovedPictures(t *testing.T) {
	ci := readRepoFile(t, ".github/workflows/ci.yml")
	for _, want := range []string{
		"run: scripts/approved-pictures.sh --shard=${{ matrix.part }}/4",
		`run: python3 scripts/approved-commit.py "$PR_NUMBER" HEAD^1`,
	} {
		if !strings.Contains(ci, want) {
			t.Errorf("ci.yml lacks %q", want)
		}
	}
	if strings.Contains(ci, "update-snapshots") {
		t.Error("ci.yml makes pictures")
	}
	var lock struct {
		Packages map[string]struct {
			Version string `json:"version"`
		} `json:"packages"`
	}
	require(t, json.Unmarshal([]byte(readRepoFile(t, "ui/package-lock.json")), &lock))
	installed := lock.Packages["node_modules/@playwright/test"].Version
	image := regexp.MustCompile(`IMAGE="mcr\.microsoft\.com/playwright:v([\d.]+)-noble@sha256:[0-9a-f]{64}"`).FindStringSubmatch(readRepoFile(t, "scripts/approved-pictures.sh"))
	if image == nil || installed == "" || image[1] != installed {
		t.Errorf("the pictures are drawn by the image %v and the portal's tests by Playwright %q; they must be one version", image, installed)
	}
}
