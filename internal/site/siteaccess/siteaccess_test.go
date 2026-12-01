package siteaccess

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/site"
)

type routes map[string]*site.Route

func (r routes) RouteEnv(_ context.Context, siteName, env string) (*site.Route, error) {
	if got, ok := r[siteName+"/"+env]; ok {
		return got, nil
	}
	return nil, site.ErrNoDomain
}

type queue struct {
	approved  bool
	fail      error
	submitted []approval.SubmitEnvironment
}

func (q *queue) EnvironmentApproved(context.Context, string, string, string) bool { return q.approved }

func (q *queue) SubmitEnvironment(_ context.Context, _ approval.Actor, in approval.SubmitEnvironment) (*approval.Request, error) {
	if q.fail != nil {
		return nil, q.fail
	}
	q.submitted = append(q.submitted, in)
	return &approval.Request{ID: "apr_1"}, nil
}

func checker() (Checker, *queue) {
	q := &queue{}
	return Checker{
		Routes: routes{
			"web/dev": {PartOf: "partner", PartOfID: "app_1", PartOfEnvironment: "dev"}, "web/prod": {PartOf: "partner", PartOfID: "app_1", PartOfEnvironment: "prod"},
			"web/stage": {PartOf: "partner", PartOfID: "app_1", PartOfEnvironment: "stage"},
		},
		Approvals: q,
		IdentityOf: func(_ context.Context, appID, env string) (string, string, bool) {
			return "https://idp.example", "partner-" + env, appID == "app_1" && env != "stage"
		},
	}, q
}

var (
	st    = &site.Site{ID: "site_1", Name: "web"}
	owner = approval.Actor{Email: "owner@example.com"}
	admin = approval.Actor{Email: "admin@example.com", Admin: true}
)

func TestDecide(t *testing.T) {
	c, q := checker()
	ctx := context.Background()
	prod := &site.Environment{Name: "prod", RequiresApproval: true}

	for name, tc := range map[string]struct {
		actor  approval.Actor
		env    string
		e      *site.Environment
		access *string
		wait   bool
		refuse string
	}{
		"no change":                   {actor: owner, env: "prod", e: prod},
		"back to platform":            {actor: owner, env: "prod", e: prod, access: new(site.AccessPlatform)},
		"an unknown access":           {actor: owner, env: "prod", e: prod, access: new("everyone"), refuse: "platform or application"},
		"an environment not yet made": {actor: owner, env: "qa", access: new(site.AccessApplication), refuse: "create environment qa first"},
		"part of no application":      {actor: owner, env: "qa", e: &site.Environment{Name: "qa"}, access: new(site.AccessApplication), refuse: "is not a part of an application"},
		"no provider":                 {actor: owner, env: "stage", e: &site.Environment{Name: "stage"}, access: new(site.AccessApplication), refuse: "names no identity provider"},
		"dev, a person":               {actor: owner, env: "dev", e: &site.Environment{Name: "dev"}, access: new(site.AccessApplication)},
		"prod requires approval":      {actor: owner, env: "prod", e: prod, access: new(site.AccessApplication), wait: true},
		"an administrator themselves": {actor: admin, env: "prod", e: prod, access: new(site.AccessApplication)},
		"an administrator's agent":    {actor: approval.Actor{Admin: true, Agent: true}, env: "prod", e: prod, access: new(site.AccessApplication), wait: true},
		"an agent outside dev":        {actor: approval.Actor{Agent: true}, env: "prod", e: &site.Environment{Name: "prod"}, access: new(site.AccessApplication), wait: true},
		"already open":                {actor: owner, env: "prod", e: &site.Environment{Name: "prod", RequiresApproval: true, Access: site.AccessApplication}, access: new(site.AccessApplication)},
	} {
		t.Run(name, func(t *testing.T) {
			req, err := c.Decide(ctx, tc.actor, Change{Site: st, Name: tc.env, Env: tc.e, Access: tc.access})
			if tc.refuse != "" {
				var r *RefusedError
				require.ErrorAs(t, err, &r)
				assert.Contains(t, r.Error(), tc.refuse)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.wait, req != nil)
		})
	}
	require.NotEmpty(t, q.submitted)
	in := q.submitted[0]
	assert.Equal(t, approval.PurposeSiteApplication, in.Purpose)
	assert.Equal(t, "app_1", in.ApplicationID)
	assert.Equal(t, "https://idp.example as client partner-prod", in.Rendering)
	assert.Equal(t, "site_application:https://idp.example|partner-prod", in.Stamp)
}

func TestDecide_ApprovedNoQueueAndQueueFailure(t *testing.T) {
	c, q := checker()
	ctx := context.Background()
	prod := &site.Environment{Name: "prod", RequiresApproval: true}
	q.approved = true
	req, err := c.Decide(ctx, owner, Change{Site: st, Name: "prod", Env: prod, Access: new(site.AccessApplication)})
	require.NoError(t, err)
	assert.Nil(t, req, "approved for this provider")

	q.approved, q.fail = false, errors.New("down")
	_, err = c.Decide(ctx, owner, Change{Site: st, Name: "prod", Env: prod, Access: new(site.AccessApplication)})
	require.ErrorContains(t, err, "requesting approval")
	var r *RefusedError
	assert.False(t, errors.As(err, &r), "a queue failure is not the caller's to correct")

	c.Approvals = nil
	_, err = c.Decide(ctx, owner, Change{Site: st, Name: "prod", Env: prod, Access: new(site.AccessApplication)})
	assert.ErrorContains(t, err, "no approvals queue")
	c.IdentityOf = nil
	_, err = c.Decide(ctx, owner, Change{Site: st, Name: "dev", Env: &site.Environment{Name: "dev"}, Access: new(site.AccessApplication)})
	assert.ErrorContains(t, err, "names no identity provider")
}
