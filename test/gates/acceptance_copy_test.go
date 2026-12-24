package gates

// scripts/acceptance-copy-check.py fails when an acceptance criterion asserts
// text the diff removed from production Go (#2519). #2498 changed the endpoint
// binding refusal "only an administrator can bind a script to an endpoint",
// and test/acceptance/issue_2171_test.go still asserted
// !strings.Contains(refusal, "only an administrator"); the E2E Nightly after
// the merge failed on it and refused the v1.153.2 tag. What the check must
// never do is fail on a fragment as common as the one a criterion written
// later reads, on text that moved, on a criterion asserting text is absent,
// or on a criterion the diff itself updates.

import (
	"strings"
	"testing"
)

const acceptanceCopyScriptRelPath = "scripts/acceptance-copy-check.py"

const (
	bindingSource = `package epbinding

import "errors"

// ErrNotAllowed refuses a binding by someone other than an administrator.
var ErrNotAllowed = errors.New("only an administrator can bind a script to an endpoint")
`
	ownerSource = `package scripthttp

import "net/http"

func refuse(w http.ResponseWriter) {
	http.Error(w, "only an administrator can change a script's owner", http.StatusForbidden)
}
`
	issue2171Criterion = `package acceptance

import (
	"strings"
	"testing"
)

func TestIssue2171_ANonAdministratorIsRefused(t *testing.T) {
	refusal := bind(t)
	if !strings.Contains(refusal, "only an administrator") {
		t.Fatalf("want refused, got %q", refusal)
	}
}
`
	absentCriterion = `package acceptance

import (
	"strings"
	"testing"
)

func TestIssue2428_NoPostgresTool(t *testing.T) {
	if raw := list(t); strings.Contains(raw, "postgres_query") {
		t.Errorf("a postgres tool is listed: %s", raw)
	}
}
`
	wrappedSource = `package platform

// Contract is what a script may do.
const Contract = ` + "`A script takes a source: file a draft once,\n  edit it in place, then pass it.`\n"
	wrappedCriterion = `package acceptance

import (
	"strings"
	"testing"
)

func TestIssue3154_TheContractGivesTheLoop(t *testing.T) {
	text := strings.Join(strings.Fields(contract(t)), " ")
	if !strings.Contains(text, "file a draft once, edit it in place") {
		t.Fatal(text)
	}
}
`
	toolSource = `package tools

var names = []string{"postgres_query", "trino_query"}
`
)

func TestAcceptanceCopyCheck(t *testing.T) {
	t.Parallel()
	const fail = "FAIL acceptance-copy-check"
	// The criterion line rewritten in a commit of its own, still asserting
	// the fragment.
	rewrittenCriterion := strings.Replace(issue2171Criterion, `if !strings.Contains(`, `if refusal == "" || !strings.Contains(`, 1)
	nameRefusal := strings.Replace(bindingSource, `errors.New("only an administrator can bind a script to an endpoint")`,
		`errors.New("the script is not a form: an administrator binds an endpoint that is not a form")`, 1)
	cases := []struct {
		name string
		// later is committed on main after the base, before the change branch.
		later map[string]string
		files map[string]string
		env   []string
		exp   expect
	}{
		{
			name:  "a refusal rewritten while the criterion written with it still asserts it fails and names the line",
			files: map[string]string{"internal/endpoint/epbinding/epbinding.go": nameRefusal},
			exp: expect{want: []string{
				fail,
				`test/acceptance/issue_2171_test.go:10: "only an administrator" matches "only an administrator can bind a script to an endpoint", which internal/endpoint/epbinding/epbinding.go no longer has`,
			}},
		},
		{
			name:  "a fragment another refusal still says, read by a criterion written in another commit, is not reported",
			later: map[string]string{"test/acceptance/issue_2171_test.go": rewrittenCriterion},
			files: map[string]string{"internal/endpoint/epbinding/epbinding.go": nameRefusal},
			exp:   expect{pass: true, want: []string{"no acceptance criterion asserts it"}, mustNot: []string{fail}},
		},
		{
			name:  "a fragment no production string holds any longer fails whoever wrote the criterion",
			later: map[string]string{"test/acceptance/issue_2171_test.go": rewrittenCriterion},
			files: map[string]string{
				"internal/endpoint/epbinding/epbinding.go":      nameRefusal,
				"internal/httpserver/scripthttp/portalowner.go": strings.Replace(ownerSource, "only an administrator can change", "an administrator changes", 1),
			},
			exp: expect{want: []string{fail, "test/acceptance/issue_2171_test.go:10:"}},
		},
		{
			name: "a wrapped text cut while a criterion asserts it on one line fails (#3175)",
			later: map[string]string{
				"internal/platform/contract.go":      wrappedSource,
				"test/acceptance/issue_3154_test.go": wrappedCriterion,
			},
			files: map[string]string{"internal/platform/contract.go": strings.Replace(wrappedSource,
				": file a draft once,\n  edit it in place, then pass it.", ", a file you wrote.", 1)},
			exp: expect{want: []string{fail, `test/acceptance/issue_3154_test.go:10: "file a draft once, edit it in place"`}},
		},
		{
			name: "a text wrapped at another word is not removed",
			later: map[string]string{
				"internal/platform/contract.go":      wrappedSource,
				"test/acceptance/issue_3154_test.go": wrappedCriterion,
			},
			files: map[string]string{"internal/platform/contract.go": strings.Replace(wrappedSource,
				"once,\n  edit it in place,", "once, edit\n  it in place,", 1)},
			exp: expect{pass: true, mustNot: []string{fail}},
		},
		{
			name: "text moved to another file is not removed",
			files: map[string]string{
				"internal/endpoint/epbinding/epbinding.go": nameRefusal,
				"internal/endpoint/epcmd/epcmd.go":         "package epcmd\n\nconst refusal = \"only an administrator can bind a script to an endpoint\"\n",
			},
			exp: expect{pass: true, mustNot: []string{fail}},
		},
		{
			name:  "a criterion asserting a text is absent is not broken by removing it",
			files: map[string]string{"pkg/tools/names.go": "package tools\n\nvar names = []string{\"trino_query\"}\n"},
			exp:   expect{pass: true, want: []string{"no acceptance criterion asserts it"}, mustNot: []string{fail}},
		},
		{
			name: "a criterion the diff updates is the author's update",
			files: map[string]string{
				"internal/endpoint/epbinding/epbinding.go": nameRefusal,
				"test/acceptance/issue_2171_test.go": strings.Replace(issue2171Criterion, `"only an administrator")`,
					`"only an administrator") && !strings.Contains(refusal, "is not a form")`, 1),
			},
			exp: expect{pass: true, mustNot: []string{fail}},
		},
		{
			name: "a generated file, an import, a comment and a test file are not production text",
			files: map[string]string{
				"internal/apidocs/docs.go":                       "// Package apidocs Code generated by swaggo/swag. DO NOT EDIT\npackage apidocs\n",
				"internal/httpserver/scripthttp/portalowner.go":  strings.Replace(ownerSource, `import "net/http"`, `import http "net/http"`, 1),
				"internal/endpoint/epbinding/epbinding_test.go":  "package epbinding\n",
				"internal/endpoint/epbinding/epbinding_extra.go": "package epbinding\n\n// only an administrator can bind a script to an endpoint\n",
			},
			exp: expect{pass: true, want: []string{"no text removed from production Go against main"}, mustNot: []string{fail}},
		},
		{
			name: "a text the platform composes at run time, listed as exempt, is not reported (#2844)",
			files: map[string]string{
				"internal/endpoint/epbinding/epbinding.go": nameRefusal,
				"scripts/acceptance-copy-exempt.txt":       "only an administrator\tcomposed at run time\n",
			},
			exp: expect{pass: true, mustNot: []string{fail}},
		},
		{
			name:  "an exemption no criterion asserts any longer fails",
			files: map[string]string{"scripts/acceptance-copy-exempt.txt": "# header\n\nno criterion says this\tgone\n"},
			exp:   expect{want: []string{"FAIL acceptance-copy-check: an exemption names text no criterion asserts", `"no criterion says this" is asserted by no acceptance criterion`}},
		},
		{
			name: "a base branch that cannot be resolved fails rather than skipping",
			env:  []string{"BASE_BRANCH=no-such-branch"},
			exp:  expect{want: []string{"FAIL acceptance-copy-check: cannot resolve base branch 'no-such-branch'"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := newGitRepo(t, acceptanceCopyScriptRelPath, map[string]string{
				"internal/endpoint/epbinding/epbinding.go":      bindingSource,
				"internal/httpserver/scripthttp/portalowner.go": ownerSource,
				"internal/apidocs/docs.go":                      "// Package apidocs Code generated by swaggo/swag. DO NOT EDIT\npackage apidocs\n\nconst doc = `{\"only an administrator can bind a script to an endpoint\": 1}`\n",
				"pkg/tools/names.go":                            toolSource,
				"test/acceptance/issue_2171_test.go":            issue2171Criterion,
				"test/acceptance/issue_2428_test.go":            absentCriterion,
			})
			if tc.later != nil {
				runIn(t, root, "git", "checkout", "-q", "main")
				for rel, body := range tc.later {
					writeFile(t, root, rel, body)
				}
				runIn(t, root, "git", "add", "-A")
				runIn(t, root, "git", "-c", "user.name=gate", "-c", "user.email=gate@example.com", "commit", "-q", "-m", "later")
				runIn(t, root, "git", "checkout", "-q", "-B", "change")
			}
			for rel, body := range tc.files {
				writeFile(t, root, rel, body)
			}
			out, passed := runScript(t, root, []string{acceptanceCopyScriptRelPath}, tc.env)
			assertOutput(t, out, passed, tc.exp)
		})
	}
}

// An answer built as a map and then as a struct holds its keys in the struct's
// JSON tags, which a criterion still reads; a key no field is tagged with any
// longer is gone (#3184).
func TestAcceptanceCopyCheckReadsJSONTags(t *testing.T) {
	const source = "internal/portal/left.go"
	criterion := "package acceptance\n\nfunc TestIssue2947_Left(t *testing.T) {\n" +
		"	if !strings.Contains(asJSON(out[\"still_opens\"]), \"a\") {\n		t.Error(1)\n	}\n}\n"
	for _, tc := range []struct {
		name, tag string
		exp       expect
	}{
		{"the key is a tag now", "`json:\"still_opens,omitempty\"`", expect{pass: true}},
		{"the key is renamed", "`json:\"opens\"`", expect{want: []string{"still_opens", source}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := newGitRepo(t, acceptanceCopyScriptRelPath, map[string]string{
				source:                               "package portal\n\nvar left = map[string]any{\"still_opens\": nil}\n",
				"test/acceptance/issue_2947_test.go": criterion,
			})
			writeFile(t, root, source, "package portal\n\ntype left struct {\n	Opens []string "+tc.tag+"\n}\n")
			out, passed := runScript(t, root, []string{acceptanceCopyScriptRelPath}, nil)
			assertOutput(t, out, passed, tc.exp)
		})
	}
}

// TestAcceptanceCopyCheckReadsBuiltinPages pins #2695: a criterion that reads
// a built-in page by path and holds text the diff removed from it fails, as
// #2558's apex criterion did when #2692 rewrote the page's recipe; one that
// reads text the page still holds passes.
func TestAcceptanceCopyCheckReadsBuiltinPages(t *testing.T) {
	const page = "internal/platform/knowledgebuiltin/pages/public-applications.md"
	criterion := func(marker string) string {
		return "package acceptance\n\nconst guide = \"../../internal/platform/knowledgebuiltin/pages/public-applications.md\"\n\n" +
			"func TestIssue2558_TheApex() { fence(guide, \"" + marker + "\") }\n"
	}
	before := "## 9. Hostnames\n\n```text\n/* https://www.store.example/:splat 301\n```\n"
	after := "## 9. Hostnames\n\nAdd the apex with primary=true and mode=redirect.\n"
	for _, tc := range []struct {
		name   string
		marker string
		exp    expect
	}{
		{"a removed recipe fails", ":splat 301", expect{want: []string{"reads text this diff removed from a built-in page", ":splat 301", page}}},
		{"text the page still holds passes", "mode=redirect", expect{pass: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := newGitRepo(t, acceptanceCopyScriptRelPath, map[string]string{page: before, "test/acceptance/issue_2558_test.go": criterion(tc.marker)})
			writeFile(t, root, page, after)
			out, passed := runScript(t, root, []string{acceptanceCopyScriptRelPath}, nil)
			assertOutput(t, out, passed, tc.exp)
		})
	}
}

// TestAcceptanceCopyCheckTellsPagesApart: text removed from applications.md is
// not reported for a criterion that reads public-applications.md, whose name
// ends with the other's.
func TestAcceptanceCopyCheckTellsPagesApart(t *testing.T) {
	const pages = "internal/platform/knowledgebuiltin/pages/"
	for name, exp := range map[string]expect{
		"applications.md":        {want: []string{"mails", pages + "applications.md"}},
		"public-applications.md": {pass: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := newGitRepo(t, acceptanceCopyScriptRelPath, map[string]string{
				pages + "applications.md":        "A webhook to the system that mails the customer.\n",
				pages + "public-applications.md": "CREATE TABLE mails (id text);\n",
				"test/acceptance/issue_2558_test.go": "package acceptance\n\nconst guide = \"../../" + pages + name +
					"\"\n\nfunc TestIssue2558_TheStore() { capture(guide, \"mails\") }\n",
			})
			writeFile(t, root, pages+"applications.md", "A connection to the email service.\n")
			out, passed := runScript(t, root, []string{acceptanceCopyScriptRelPath}, nil)
			assertOutput(t, out, passed, exp)
		})
	}
}
