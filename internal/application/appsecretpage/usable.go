package appsecretpage

import (
	"net/http"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/apphttp"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
)

const usablePath = "GET /api/v1/portal/applications/{app}/secrets/usable"

// usableSecret is a stored secret the caller may name in the application.
type usableSecret struct {
	Name string `json:"name" example:"supplier-key"`
	Kind string `json:"kind" enums:"value,totp" example:"value"`
	// Placeholder is what is written in its place, in a variable or a request.
	Placeholder string `json:"placeholder" example:"{{secret:supplier-key}}"`
	// Connections are the ones it may be sent through, of those the caller may
	// use.
	Connections []string `json:"connections"`
	// Waiting is true until an administrator enters its value; a request that
	// needs it is refused until then.
	Waiting bool `json:"waiting"`
}

type usableSecrets struct {
	Items []usableSecret `json:"items"`
	listquery.Counts
}

// usableBy is the secrets a caller may use: the rule that is applied when a
// request is sent (secretstore.Allowed), asked for each connection the caller
// reaches. One the caller may use nowhere is not told of in any way.
func usableBy(all []secretstore.Secret, reached []string, persona string, admin bool) []usableSecret {
	out := []usableSecret{}
	for _, s := range all {
		conns := []string{}
		for _, c := range reached {
			if admin && slices.Contains(s.AllowConnections, c) || secretstore.Allowed(s, c, persona) == nil {
				conns = append(conns, c)
			}
		}
		if len(conns) == 0 {
			continue
		}
		u := usableSecret{Name: s.Name, Kind: s.Kind, Placeholder: "{{secret:" + s.Name + "}}", Connections: conns, Waiting: s.Waiting}
		if s.Kind == secretstore.KindTOTP {
			u.Placeholder = "{{totp:" + s.Name + "}}"
		}
		out = append(out, u)
	}
	return out
}

func usableLister() listquery.Memory[usableSecret] {
	name := func(a, b usableSecret) int { return strings.Compare(a.Name, b.Name) }
	return listquery.Memory[usableSecret]{
		Text:    func(s usableSecret) []string { return []string{s.Name} },
		Name:    func(s usableSecret) []string { return []string{s.Name} },
		Filters: map[string]func(usableSecret) []string{"connection": func(s usableSecret) []string { return s.Connections }},
		Sorts:   map[string]func(a, b usableSecret) int{"name": name},
		Default: name,
	}
}

// usable answers the secrets the caller may name in the application.
//
// @Summary      List the stored secrets the caller may use in an application
// @Description  The names of the secrets an administrator stored that the caller may use, a page at a time, never a value: those whose allow_personas is empty or holds the caller's persona, and that may be sent through a connection the caller may use (connections). An administrator may use every one. placeholder is what to write in a variable. A secret the caller may not use is not told of, here or in the counts. An automation is held to its own author's persona when it runs, which may be another person's. q looks through the name; f.connection (a connection's name); sort name. For the owner and administrators.
// @Param        app       path   string   true   "Application name or id"
// @Param        q         query  string   false  "Words to look for"
// @Param        sort      query  string   false  "name; a leading minus turns it round"
// @Param        page      query  integer  false  "Page, from 1"
// @Param        per_page  query  integer  false  "At most 200"
// @Success      200  {object}  usableSecrets
// @Tags         Applications
// @Produce      json
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/secrets/usable [get]
func (cfg Config) usable(w http.ResponseWriter, r *http.Request) {
	actor, ok := apphttp.ActorOf(w, r, cfg.Actor)
	if !ok {
		return
	}
	// The panel is refused to everyone who does not manage the application.
	if _, err := cfg.Panel(r.Context(), actor, r.PathValue("app")); err != nil {
		apphttp.Answer(w, nil, err)
		return
	}
	lister := usableLister()
	req, err := listquery.Read(r, lister.Fields())
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	all, err := cfg.Stored(r.Context())
	if err != nil {
		apphttp.Answer(w, nil, err)
		return
	}
	out := usableSecrets{}
	out.Items, out.Counts = lister.Of(usableBy(all, cfg.Reaches(r.Context(), actor), cfg.personaOf(actor), actor.Admin), req)
	apphttp.Answer(w, out, nil)
}

func (cfg Config) personaOf(actor application.Actor) string {
	if cfg.PersonaOf == nil {
		return ""
	}
	return cfg.PersonaOf(actor.Roles)
}
