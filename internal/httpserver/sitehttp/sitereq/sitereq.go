// Package sitereq is what the routes of one site's pages share (#3584): who
// asks, which site they mean, what of it they may know, and how an answer or a
// refusal is written.
package sitereq

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/teamhttp"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitedomain"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
)

// maxBody bounds a request's JSON.
const maxBody = 1 << 20

// Scope is a caller and one site as they may know it.
type Scope struct {
	teamhttp.Caller
	Site  *site.Site
	Perms sitesvc.Permissions
	// Open are the environments the caller can open; every one for someone who
	// manages the site.
	Open []string
}

// Sees reports whether the caller may know of an environment.
func (s *Scope) Sees(env string) bool {
	return slices.Contains(s.Open, env)
}

// Deps is what every such route is given.
type Deps struct {
	Sites *sitesvc.Service
	// Who is the caller; on a refusal it has answered the request itself.
	Who func(w http.ResponseWriter, r *http.Request) (teamhttp.Caller, *http.Request, bool)
	// Fail answers an error of the site services.
	Fail func(w http.ResponseWriter, r *http.Request, err error)
}

// Scope resolves the site a request names. A site of which the caller can open
// nothing answers as one that is not there.
func (d Deps) Scope(w http.ResponseWriter, r *http.Request) (*Scope, *http.Request, bool) {
	c, r, ok := d.Who(w, r)
	if !ok {
		return nil, nil, false
	}
	s, err := d.scopeOf(r, c)
	if err != nil {
		d.Fail(w, r, err)
		return nil, nil, false
	}
	return s, r, true
}

func (d Deps) scopeOf(r *http.Request, c teamhttp.Caller) (*Scope, error) {
	st, err := d.Sites.Find(r.Context(), r.PathValue("site"))
	if err != nil {
		return nil, err
	}
	s := &Scope{Caller: c, Site: st}
	seen, err := d.Sites.See(r.Context(), c.Actor, st)
	if err != nil {
		return nil, err
	}
	s.Perms = seen.Perms
	for _, e := range seen.Site.Environments {
		s.Open = append(s.Open, e.Name)
	}
	return s, nil
}

// Managed is Scope for someone who manages the site, and refuses anyone else.
func (d Deps) Managed(w http.ResponseWriter, r *http.Request) (*Scope, *http.Request, bool) {
	s, r, ok := d.Scope(w, r)
	if ok && !s.Perms.Manage {
		d.Fail(w, r, site.ErrNotAllowed)
		return nil, nil, false
	}
	return s, r, ok
}

// Refuse answers an error: a list asked for wrongly, a change somebody else
// made first, or one of the site services'.
func (d Deps) Refuse(w http.ResponseWriter, r *http.Request, err error) {
	if bad, ok := errors.AsType[*listquery.RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, bad.Msg)
		return
	}
	if taken, ok := errors.AsType[*sitedomain.TakenError](err); ok {
		httpjson.WriteError(w, http.StatusConflict, taken.Error())
		return
	}
	if basedon.Write(w, err) {
		return
	}
	d.Fail(w, r, err)
}

// WriteJSON answers v.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = wirejson.Encode(w, v)
}

// Decode reads a request's JSON into v, answering the request itself when it
// is none.
func Decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the request body is not valid JSON")
		return false
	}
	return true
}

// CheckText refuses a text of more than most characters, naming the field.
func CheckText(field, text string, most int) error {
	if n := utf8.RuneCountInString(text); n > most {
		return &sitesvc.RefusedError{Msg: fmt.Sprintf("%s has %d characters. It can have at most %d.", field, n, most)}
	}
	return nil
}
