// Package appsignin is what the page for the sign-in of an application's
// environment asks for (#3372): the addresses to register at the sign-in
// service, the secrets that can be used, whether a change waits for approval,
// who is signed in, and two checks before anything is saved.
//
// Everything here is read by who may change the application. The checks send a
// request to an address a person typed, so they are for administrators at the
// portal and refuse a call a tool makes; a stored secret goes only to a
// service the application has saved. They go through the same egress guard as a sign-in,
// store nothing and are recorded.
package appsignin

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appaudit"
	"github.com/txn2/mcp-data-platform/internal/application/apphttp"
	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// Config is what the page reads.
type Config struct {
	DB    *sql.DB
	Actor func(*http.Request) *application.Actor
	Audit middleware.AuditLogger
	Find  func(ctx context.Context, ref string) (*application.Application, error)
	// Service signs people in; nil serves none of the routes.
	Service *appidentity.Service
	// Origins are the addresses people open an environment at.
	Origins func(ctx context.Context, a *application.Application, env string) []string
	// Secrets lists the stored secrets, without their values.
	Secrets func(ctx context.Context) ([]secretstore.Secret, error)
	// PersonaOf is the persona roles resolve to.
	PersonaOf func(roles []string) string
}

// The routes.
const (
	signInPath   = "GET /api/v1/portal/applications/{app}/environments/{env}/sign-in"
	addressPath  = "POST /api/v1/portal/applications/{app}/environments/{env}/sign-in/check-address"
	testPath     = "POST /api/v1/portal/applications/{app}/environments/{env}/sign-in/test"
	sessionsPath = "GET /api/v1/portal/applications/{app}/environments/{env}/sessions/list"
)

type pages struct{ Config }

// Mount serves the routes, none on a deployment without sign-in.
func Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler, cfg Config) {
	if cfg.Service == nil {
		return
	}
	p := &pages{cfg}
	mux.Handle(signInPath, wrap(http.HandlerFunc(p.signIn)))
	mux.Handle(addressPath, wrap(http.HandlerFunc(p.checkAddress)))
	mux.Handle(testPath, wrap(http.HandlerFunc(p.test)))
	mux.Handle(sessionsPath, wrap(http.HandlerFunc(p.sessions)))
}

// place is the application and the environment of a request, and who makes it.
type place struct {
	app   *application.Application
	env   string
	actor application.Actor
}

// at is the place of a request by somebody who may change the application.
func (p *pages) at(w http.ResponseWriter, r *http.Request) (place, bool) {
	actor, ok := apphttp.ActorOf(w, r, p.Actor)
	if !ok {
		return place{}, false
	}
	a, err := p.Find(r.Context(), r.PathValue("app"))
	if err != nil {
		apphttp.Answer(w, nil, err)
		return place{}, false
	}
	if !a.MayEdit(actor) {
		apphttp.Answer(w, nil, appidentity.ErrNotAllowed)
		return place{}, false
	}
	env := r.PathValue("env")
	if !slices.ContainsFunc(a.Environments, func(e application.Environment) bool { return e.Name == env }) {
		httpjson.WriteError(w, http.StatusNotFound, "the application has no environment "+env)
		return place{}, false
	}
	return place{app: a, env: env, actor: actor}, true
}

// signIn is the sign-in of one environment.
type signIn struct {
	// Callbacks are the redirect addresses to register at the sign-in service.
	Callbacks []string `json:"callbacks" example:"https://order-system.pages.example.com/_auth/app/callback"`
	// Secrets are the names of the stored secrets the caller can use here.
	Secrets []string `json:"secrets" example:"order-system-sign-in"`
	// Version goes with the first save of a sign-in service, in the If-Match
	// header.
	Version string `json:"version" example:"4b1c0f2e99a7d035"`
	// Approval is the change that waits for an administrator, null for none.
	Approval *waiting `json:"approval"`
	// SignedIn is how many people are signed in.
	SignedIn int `json:"signed_in" example:"41"`
	// MayCheck is whether the caller may use the two checks.
	MayCheck bool `json:"may_check"`
}

// waiting is a change nobody has decided yet.
type waiting struct {
	ID string    `json:"id" example:"apr_1f3a..."`
	By string    `json:"by" example:"dana@example.com"`
	At time.Time `json:"at"`
}

// signIn answers what the sign-in form of an environment needs.
//
// @Summary      What the sign-in of an application environment needs
// @Description  The redirect addresses to register at the sign-in service (callbacks, one for each address people open the environment at), the names of the stored secrets the caller can choose, the version a save sends in If-Match, the change that waits for approval, and how many people are signed in. The sign-in service itself is in GET /portal/applications/{app}/identity. For the owner and administrators.
// @Param        app  path  string  true  "Application name or id"
// @Param        env  path  string  true  "Environment"
// @Success      200  {object}  signIn
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/environments/{env}/sign-in [get]
func (p *pages) signIn(w http.ResponseWriter, r *http.Request) {
	at, ok := p.at(w, r)
	if !ok {
		return
	}
	out, err := p.describe(r.Context(), at)
	apphttp.Answer(w, out, err)
}

// mayCheck is whether the two checks answer: an administrator at the portal.
func mayCheck(ctx context.Context, at place) bool { return at.actor.Admin && !selfcall.ByTool(ctx) }

func (p *pages) describe(ctx context.Context, at place) (*signIn, error) {
	out := &signIn{Callbacks: []string{}, Secrets: []string{}, Version: appidentity.VersionOf(nil), MayCheck: mayCheck(ctx, at)}
	for _, origin := range p.Origins(ctx, at.app, at.env) {
		out.Callbacks = append(out.Callbacks, origin+appidentity.PathCallback)
	}
	secrets, err := p.Secrets(ctx)
	if err != nil {
		return nil, err
	}
	persona := p.PersonaOf(at.actor.Roles)
	for _, s := range secrets {
		if usable(s, persona, at.actor.Admin) {
			out.Secrets = append(out.Secrets, s.Name)
		}
	}
	providers, err := p.Service.Store.Providers(ctx, at.app.ID)
	if err != nil {
		return nil, err
	}
	for i := range providers {
		if providers[i].Environment == at.env {
			out.Version = providers[i].Version
		}
	}
	live, err := p.Service.Store.SessionCounts(ctx, at.app.ID, time.Now())
	if err != nil {
		return nil, err
	}
	out.SignedIn = live[at.env]
	if out.Approval, err = p.pending(ctx, at); err != nil {
		return nil, err
	}
	return out, nil
}

// usable is the rule the save asks of a secret, answered without its value.
func usable(s secretstore.Secret, persona string, admin bool) bool {
	if s.Kind == secretstore.KindTOTP || s.Waiting || !slices.Contains(s.AllowConnections, appidentity.SecretUse) {
		return false
	}
	return admin || secretstore.Allowed(s, appidentity.SecretUse, persona) == nil
}

func (p *pages) pending(ctx context.Context, at place) (*waiting, error) {
	rows, err := p.DB.QueryContext(ctx, `
		SELECT id, requester_email, created_at FROM approval_requests
		 WHERE subject_kind = 'application_environment' AND purpose = 'application_identity'
		   AND application_id = $1 AND target = $2 AND status = 'pending'
		 ORDER BY created_at DESC LIMIT 1`, at.app.ID, at.env)
	if err != nil {
		return nil, fmt.Errorf("reading what waits for approval: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var found *waiting
	for rows.Next() {
		found = &waiting{}
		if err := rows.Scan(&found.ID, &found.By, &found.At); err != nil {
			return nil, fmt.Errorf("reading what waits for approval: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading what waits for approval: %w", err)
	}
	return found, nil
}

// checked is what a check found.
type checked struct {
	// Outcome is found or works; no_answer (no sign-in service answers at the
	// address), private_address (it is inside the network and not on the list
	// of the administrators), refused (the client ID or the secret), unclear
	// (the service answered something that does not say), or not_saved (a
	// stored secret for a service that is not saved here; nothing was sent).
	Outcome string `json:"outcome" enums:"found,works,no_answer,private_address,refused,unclear,not_saved" example:"found"`
	// Host is where the sign-in service was found.
	Host string `json:"host,omitempty" example:"login.example.com"`
	// Detail is the outcome in words, "" for a good one.
	Detail string `json:"detail,omitempty"`
}

// words says each outcome that is not good.
var words = map[string]string{
	appidentity.CheckNoAnswer: "No sign-in service responded at this address. Copy the address from the settings of the sign-in service, where it is often called “issuer”.",
	appidentity.CheckPrivate:  "This is a private network address. An administrator can allow it under Admin > Settings > Sites, in “Allowed private address ranges”.",
	appidentity.CheckRefused:  "The sign-in service rejected the client secret. Select another secret or create a new one in the sign-in service.",
	appidentity.CheckNotSaved: "A stored secret can be tested only after the settings have been saved. Save the settings first or enter the secret.",
	appidentity.CheckUnclear:  "The sign-in service responded but did not confirm the client ID and secret. Save the settings and sign in once to test them.",
}

// checkRequest is what a check reads. The address check needs only the issuer.
type checkRequest struct {
	Issuer       string `json:"issuer" example:"https://login.example.com"`
	ClientID     string `json:"client_id" example:"order-system"`
	ClientSecret string `json:"client_secret" example:"order-system-sign-in"`
	// TypedSecret is the secret itself, in place of the name of a stored one,
	// for a service that is not saved yet. It is kept nowhere.
	TypedSecret string `json:"typed_secret,omitempty" example:"a-secret-typed-to-test-it"`
}

// maxCheckBody bounds a check's body.
const maxCheckBody = 16 << 10

// checking reads a check's request, by an administrator.
func (p *pages) checking(w http.ResponseWriter, r *http.Request) (place, checkRequest, bool) {
	var in checkRequest
	at, ok := p.at(w, r)
	if !ok {
		return at, in, false
	}
	if !at.actor.Admin {
		httpjson.WriteError(w, http.StatusForbidden, "Only administrators can test a sign-in service. The settings are also checked when they are saved.")
		return at, in, false
	}
	if selfcall.ByTool(r.Context()) {
		httpjson.WriteError(w, http.StatusForbidden, "A sign-in service can be tested only in the portal. The settings are also checked when they are saved.")
		return at, in, false
	}
	if err := httpjson.DecodeBody(w, r, &in, maxCheckBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "send the issuer, and for the test the client_id and the name of the client_secret")
		return at, in, false
	}
	return at, in, true
}

// check is one check that was made, by the command it is recorded as.
type check struct {
	at      place
	in      checkRequest
	command string
}

func (p *pages) found(w http.ResponseWriter, r *http.Request, c check, out checked, err error) {
	at, in := c.at, c.in
	out.Detail = words[out.Outcome]
	appaudit.Record(p.Audit, appaudit.Act{Request: r, Actor: at.actor, Command: c.command, Err: err, Params: map[string]any{
		"application": at.app.Name, "environment": at.env, "issuer": in.Issuer, "client_id": in.ClientID,
		"client_secret_ref": appidentity.SecretName(in.ClientSecret), "outcome": out.Outcome,
	}})
	apphttp.Answer(w, out, err)
}

// checkAddress answers whether a sign-in service is at an address.
//
// @Summary      Check the address of a sign-in service
// @Description  Reads the description of the sign-in service at the address, before it is saved, and tells the host it was found at. Stores nothing. An address inside the network is refused without a request unless the administrators listed it. For administrators in the portal, not for a call made by a tool (403); recorded in the audit log.
// @Accept       json
// @Param        app   path  string        true  "Application name or id"
// @Param        env   path  string        true  "Environment"
// @Param        body  body  checkRequest  true  "The issuer"
// @Success      200  {object}  checked
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/environments/{env}/sign-in/check-address [post]
func (p *pages) checkAddress(w http.ResponseWriter, r *http.Request) {
	at, in, ok := p.checking(w, r)
	if !ok {
		return
	}
	in.ClientID, in.ClientSecret, in.TypedSecret = "", "", ""
	host, outcome, err := p.Service.CheckIssuer(r.Context(), in.Issuer)
	p.found(w, r, check{at: at, in: in, command: "check_sign_in_address"}, checked{Outcome: outcome, Host: host}, err)
}

// test answers whether a sign-in service accepts a client ID and a secret.
//
// @Summary      Test the client ID and secret of a sign-in service
// @Description  Asks the sign-in service whether it accepts the client ID and the secret, by trading a code it never issued. client_secret names a stored secret, which is sent only to an issuer that is saved for this application: for another one the outcome is not_saved and no request is made. typed_secret is the secret itself, to test a service before it is saved. Nobody is signed in and nothing is stored; no secret is answered or recorded. For administrators in the portal, not for a call made by a tool (403); recorded in the audit log.
// @Accept       json
// @Param        app   path  string        true  "Application name or id"
// @Param        env   path  string        true  "Environment"
// @Param        body  body  checkRequest  true  "The issuer, the client ID, and the name of a stored secret or a typed one"
// @Success      200  {object}  checked
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/environments/{env}/sign-in/test [post]
func (p *pages) test(w http.ResponseWriter, r *http.Request) {
	at, in, ok := p.checking(w, r)
	if !ok {
		return
	}
	outcome, err := p.Service.CheckClient(r.Context(), at.actor, appidentity.Trial{
		ApplicationID: at.app.ID, Issuer: in.Issuer, ClientID: in.ClientID, ClientSecret: in.ClientSecret,
		Persona: p.PersonaOf(at.actor.Roles), Typed: in.TypedSecret,
	})
	p.found(w, r, check{at: at, in: in, command: "test_sign_in"}, checked{Outcome: outcome}, err)
}

// person is somebody who is signed in.
type person struct {
	// ID ends the session: DELETE .../sessions/{id}.
	ID    string `json:"id" example:"as_3f9c0d2a7b1e"`
	Name  string `json:"name" example:"Kim Park"`
	Email string `json:"email" example:"kim@supplier.example.com"`
	// Subject is the person's ID in the sign-in service.
	Subject    string    `json:"subject" example:"8f2c6112"`
	Issuer     string    `json:"issuer" example:"https://login.example.com"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
	// EndsAt is when the session ends if the person does nothing more.
	EndsAt time.Time `json:"ends_at"`
}

type people struct {
	Items []person `json:"items"`
	listquery.Counts
}

// The columns of a session's times.
const (
	signedInAt   = "s.created_at"
	lastActiveAt = "s.last_seen_at"
)

const errSignedIn = "listing who is signed in: %w"

// live is the list of an environment's sessions that have not ended.
func live(at place) listquery.SQL {
	order := func(column string) string { return "COALESCE(NULLIF(s." + column + ", ''), s.subject)" }
	return listquery.SQL{
		From: "application_sessions s",
		Reach: sq.And{
			sq.Eq{"s.application_id": at.app.ID, "s.environment": at.env, "s.ended_at": nil},
			sq.Expr("s.expires_at > NOW() AND s.last_seen_at + make_interval(secs => s.idle_seconds) > NOW()"),
		},
		Search: func(text string) sq.Sqlizer { return listquery.Contains(text, "s.name", "s.email", "s.subject") },
		Named:  []string{"s.name", "s.email"},
		Filters: map[string]listquery.Filter{
			"signed_in": {Time: signedInAt}, "active": {Time: lastActiveAt},
		},
		Sorts:   map[string]string{"name": "lower(" + order("name") + ")", "active": lastActiveAt, "signed_in": signedInAt},
		Default: "s.last_seen_at DESC",
		Tie:     "s.public_id",
	}
}

// personColumns are what a session reads.
var personColumns = []string{
	"s.public_id", "s.name", "s.email", "s.subject", "s.issuer", signedInAt, lastActiveAt,
	"LEAST(s.expires_at, s.last_seen_at + make_interval(secs => s.idle_seconds))",
}

// sessions answers who is signed in to an environment.
//
// @Summary      List the people signed in to an application environment
// @Description  The people signed in now through the environment's own sign-in service, the last active first, a page at a time. q looks through the name, the address and the ID in the sign-in service; f.active and f.signed_in (1h, 24h, 7d, 30d or days); sort name, active or signed_in. DELETE .../sessions/{id} signs one out and DELETE .../sessions everybody. For the owner and administrators.
// @Param        app       path   string   true   "Application name or id"
// @Param        env       path   string   true   "Environment"
// @Param        q         query  string   false  "Words to look for"
// @Param        sort      query  string   false  "name, active or signed_in; a leading minus turns it round"
// @Param        page      query  integer  false  "Page, from 1"
// @Param        per_page  query  integer  false  "At most 200"
// @Success      200  {object}  people
// @Tags         Applications
// @Produce      json
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/environments/{env}/sessions/list [get]
func (p *pages) sessions(w http.ResponseWriter, r *http.Request) {
	at, ok := p.at(w, r)
	if !ok {
		return
	}
	list := live(at)
	req, err := listquery.Read(r, list.Fields())
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	out, err := p.page(r.Context(), list, req)
	apphttp.Answer(w, out, err)
}

func (p *pages) page(ctx context.Context, list listquery.SQL, req listquery.Request) (*people, error) {
	q, err := list.Rows(req, personColumns...)
	if err != nil {
		return nil, fmt.Errorf(errSignedIn, err)
	}
	rows, err := q.RunWith(p.DB).QueryContext(ctx)
	if err != nil {
		return nil, fmt.Errorf(errSignedIn, err)
	}
	defer func() { _ = rows.Close() }()
	out := &people{Items: []person{}}
	for rows.Next() {
		var s person
		if err := rows.Scan(&s.ID, &s.Name, &s.Email, &s.Subject, &s.Issuer, &s.CreatedAt, &s.LastSeenAt, &s.EndsAt); err != nil {
			return nil, fmt.Errorf(errSignedIn, err)
		}
		s.Name = strings.TrimSpace(s.Name)
		out.Items = append(out.Items, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(errSignedIn, err)
	}
	if out.Counts, err = list.Count(ctx, p.DB, req); err != nil {
		return nil, err
	}
	return out, nil
}
