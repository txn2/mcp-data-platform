package approval

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDescribe_OnePerPurpose is #2873: a site request read as a form opened
// to callers with no session. Every purpose this package declares has a
// sentence of its own, and one nobody declared is named as it is.
func TestDescribe_OnePerPurpose(t *testing.T) {
	site := Request{SiteName: "marketing", Target: "prod", Version: 55}
	cases := map[string]string{
		PurposeSitePromote:         "release 55 of site marketing to be served in prod",
		PurposeSitePublic:          "the address prod of site marketing to be opened to anyone, without signing in",
		PurposeSiteRedirect:        "environment prod of site marketing to redirect to another website",
		PurposeFormPublic:          "version 2 of the form intake for use without signing in",
		PurposeCallHandler:         "version 2 of guard to run as a policy, transform or watch",
		PurposeCallAllowance:       "3 addSubscribers call(s) on billing-api, which a policy held",
		PurposeSiteApplication:     "environment prod of site marketing to be opened to anyone partner's identity provider signs in",
		PurposeSiteFolder:          "environment prod of site marketing to serve /news/ from global:a to global:b; /faq/ from global:c to global:d",
		PurposeApplicationIdentity: "the identity provider https://auth.example.com as client partner for environment prod of application partner",
		PurposeApplicationRename:   "application orders-portal-dev to be renamed orders-portal",
		PurposeScriptRename:        "automation sync-invoices-dev to be renamed sync-invoices",
		PurposeApplicationRelease:  "a release to be moved into environment prod of application orders-portal",
		"something_new":            `a request of purpose "something_new"`,
	}
	for purpose, want := range cases {
		r := site
		r.Purpose = purpose
		switch purpose {
		case PurposeFormPublic:
			r.ScriptName, r.Version = "intake", 2
		case PurposeCallHandler:
			r.ScriptName, r.Version = "guard", 2
		case PurposeCallAllowance:
			r.CallsAsked, r.CallOperation, r.CallConnection = 3, "addSubscribers", "billing-api"
		case PurposeSiteApplication:
			r.ApplicationName = "partner"
		case PurposeApplicationIdentity:
			r.ApplicationName, r.Rendering = "partner", "https://auth.example.com as client partner"
		case PurposeSiteFolder:
			r.Rendering = "/news/ from global:a to global:b\n/faq/ from global:c to global:d"
		case PurposeApplicationRename:
			r.Rendering, r.Target = "orders-portal-dev", "orders-portal"
		case PurposeScriptRename:
			r.Rendering, r.Target = "sync-invoices-dev", "sync-invoices"
		case PurposeApplicationRelease:
			r.ApplicationName = "orders-portal"
		}
		assert.Equal(t, want, Describe(&r), purpose)
	}
	for _, purpose := range declaredPurposes(t) {
		_, ok := cases[purpose]
		assert.True(t, ok, "purpose %q has no sentence of its own in Describe()", purpose)
	}
}

// declaredPurposes are the Purpose* constants this package declares.
func declaredPurposes(t *testing.T) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "approval.go", nil, 0)
	require.NoError(t, err)
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		if vs, ok := n.(*ast.ValueSpec); ok {
			for i, name := range vs.Names {
				if i >= len(vs.Values) || !strings.HasPrefix(name.Name, "Purpose") {
					continue
				}
				if lit, ok := vs.Values[i].(*ast.BasicLit); ok {
					v, _ := strconv.Unquote(lit.Value)
					out = append(out, v)
				}
			}
		}
		return true
	})
	require.NotEmpty(t, out, "no Purpose constants read from approval.go")
	return out
}

// TestMayDecide holds the rule the Inbox lists approval requests by (#2907):
// a call request by a named approver who did not ask for it, or an
// administrator; any other request by an administrator.
func TestMayDecide(t *testing.T) {
	call := &Request{SubjectKind: SubjectCall, RequesterEmail: "jane@example.com", Approvers: []string{"carol@example.com", "finance-leads"}}
	version := &Request{SubjectKind: "script_version", RequesterEmail: "jane@example.com"}
	admin := Actor{Email: "root@example.com", Admin: true}
	for name, tc := range map[string]struct {
		actor Actor
		r     *Request
		want  bool
	}{
		"named by address":         {carol, call, true},
		"named by persona":         {finance, call, true},
		"not named":                {Actor{Email: "x@example.com"}, call, false},
		"its requester":            {Actor{Email: "jane@example.com", Persona: "finance-leads"}, call, false},
		"an administrator, a call": {admin, call, true},
		"an administrator, other":  {admin, version, true},
		"anyone else, other":       {carol, version, false},
	} {
		assert.Equal(t, tc.want, MayDecide(tc.actor, tc.r), name)
	}
}

// TestSaid holds the words a decision reads in (#2907).
func TestSaid(t *testing.T) {
	assert.Equal(t, "declined", Said(StatusDenied))
	assert.Equal(t, "approved", Said(StatusApproved))
	assert.Equal(t, "pending", Said(StatusPending))
}
