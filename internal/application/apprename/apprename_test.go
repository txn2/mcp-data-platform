package apprename

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// fakes holds applications by id and the names sites hold.
type fakes struct {
	apps    map[string]*application.Application
	sites   map[string]bool
	renames int
	failGet error
}

func (f *fakes) Find(_ context.Context, ref string) (*application.Application, error) {
	if f.failGet != nil {
		return nil, f.failGet
	}
	for _, a := range f.apps {
		if a.ID == ref || a.Name == ref {
			c := *a
			return &c, nil
		}
	}
	return nil, application.ErrNotFound
}

func (f *fakes) Holder(_ context.Context, name string) (string, error) {
	for _, a := range f.apps {
		if a.Name == name {
			return "application", nil
		}
	}
	if f.sites[name] {
		return "site", nil
	}
	return "", nil
}

func (f *fakes) Rename(_ context.Context, id, from, to string) error {
	a := f.apps[id]
	if a == nil || a.Name != from {
		return &appsvc.RefusedError{Msg: "renamed meanwhile"}
	}
	if h, _ := f.Holder(context.Background(), to); h != "" {
		return application.ErrNameTaken
	}
	a.Name, a.UpdatedAt = to, a.UpdatedAt.Add(time.Second)
	f.renames++
	return nil
}

type approvals struct {
	approved map[string]bool
	filed    []approval.SubmitRename
}

func (a *approvals) RenameApproved(_ context.Context, purpose, subjectID, stamp string) bool {
	return a.approved[purpose+subjectID+stamp]
}

func (a *approvals) SubmitRename(_ context.Context, _ approval.Actor, in approval.SubmitRename) (*approval.Request, error) {
	a.filed = append(a.filed, in)
	return &approval.Request{ID: "apr_1"}, nil
}

type contracts map[string]*site.Contract

func (c contracts) ServedContract(_ context.Context, siteName, env string) (int, *site.Contract, error) {
	k, ok := c[siteName+"/"+env]
	if !ok {
		return 0, nil, errors.New("no such environment")
	}
	return 3, k, nil
}

func (contracts) ReleaseContract(context.Context, string, int) (*site.Contract, error) {
	return nil, errors.New("not read by a rename")
}

type auditLog struct{ events []middleware.AuditEvent }

func (l *auditLog) Log(_ context.Context, e middleware.AuditEvent) error {
	l.events = append(l.events, e)
	return nil
}

var (
	owner = application.Actor{Email: "sam@example.com"}
	other = application.Actor{Email: "lee@example.com"}
	admin = application.Actor{Email: "admin@example.com", Admin: true}
	agent = application.Actor{Email: "sam@example.com", Agent: true}
)

// fixture is an application with dev and a prod that requires approval, two
// site parts whose releases name it (one does not), an endpoint named for it
// and a provider on prod.
// world is a fixture's renamer and what it renames through.
type world struct {
	r    *Renamer
	f    *fakes
	appr *approvals
	log  *auditLog
}

func fixture() world {
	f := &fakes{
		apps: map[string]*application.Application{
			"app_1": {
				ID: "app_1", Name: "orders-portal-dev", OwnerEmail: "sam@example.com", UpdatedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
				Environments: []application.Environment{{Name: "dev"}, {Name: "prod", WhoMayRelease: releasepolicy.People}},
				Parts: []application.Part{
					{Kind: application.KindScript, ID: "sc-front"},
					{Kind: application.KindSite, ID: "storefront/dev"},
					{Kind: application.KindSite, ID: "storefront/prod"},
					{Kind: application.KindSite, ID: "blog/prod"},
				},
			},
			"app_2": {ID: "app_2", Name: "intake", OwnerEmail: "lee@example.com"},
		},
		sites: map[string]bool{"marketing": true},
	}
	appr := &approvals{approved: map[string]bool{}}
	log := &auditLog{}
	r := &Renamer{
		Apps: f, Store: f, Approvals: appr, Audit: log,
		PageOrigin: func(name string) string { return "https://" + name + ".pages.example.net" },
		EndpointScript: func(_ context.Context, name string) (string, bool) {
			return map[string]string{"orders-portal-dev": "sc-front", "elsewhere": "sc-other"}[name], name == "orders-portal-dev" || name == "elsewhere"
		},
		Contracts: contracts{
			"storefront/dev":  {Application: "orders-portal-dev", Range: ">=2"},
			"storefront/prod": {Application: "Orders-Portal-Dev"},
			"blog/prod":       {Application: "something-else"},
		},
		SignsIn: func(_ context.Context, appID, env string) bool { return appID == "app_1" && env == "prod" },
		Now:     func() time.Time { return time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC) },
	}
	return world{r: r, f: f, appr: appr, log: log}
}

func TestPreview_SaysWhatMovesWithTheName(t *testing.T) {
	w := fixture()
	r, _, _, _ := w.r, w.f, w.appr, w.log
	p, err := r.Preview(context.Background(), owner, "orders-portal-dev", " orders-portal ")
	require.NoError(t, err)
	assert.Empty(t, p.Problem)
	assert.Equal(t, "orders-portal", p.To)
	assert.Equal(t, "https://orders-portal-dev.pages.example.net", p.AddressNow)
	assert.Equal(t, "https://orders-portal.pages.example.net", p.AddressAfter)
	assert.False(t, p.WaitsOnPerson, "a person's rename waits on no one")
	all := strings.Join(p.Changes, "\n")
	assert.Contains(t, all, "The old address will stop working immediately. Anyone can then create an application or site named orders-portal-dev")
	assert.Contains(t, all, "front page serves the endpoint named orders-portal, and there is none. The endpoint orders-portal-dev keeps answering at /endpoints/orders-portal-dev/.")
	assert.Contains(t, all, "storefront/dev and storefront/prod serve releases whose _application file names orders-portal-dev")
	assert.NotContains(t, all, "blog/prod", "a release naming another application is not this one's")
	assert.Contains(t, all, "prod signs people in through its own provider. Add https://orders-portal.pages.example.net/_auth/app/callback")
	assert.Contains(t, all, "People signed in on the old address sign in again")
	assert.Contains(t, strings.Join(p.Unchanged, " "), "imports as a new application named orders-portal-dev")
}

func TestPreview_FrontPageWording(t *testing.T) {
	w := fixture()
	r, f, _, _ := w.r, w.f, w.appr, w.log
	f.apps["app_1"].Parts = append(f.apps["app_1"].Parts, application.Part{Kind: application.KindScript, ID: "sc-other"})
	p, err := r.Preview(context.Background(), owner, "app_1", "elsewhere")
	require.NoError(t, err)
	assert.Contains(t, strings.Join(p.Changes, "\n"), "serves the endpoint named elsewhere instead of orders-portal-dev")

	f.apps["app_1"].Parts = []application.Part{{Kind: application.KindScript, ID: "sc-other"}}
	p, err = r.Preview(context.Background(), owner, "app_1", "elsewhere")
	require.NoError(t, err)
	assert.Contains(t, strings.Join(p.Changes, "\n"), "The new address's front page serves the endpoint named elsewhere.")
}

func TestPreview_WithNoPagesDomainNoAddressMoves(t *testing.T) {
	w := fixture()
	r, _, _, _ := w.r, w.f, w.appr, w.log
	r.PageOrigin = func(string) string { return "" }
	p, err := r.Preview(context.Background(), owner, "app_1", "orders-portal")
	require.NoError(t, err)
	assert.Empty(t, p.AddressNow)
	for _, c := range p.Changes {
		assert.NotContains(t, c, "address")
	}
}

func TestPreview_ProblemsAreAnswersNotErrors(t *testing.T) {
	w := fixture()
	r, _, _, _ := w.r, w.f, w.appr, w.log
	for to, want := range map[string]string{
		"orders-portal-dev": "already named",
		"Orders":            "a lowercase letter",
		"orders--portal":    `"--" is kept for site environment addresses`,
		"intake":            "an application named intake exists",
		"marketing":         "a site named marketing exists, and a site and an application can't share a name: both answer at marketing.pages.example.net",
	} {
		p, err := r.Preview(context.Background(), owner, "app_1", to)
		require.NoError(t, err, to)
		assert.Contains(t, p.Problem, want, to)
		assert.Empty(t, p.Changes, to)
	}
}

func TestPreviewAndRename_OnlyTheOwnerAndAdministrators(t *testing.T) {
	w := fixture()
	r, f, _, _ := w.r, w.f, w.appr, w.log
	_, err := r.Preview(context.Background(), other, "app_1", "x")
	require.ErrorIs(t, err, application.ErrNotAllowed)
	_, err = r.Rename(context.Background(), other, "app_1", "x", "")
	require.ErrorIs(t, err, application.ErrNotAllowed)
	assert.Zero(t, f.renames)
	done, err := r.Rename(context.Background(), admin, "app_1", "orders-portal", "")
	require.NoError(t, err)
	assert.Equal(t, "orders-portal", done.Application.Name)
	_, err = r.Preview(context.Background(), owner, "nope", "x")
	require.ErrorIs(t, err, application.ErrNotFound)
}

func TestRename_KeepsTheIDAndIsAudited(t *testing.T) {
	w := fixture()
	r, f, _, log := w.r, w.f, w.appr, w.log
	done, err := r.Rename(context.Background(), owner, "orders-portal-dev", "orders-portal", "")
	require.NoError(t, err)
	assert.Equal(t, "app_1", done.Application.ID)
	assert.Equal(t, "orders-portal", done.Application.Name)
	assert.Equal(t, "orders-portal-dev", done.RenamedFrom)
	assert.NotEmpty(t, done.Changes)
	assert.Equal(t, 1, f.renames)
	require.Len(t, log.events, 1)
	e := log.events[0]
	assert.Equal(t, "manage_application", e.ToolName)
	assert.Equal(t, "portal", e.Source)
	assert.Equal(t, "sam@example.com", e.UserEmail)
	assert.Equal(t, "orders-portal-dev", e.Parameters["renamed_from"])
	assert.Equal(t, "orders-portal", e.Parameters["rename_to"])
	assert.Equal(t, "app_1", e.Parameters["application_id"])
}

func TestRename_ARefusedNameChangesNothing(t *testing.T) {
	w := fixture()
	r, f, _, log := w.r, w.f, w.appr, w.log
	_, err := r.Rename(context.Background(), owner, "app_1", "intake", "")
	require.ErrorIs(t, err, application.ErrNameTaken)
	_, err = r.Rename(context.Background(), owner, "app_1", "bad name", "")
	var refused *appsvc.RefusedError
	require.ErrorAs(t, err, &refused)
	assert.Zero(t, f.renames)
	assert.Empty(t, log.events)
}

func TestRename_AnAgentsRenameWaitsOnAPerson(t *testing.T) {
	w := fixture()
	r, f, appr, log := w.r, w.f, w.appr, w.log
	ctx := context.Background()
	p, err := r.Preview(ctx, agent, "app_1", "orders-portal")
	require.NoError(t, err)
	assert.True(t, p.WaitsOnPerson)

	_, err = r.Rename(ctx, agent, "app_1", "orders-portal", "")
	var wait *WaitingError
	require.ErrorAs(t, err, &wait)
	assert.Zero(t, f.renames)
	assert.Contains(t, wait.Move.Question(), "An agent asks to rename application orders-portal-dev to orders-portal.")
	assert.Contains(t, wait.Move.Question(), "The old address will stop working immediately")
	assert.True(t, strings.HasPrefix(wait.Move.Key(), KeyPrefix))
	assert.Equal(t, wait.Move, wait.Waiting())
	assert.Contains(t, wait.Error(), "APPROVAL_REQUIRED")

	filed, err := r.RequestRename(ctx, agent, wait.Move, "one app now")
	require.NoError(t, err)
	assert.Equal(t, "apr_1", filed.ID)
	require.Len(t, appr.filed, 1)
	assert.Equal(t, approval.PurposeApplicationRename, appr.filed[0].Purpose)
	assert.Equal(t, "one app now", appr.filed[0].Reason)

	// The person accepted in their client.
	done, err := r.Rename(ctx, agent, "app_1", "orders-portal", wait.Move.Key())
	require.NoError(t, err)
	assert.Equal(t, "orders-portal", done.Application.Name)
	assert.Equal(t, middleware.SourceMCP, log.events[0].Source)
}

func TestRename_AnApprovedRenameIsCarriedOutOnceForItsStamp(t *testing.T) {
	w := fixture()
	r, f, appr, _ := w.r, w.f, w.appr, w.log
	ctx := context.Background()
	a := f.apps["app_1"]
	appr.approved[approval.PurposeApplicationRename+"app_1"+approval.RenameStamp("app_1", a.Name, "orders-portal", a.UpdatedAt)] = true
	_, err := r.Rename(ctx, agent, "app_1", "orders-portal", "")
	require.NoError(t, err)
	assert.Equal(t, 1, f.renames)

	_, err = r.Rename(ctx, agent, "app_1", "orders-portal-dev", "")
	var wait *WaitingError
	require.ErrorAs(t, err, &wait, "renaming back is another rename and waits again")
	_, err = r.Rename(ctx, agent, "app_1", "orders-portal-dev", "app_rename:not-this-one")
	require.ErrorAs(t, err, &wait, "an answer to another question decides nothing")
}

func TestRename_AnAgentsRenameWithNoEnvironmentRequiringApprovalIsNotHeld(t *testing.T) {
	w := fixture()
	r, f, _, _ := w.r, w.f, w.appr, w.log
	f.apps["app_1"].Environments = []application.Environment{{Name: "prod"}}
	_, err := r.Rename(context.Background(), agent, "app_1", "orders-portal", "")
	require.NoError(t, err)
}

func TestRequestRename_WithNoQueue(t *testing.T) {
	w := fixture()
	r, _, _, _ := w.r, w.f, w.appr, w.log
	r.Approvals = nil
	_, err := r.RequestRename(context.Background(), agent, Move{}, "")
	var refused *appsvc.RefusedError
	require.ErrorAs(t, err, &refused)
	_, err = r.Rename(context.Background(), agent, "app_1", "orders-portal", "")
	var wait *WaitingError
	require.ErrorAs(t, err, &wait)
}

func TestRename_StoreFailuresAreSaid(t *testing.T) {
	w := fixture()
	r, f, _, _ := w.r, w.f, w.appr, w.log
	f.failGet = errors.New("down")
	_, err := r.Rename(context.Background(), owner, "app_1", "orders-portal", "")
	assert.Error(t, err)
}

func TestJoinAnd(t *testing.T) {
	assert.Empty(t, joinAnd(nil))
	assert.Equal(t, "a", joinAnd([]string{"a"}))
	assert.Equal(t, "a and b", joinAnd([]string{"a", "b"}))
	assert.Equal(t, "a, b and c", joinAnd([]string{"a", "b", "c"}))
}
