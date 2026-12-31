// Package appsecretpage is the list of an application's secrets as its page
// shows it (#3377): searched and filtered by whom a secret is for, with the
// connections that can receive them and whether each is still there. Never a
// value.
package appsecretpage

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/apphttp"
	"github.com/txn2/mcp-data-platform/internal/application/appsecret"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
)

// Config is what the page reads.
type Config struct {
	Actor func(*http.Request) *application.Actor
	// Panel is the application's secrets for who may manage them.
	Panel func(ctx context.Context, actor application.Actor, ref string) (appsecret.Panel, error)
	// Names is the full name of each address that has one.
	Names func(ctx context.Context, emails []string) (map[string]string, error)
	// Reaches is the connections the caller may use.
	Reaches func(ctx context.Context, actor application.Actor) []string
	// Stored is every secret an administrator stored, without values; nil
	// leaves out the list of those the caller may use.
	Stored func(ctx context.Context) ([]secretstore.Secret, error)
	// PersonaOf is the persona of roles, "" for none.
	PersonaOf func(roles []string) string
}

const listPath = "GET /api/v1/portal/applications/{app}/secrets/list"

// Mount serves the list; nothing on a deployment without application secrets.
func Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler, cfg Config) {
	if cfg.Panel == nil {
		return
	}
	mux.Handle(listPath, wrap(cfg.list()))
	if cfg.Stored != nil {
		mux.Handle(usablePath, wrap(http.HandlerFunc(cfg.usable)))
	}
}

// connection is one that can receive the secrets.
type connection struct {
	Name string `json:"name" example:"supplier-api"`
	// Available is false for one that was deleted or that the caller may not
	// use; which of the two is not told, except to an administrator, who may
	// use every one there is.
	Available bool `json:"available"`
}

// secrets is one page of the list.
type secrets struct {
	Items []secretstore.AppSecret `json:"items"`
	listquery.Counts
	Prefix      string       `json:"prefix" example:"app/order-system/"`
	Connections []connection `json:"connections"`
	// Version goes with a save of the connections, in the If-Match header.
	Version string `json:"version" example:"2f7ce0b41d9a6583"`
}

// The filter "for": the application's own secrets, or one person's.
const (
	forEveryone = "everyone"
	forPerson   = "person"
)

// lister is the list, names being those of the people secrets are for.
func lister(names map[string]string) listquery.Memory[secretstore.AppSecret] {
	name := func(a, b secretstore.AppSecret) int {
		if c := strings.Compare(a.Secret, b.Secret); c != 0 {
			return c
		}
		return strings.Compare(a.Person, b.Person)
	}
	return listquery.Memory[secretstore.AppSecret]{
		Text: func(s secretstore.AppSecret) []string {
			return []string{s.Secret}
		},
		Owners: func(s secretstore.AppSecret) []listquery.Owner {
			return []listquery.Owner{{Address: s.Person, Name: names[strings.ToLower(s.Person)]}}
		},
		Name: func(s secretstore.AppSecret) []string { return []string{s.Secret} },
		Filters: map[string]func(secretstore.AppSecret) []string{
			"for": func(s secretstore.AppSecret) []string {
				if s.Person == "" {
					return []string{forEveryone}
				}
				return []string{forPerson}
			},
			"person": func(s secretstore.AppSecret) []string {
				if s.Person == "" {
					return nil
				}
				return []string{strings.ToLower(s.Person)}
			},
		},
		Times: map[string]func(secretstore.AppSecret) time.Time{"entered": func(s secretstore.AppSecret) time.Time { return s.SetAt }},
		Sorts: map[string]func(a, b secretstore.AppSecret) int{
			"name":    name,
			"entered": func(a, b secretstore.AppSecret) int { return a.SetAt.Compare(b.SetAt) },
		},
		Default: name,
		Labels:  map[string]func(string) string{"person": func(email string) string { return names[email] }},
	}
}

// list answers an application's secrets.
//
// @Summary      List the secrets of an application with filters
// @Description  The secrets the application stored, a page at a time, never a value: the name its automations use, whom it is for ("" for everyone), and who entered it and when. q looks through the name and the person; f.for (everyone, person), f.person (an address), f.entered (1h, 24h, 7d, 30d or days); sort name or entered. connections are the ones that can receive the secrets; available is false for one that was deleted or that the caller may not use. version goes back in If-Match with PUT .../secret-connections. For the owner and administrators.
// @Param        app       path   string   true   "Application name or id"
// @Param        q         query  string   false  "Words to look for"
// @Param        sort      query  string   false  "name or entered; a leading minus turns it round"
// @Param        page      query  integer  false  "Page, from 1"
// @Param        per_page  query  integer  false  "At most 200"
// @Success      200  {object}  secrets
// @Tags         Applications
// @Produce      json
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/secrets/list [get]
func (cfg Config) list() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := apphttp.ActorOf(w, r, cfg.Actor)
		if !ok {
			return
		}
		panel, err := cfg.Panel(r.Context(), actor, r.PathValue("app"))
		if err != nil {
			apphttp.Answer(w, nil, err)
			return
		}
		names, err := cfg.namesOf(r.Context(), panel.Secrets)
		if err != nil {
			apphttp.Answer(w, nil, err)
			return
		}
		all := lister(names)
		req, err := listquery.Read(r, all.Fields())
		if refused, ok := errors.AsType[*listquery.RefusedError](err); ok {
			httpjson.WriteError(w, http.StatusBadRequest, refused.Error())
			return
		}
		out := secrets{Prefix: panel.Prefix, Version: panel.Version, Connections: []connection{}}
		out.Items, out.Counts = all.Of(panel.Secrets, req)
		reached := cfg.Reaches(r.Context(), actor)
		for _, c := range panel.Connections {
			out.Connections = append(out.Connections, connection{Name: c, Available: slices.Contains(reached, c)})
		}
		apphttp.Answer(w, out, nil)
	}
}

// namesAtOnce is how many addresses are named in one statement.
const namesAtOnce = 100

func (cfg Config) namesOf(ctx context.Context, list []secretstore.AppSecret) (map[string]string, error) {
	people := []string{}
	for _, s := range list {
		if email := strings.ToLower(s.Person); email != "" && !slices.Contains(people, email) {
			people = append(people, email)
		}
	}
	out := map[string]string{}
	for some := range slices.Chunk(people, namesAtOnce) {
		names, err := cfg.Names(ctx, some)
		if err != nil {
			return nil, err
		}
		maps.Copy(out, names)
	}
	return out, nil
}
