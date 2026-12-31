package oauthclientapi

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/admin/lastused"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/oauthclient"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

const undoKind = "oauth_client"

const (
	stateWorks   = "works"
	stateRevoked = "revoked"
)

var words = map[string]string{
	stateWorks: "Working", stateRevoked: "Revoked",
	oauthclient.SourcePortal: "Administrator", oauthclient.SourceSelf: "Itself",
	oauthclient.SourceConfiguration: "Configuration file", oauthclient.SourceRemoved: "Removed from the configuration file",
}

// Row is a client with how much it is used.
type Row struct {
	oauthclient.Client
	State string `json:"state" enums:"works,revoked"`
	// People counts who is signed in through it now, each once whatever
	// address they signed in with.
	People int `json:"people" example:"34"`
	// LastUsedAt is when it last signed somebody in or renewed a sign-in.
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	addedBy    string
}

// List is the page of clients asked for.
type List struct {
	listquery.Counts
	// Enabled is false when the deployment does not run the OAuth server:
	// nobody can sign in through the clients then.
	Enabled bool  `json:"enabled"`
	Clients []Row `json:"clients"`
}

// One is a client with its place in the list the request describes.
type One struct {
	Row
	Place listquery.Place `json:"place"`
}

// Changed is a client after a change, and how to take the change back.
type Changed struct {
	oauthclient.Client
	Undo *undo.Ticket `json:"undo,omitempty"`
}

func clientList(now time.Time) listquery.Memory[Row] {
	name := func(a, b Row) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.ClientID, b.ClientID))
	}
	word := func(v string) string { return words[v] }
	return listquery.Memory[Row]{
		Text: func(c Row) []string {
			return append([]string{c.Name, c.ClientID}, c.RedirectURIs...)
		},
		Owners: func(c Row) []listquery.Owner { return []listquery.Owner{{Address: c.AddedBy, Name: c.addedBy}} },
		Name:   func(c Row) []string { return []string{c.Name, c.ClientID} },
		Filters: map[string]func(Row) []string{
			"state":     func(c Row) []string { return []string{c.State} },
			"source":    func(c Row) []string { return []string{c.Source} },
			"last_used": func(c Row) []string { return []string{lastused.Group(c.LastUsedAt, now)} },
		},
		Sorts: map[string]func(a, b Row) int{
			"name":   name,
			"added":  func(a, b Row) int { return a.AddedAt.Compare(b.AddedAt) },
			"people": func(a, b Row) int { return cmp.Compare(a.People, b.People) },
			"last":   func(a, b Row) int { return lastused.Compare(a.LastUsedAt, b.LastUsedAt) },
		},
		Default: name,
		Labels:  map[string]func(string) string{"state": word, "source": word, "last_used": lastused.Label},
	}
}

// rows handles GET /api/v1/admin/oauth-clients/list.
//
// @Summary      List OAuth clients as the page shows them
// @Description  Every program people sign in through, with who added it, how many people are signed in through it now and when it was last used. q looks through the name, the client ID, the redirect URIs and who added it. Filters: state (works, revoked), source (portal, registered_itself, configuration, removed_configuration), last_used (7d, 30d, 90d, older, never). Sorts: name, added, people, last. A secret is never returned.
// @Tags         OAuth clients
// @Produce      json
// @Param        q         query  string  false  "Words to look for"
// @Param        sort      query  string  false  "name, added, people or last; with a minus for the other direction"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "Clients on a page, 50 by default and 200 at most"
// @Success      200  {object}  List
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/oauth-clients/list [get]
func (h *handler) rows(w http.ResponseWriter, r *http.Request) {
	q, ok := h.ask(w, r)
	if !ok {
		return
	}
	out := List{Enabled: h.cfg.Enabled}
	out.Clients, out.Counts = q.list.Of(q.all, q.req)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// one handles GET /api/v1/admin/oauth-clients/{id}.
//
// @Summary      Get an OAuth client
// @Description  One client as the list shows it. With the list's own q, f.* and sort, place says where it stands in that list and which come before and after it.
// @Tags         OAuth clients
// @Produce      json
// @Param        id    path   string  true   "Client ID"
// @Param        q     query  string  false  "The list's search, for place"
// @Param        sort  query  string  false  "The list's order, for place"
// @Success      200  {object}  One
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/oauth-clients/{id} [get]
func (h *handler) one(w http.ResponseWriter, r *http.Request) {
	q, ok := h.ask(w, r)
	if !ok {
		return
	}
	id := r.PathValue(pathID)
	i := slices.IndexFunc(q.all, func(c Row) bool { return c.ClientID == id })
	if i < 0 {
		h.fail(w, r, oauthclient.ErrNotFound)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, One{Row: q.all[i], Place: q.list.Place(q.all, q.req, func(c Row) string { return c.ClientID }, id)})
}

// asked is every client and how the request wants them.
type asked struct {
	all  []Row
	list listquery.Memory[Row]
	req  listquery.Request
}

// ask reads the clients, or answers why it cannot.
func (h *handler) ask(w http.ResponseWriter, r *http.Request) (asked, bool) {
	l := clientList(time.Now())
	req, err := listquery.Read(r, l.Fields())
	if err != nil {
		listanswer.Failed(w, r, "the OAuth clients", err)
		return asked{}, false
	}
	all, err := h.all(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return asked{}, false
	}
	return asked{all: all, list: l, req: req}, true
}

func (h *handler) all(ctx context.Context) ([]Row, error) {
	var (
		clients []oauthclient.Client
		uses    map[string]oauthclient.Use
		names   = map[string]string{}
	)
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { clients, err = h.cfg.Clients.List(ctx); return err })
	g.Go(func() (err error) { uses, err = h.cfg.Clients.Uses(ctx); return err })
	g.Go(func() error {
		entries, err := h.cfg.People.Store.Directory(ctx, "")
		for _, e := range entries {
			names[e.Email] = strings.TrimSpace(e.FirstName + " " + e.LastName)
		}
		return err
	})
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the OAuth clients: %w", err)
	}
	record := h.cfg.People.Resolver.RecordOf
	out := make([]Row, 0, len(clients))
	for _, c := range clients {
		row := Row{Client: c, State: stateWorks, LastUsedAt: uses[c.ClientID].LastUsedAt, addedBy: names[record(c.AddedBy)]}
		if c.RevokedAt != nil {
			row.State = stateRevoked
		}
		people := map[string]bool{}
		for _, address := range uses[c.ClientID].People {
			people[record(address)] = true
		}
		row.People = len(people)
		out = append(out, row)
	}
	return out, nil
}

// step is what a change replaced: the client as it was, and the version the
// change gave it.
type step struct {
	oauthclient.Input
	After string `json:"after"`
}

func (h *handler) keep(r *http.Request, before oauthclient.Client, after string) *undo.Ticket {
	return h.cfg.Trail.Undo(r.Context(), undo.Step{
		Kind: undoKind, Subject: before.ClientID, By: h.author(r),
		Before: step{Input: oauthclient.Input{Name: before.Name, RedirectURIs: before.RedirectURIs}, After: after},
	})
}

func (h *handler) restore(ctx context.Context, by, id string, before json.RawMessage) error {
	var s step
	if err := json.Unmarshal(before, &s); err != nil {
		return fmt.Errorf("reading what an OAuth client was: %w", err)
	}
	_, _, err := h.cfg.Clients.Update(basedon.With(ctx, s.After), id, s.Input)
	var stale *basedon.StaleError
	if errors.As(err, &stale) || errors.Is(err, oauthclient.ErrNotFound) {
		return undo.ErrChanged
	}
	h.cfg.Trail.Record(ctx, by, toolUpdate, map[string]any{"client_id": id, "name": s.Name, "redirect_uris": s.RedirectURIs, "undone": true}, err)
	return err
}
