package codeversions

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptdialect"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
)

// Library is one library the saved code loads.
type Library struct {
	// Name is the name in the load, and ID, DisplayName and Owner the
	// automation it is; a vendor's library has a Vendor instead.
	Name        string `json:"name" example:"dates-and-holidays"`
	ID          string `json:"id,omitempty" example:"3f0c6c1e-8f5d-4f7e-9b1a-2f6d1c0a9e55"`
	DisplayName string `json:"display_name" example:"Dates and holidays"`
	Owner       string `json:"owner,omitempty" example:"sam@example.com"`
	Vendor      string `json:"vendor,omitempty" example:"Vectorline"`
	// Version is the version it loads and Line the line of the code; Functions
	// are the ones it takes from it.
	Version   int      `json:"version" example:"11"`
	Line      int      `json:"line" example:"3"`
	Functions []string `json:"functions" example:"is_holiday"`
	// Newest is the newest version, 0 when it is not known to the caller, and
	// Newer the versions that this one does not have, newest first.
	Newest int     `json:"newest" example:"12"`
	Newer  []Newer `json:"newer"`
	// Problem is missing for a library that is no longer there, not_trusted
	// for a vendor none of whose connections is trusted, and hidden for a
	// vendor whose catalog the caller does not see.
	Problem string `json:"problem,omitempty" enums:"missing,not_trusted,hidden"`
}

// Newer is a newer version of a library.
type Newer struct {
	Version       int       `json:"version" example:"12"`
	ChangeSummary string    `json:"change_summary,omitempty" example:"Holidays for 2027 are included."`
	SavedBy       string    `json:"saved_by,omitempty" example:"sam@example.com"`
	SavedAt       time.Time `json:"saved_at"`
}

// Libraries is what an automation loads.
type Libraries struct {
	Libraries []Library `json:"libraries"`
	// Version is the automation's version the list is about.
	Version int `json:"version" example:"9"`
}

// The problems of a library.
const (
	libraryMissing    = "missing"
	libraryNotTrusted = "not_trusted"
	libraryHidden     = "hidden"
)

// loaded is one library as the code loads it, over all its load lines.
type loaded struct {
	name      string
	version   int
	line      int
	functions []string
}

func loadedBy(source string) []loaded {
	file, err := scriptdialect.Options.Parse("script", source, 0)
	if err != nil {
		return nil
	}
	var out []loaded
	for _, one := range loadStatements(file) {
		ref, err := scriptlib.ParseModule(one.module)
		if err != nil {
			continue
		}
		at := slices.IndexFunc(out, func(l loaded) bool { return l.name == ref.Name && l.version == ref.Version })
		if at < 0 {
			at = len(out)
			out = append(out, loaded{name: ref.Name, version: ref.Version, line: one.line, functions: []string{}})
		}
		for _, name := range one.functions {
			if !slices.Contains(out[at].functions, name) {
				out[at].functions = append(out[at].functions, name)
			}
		}
	}
	return out
}

// libraries answers what the automation loads.
//
// @Summary      List the libraries an automation uses
// @Description  Each library the saved code loads, the ones with a newer version first: the version and the line, the functions it takes, who owns the library, and the newer versions with what each changed. A vendor's library names the vendor; its newer versions are told to people who can open the vendor's catalog.
// @Tags         Scripts
// @Produce      json
// @Param        id  path  string  true  "Script ID"
// @Success      200  {object}  Libraries
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/libraries [get]
func (a *api) libraries(w http.ResponseWriter, r *http.Request, au *automation) {
	uses := loadedBy(au.source)
	out := Libraries{Libraries: make([]Library, 0, len(uses)), Version: au.version}
	own := []string{}
	for _, l := range uses {
		out.Libraries = append(out.Libraries, Library{Name: l.name, DisplayName: l.name, Version: l.version, Line: l.line, Functions: l.functions, Newer: []Newer{}})
		if !scriptlib.IsNamespaced(l.name) {
			own = append(own, l.name)
		}
	}
	known, err := a.known(r.Context(), own)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for i := range out.Libraries {
		l := &out.Libraries[i]
		if scriptlib.IsNamespaced(l.Name) {
			if err := a.vendorLibrary(r.Context(), l); err != nil {
				a.fail(w, r, err)
				return
			}
			continue
		}
		l.complete(known[l.Name])
	}
	slices.SortStableFunc(out.Libraries, func(x, y Library) int { return cmp.Compare(min(len(y.Newer), 1), min(len(x.Newer), 1)) })
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// complete adds what is known of a library of the platform, nil for one that is
// gone.
func (l *Library) complete(found *Library) {
	if found == nil {
		l.Problem = libraryMissing
		return
	}
	l.ID, l.DisplayName, l.Owner, l.Newest = found.ID, found.DisplayName, found.Owner, found.Newest
	for _, n := range found.Newer {
		if n.Version > l.Version {
			l.Newer = append(l.Newer, n)
		}
	}
}

// known is the platform's own libraries of the names, with all their versions.
func (a *api) known(ctx context.Context, names []string) (map[string]*Library, error) {
	out := map[string]*Library{}
	if len(names) == 0 {
		return out, nil
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT s.name, s.id::text, COALESCE(NULLIF(s.display_name, ''), s.name), s.owner_email, s.version,
		       v.version, v.change_summary, v.author, v.created_at
		  FROM scripts s JOIN script_versions v ON v.script_id = s.id AND v.status = 'applied'
		 WHERE s.library AND s.name = ANY($1) ORDER BY s.name, v.version DESC`, pq.Array(names))
	if err != nil {
		return nil, fmt.Errorf("reading the libraries: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var l Library
		var n Newer
		if err := rows.Scan(&l.Name, &l.ID, &l.DisplayName, &l.Owner, &l.Newest, &n.Version, &n.ChangeSummary, &n.SavedBy, &n.SavedAt); err != nil {
			return nil, fmt.Errorf("reading a library: %w", err)
		}
		n.SavedAt = n.SavedAt.UTC()
		if out[l.Name] == nil {
			out[l.Name] = &l
		}
		out[l.Name].Newer = append(out[l.Name].Newer, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the libraries: %w", err)
	}
	return out, nil
}

func (a *api) vendorLibrary(ctx context.Context, l *Library) error {
	l.Vendor, _, _ = strings.Cut(l.Name, "/")
	l.Problem = libraryHidden
	if a.Vendors == nil {
		return nil
	}
	found, err := a.Vendors.Versions(ctx, l.Name)
	if err != nil {
		return fmt.Errorf("reading a vendor's library: %w", err)
	}
	l.Problem = ""
	switch {
	case !found.Trusted:
		l.Problem = libraryNotTrusted
	case !found.Seen:
		l.Problem = libraryHidden
	}
	if !found.Seen {
		return nil
	}
	l.Vendor = cmp.Or(found.Vendor, l.Vendor)
	for _, v := range found.Versions {
		l.Newest = max(l.Newest, v.Version)
		if v.Version > l.Version {
			l.Newer = append(l.Newer, Newer{Version: v.Version, ChangeSummary: v.Description, SavedAt: v.At.UTC()})
		}
	}
	return nil
}

// Changes is what one version of a library changes for an automation that
// loads another.
type Changes struct {
	Name string `json:"name" example:"dates-and-holidays"`
	From int    `json:"from" example:"11"`
	To   int    `json:"to" example:"12"`
	// Functions are the ones that are new, changed or gone.
	Functions []Function `json:"functions"`
	// Fits is that every function the automation uses is still there.
	Fits bool `json:"fits"`
}

// changes answers what a version of a library changes for this automation.
//
// @Summary      Compare two versions of a library an automation uses
// @Description  The functions of the library that are new, changed or gone from the version the automation loads to the version to, and which of them the automation uses. A function counts as changed too when something it uses in the library is.
// @Tags         Scripts
// @Produce      json
// @Param        id    path   string  true  "Script ID"
// @Param        name  query  string  true  "The library, as the code loads it"
// @Param        to    query  int     true  "The other version"
// @Success      200  {object}  Changes
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/libraries/changes [get]
func (a *api) changes(w http.ResponseWriter, r *http.Request, au *automation) {
	uses, out, ok := a.compared(w, r, au, r.URL.Query().Get("name"), numbered(r.URL.Query().Get("to")))
	if ok {
		out.From = uses.version
		httpjson.WriteJSON(w, http.StatusOK, out)
	}
}

// compared reads both versions of a library the automation loads, writing the
// refusal when it loads none of the name or there is no such version.
func (a *api) compared(w http.ResponseWriter, r *http.Request, au *automation, name string, to int) (loaded, *Changes, bool) {
	use, ok := usedOf(au.source, name, to)
	if !ok {
		httpjson.WriteError(w, http.StatusBadRequest, "The saved code does not use this library.")
		return loaded{}, nil, false
	}
	before, err := a.librarySource(r.Context(), name, use.version, true)
	if err == nil {
		var after string
		if after, err = a.librarySource(r.Context(), name, to, false); err == nil {
			return use, use.changes(to, before, after), true
		}
	}
	if errors.Is(err, errNoVersion) {
		httpjson.WriteError(w, http.StatusBadRequest, "The library has no such version.")
		return use, nil, false
	}
	a.fail(w, r, err)
	return use, nil, false
}

// usedOf is how source loads the library of the name, for a change to the
// version to. Code may load several versions of one library: it is the first
// that is another one, with what the code takes from every other one.
func usedOf(source, name string, to int) (loaded, bool) {
	all := slices.DeleteFunc(loadedBy(source), func(l loaded) bool { return l.name != name })
	if len(all) == 0 {
		return loaded{}, false
	}
	others := slices.DeleteFunc(slices.Clone(all), func(l loaded) bool { return l.version == to })
	if len(others) == 0 {
		return all[0], true
	}
	use := others[0]
	for _, l := range others[1:] {
		for _, one := range l.functions {
			if !slices.Contains(use.functions, one) {
				use.functions = append(use.functions, one)
			}
		}
	}
	return use, true
}

// changes is what the version to, whose code is after, changes for the code
// that loads l. What the code takes and after does not define is gone, a value
// like a function.
func (l loaded) changes(to int, before, after string) *Changes {
	out := &Changes{Name: l.name, From: l.version, To: to, Functions: differ(before, after), Fits: true}
	defined, _ := parts(after)
	for _, name := range l.functions {
		_, there := defined[name]
		if !there && !slices.ContainsFunc(out.Functions, func(f Function) bool { return f.Name == name }) {
			out.Functions = append(out.Functions, Function{Name: name, Change: functionGone})
		}
	}
	for i := range out.Functions {
		f := &out.Functions[i]
		f.Used = slices.Contains(l.functions, f.Name)
		out.Fits = out.Fits && (!f.Used || f.Change != functionGone)
	}
	return out
}

var errNoVersion = errors.New("no such version of the library")

// librarySource is the code of a version. A vendor's version that the
// automation does not load yet is read only by a caller who sees the catalog.
func (a *api) librarySource(ctx context.Context, name string, version int, loadedAlready bool) (string, error) {
	if !scriptlib.IsNamespaced(name) {
		var source string
		err := a.DB.QueryRowContext(ctx, `SELECT v.source_code FROM script_versions v JOIN scripts s ON s.id = v.script_id
			WHERE s.library AND s.name = $1 AND v.version = $2`, name, version).Scan(&source)
		if errors.Is(err, sql.ErrNoRows) {
			return "", errNoVersion
		}
		if err != nil {
			return "", fmt.Errorf("reading a library: %w", err)
		}
		return source, nil
	}
	if a.Vendors == nil {
		return "", errNoVersion
	}
	if !loadedAlready {
		found, err := a.Vendors.Versions(ctx, name)
		if err != nil {
			return "", fmt.Errorf("reading a vendor's library: %w", err)
		}
		if !found.Seen {
			return "", errNoVersion
		}
	}
	source, err := a.Vendors.Source(ctx, name, version)
	if errors.Is(err, scriptlib.ErrNotFound) {
		return "", errNoVersion
	}
	if err != nil {
		return "", fmt.Errorf("reading a vendor's library: %w", err)
	}
	return source, nil
}

// Take is the version of a library to use from now on.
type Take struct {
	Name    string `json:"name" example:"dates-and-holidays"`
	Version int    `json:"version" example:"12"`
	Agreement
}

// take changes the version of a library in the load lines and saves the code.
//
// @Summary      Use another version of a library
// @Description  Changes the version in the lines of the saved code that load the library, and nothing else, and saves it as a save of the code: the tests run first and refuse it with 400 when one fails, and other results are answered 409 with the differences until change_summary and user_agreed are sent. A version without a function that the automation uses is refused. Restricted to the owner and administrators. To undo it, use the earlier version again.
// @Tags         Scripts
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "Script ID"
// @Param        body  body  Take    true  "The library and its version"
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/libraries/use [post]
func (a *api) take(w http.ResponseWriter, r *http.Request, au *automation) {
	var body Take
	if !decode(w, r, &body) {
		return
	}
	use, diff, ok := a.compared(w, r, au, body.Name, body.Version)
	if !ok {
		return
	}
	if use.version == body.Version {
		httpjson.WriteError(w, http.StatusBadRequest, "The code uses this version already.")
		return
	}
	if !diff.Fits {
		gone := []string{}
		for _, f := range diff.Functions {
			if f.Used && f.Change == functionGone {
				gone = append(gone, f.Name)
			}
		}
		httpjson.WriteError(w, http.StatusBadRequest, fmt.Sprintf("Version %d no longer has %s, which the code uses. Change the code first.", body.Version, strings.Join(gone, " and ")))
		return
	}
	a.Save(w, r, Save{
		Source:  withVersion(au.source, body.Name, body.Version),
		Summary: said(body.Agreement, fmt.Sprintf("It uses version %d of “%s”.", body.Version, body.Name)), Agreed: body.UserAgreed,
	})
}

// withVersion is source with its load lines of the library naming version.
func withVersion(source, name string, version int) string {
	file, err := scriptdialect.Options.Parse("script", source, 0)
	if err != nil {
		return source
	}
	lines := strings.Split(source, "\n")
	for _, one := range loadStatements(file) {
		ref, err := scriptlib.ParseModule(one.module)
		if err != nil || ref.Name != name || one.moduleLine > len(lines) {
			continue
		}
		line := &lines[one.moduleLine-1]
		*line = strings.Replace(*line, one.raw, strings.Replace(one.raw, one.module, scriptlib.Prefix+name+"@"+strconv.Itoa(version), 1), 1)
	}
	return strings.Join(lines, "\n")
}
