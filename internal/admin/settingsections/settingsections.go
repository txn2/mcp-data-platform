// Package settingsections answers every section of Admin > Settings in one
// shape (#3502): what the section's own route answers, where each value comes
// from, who changed it last and under which version it is saved, whether it can
// be saved here, and what is true now beside it. The values themselves are read
// and saved by the section's own route, which stays as it is.
package settingsections

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/inproc"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

// Where a value comes from.
const (
	SourceHere    = "settings"
	SourceConfig  = "config"
	SourceDefault = "default"
)

const (
	path = "/api/v1/admin/settings/sections"

	maxBody = 64 << 10
	// maxAnswer bounds what a section's own route may answer.
	maxAnswer = 8 << 20
	// atOnce bounds the reads one answer runs side by side.
	atOnce = 6
	// factsWait is how long the figures beside a section may take. The
	// settings are answered without them when they take longer.
	factsWait = 10 * time.Second
)

// Reasons a section cannot be saved.
const (
	WhyFile = "Settings cannot be changed because this platform has no database. " +
		"Contact the server administrator to add one."
	whyOff   = "This feature is turned off. Contact the server administrator to turn it on."
	whyFixed = "This list is set by the platform and its configuration file. It cannot be changed here."
)

// Section is one entry of Settings.
type Section struct {
	// ID is the section's address under Admin > Settings, and Name its title.
	ID, Name string
	// Key is what the section is saved under in the Change Log. One that ends
	// in a slash is a list, whose entries are saved one by one under it.
	Key string
	// Except is how the keys under Key begin that belong to another section.
	Except string
	// Path is the section's own route.
	Path string
	// Fixed is a section nobody saves here.
	Fixed bool
	// Usual is every value with nothing saved here, and Builtin with nothing in
	// the configuration file either. Both are the shape the section is saved
	// in; nil where a section has no usual values.
	Usual, Builtin any
	// Alert is a section that tells people: its own route answers recipients.
	Alert bool
	// AlsoTold is who an alert tells besides its recipients.
	AlsoTold string
	// Facts is what is true now beside the settings.
	Facts func(ctx context.Context) (any, error)
	// Attention is why the section needs a look, or "".
	Attention func(ctx context.Context) (string, error)
}

// Deps is what the routes are mounted with.
type Deps struct {
	DB *sql.DB
	// Routes serves the sections' own routes to the same administrator.
	Routes http.Handler
	// Serves reports whether a section's own route is there: a platform without
	// sites has no route for them. nil is every one.
	Serves func(path string) bool
	// Wrap admits administrators only.
	Wrap  func(http.Handler) http.Handler
	Actor func(*http.Request) string
	// Trail records each test.
	Trail adminchange.Trail
	// Alerts is nil when the platform sends no notifications.
	Alerts Alerts
	// Channel sends a test to one channel and says what its service answered.
	Channel  func(ctx context.Context, name string) error
	Sections []Section
}

type handler struct {
	Deps
	byID map[string]*Section
}

// Mount registers the routes. Without a wrap it registers none.
func Mount(mux *http.ServeMux, d Deps) {
	if d.Wrap == nil {
		return
	}
	h := &handler{Deps: d, byID: map[string]*Section{}}
	for i := range d.Sections {
		h.byID[d.Sections[i].ID] = &d.Sections[i]
	}
	mux.Handle("GET "+path, d.Wrap(http.HandlerFunc(h.list)))
	mux.Handle("GET "+path+"/{section}", d.Wrap(http.HandlerFunc(h.get)))
	mux.Handle("POST "+path+"/{section}/test", d.Wrap(http.HandlerFunc(h.test)))
}

// State is who saved a section last, and whether it can be saved.
type State struct {
	ID   string `json:"id" example:"run-failures"`
	Name string `json:"name" example:"Failed runs"`
	// Version goes with a save in If-Match, so that it is refused when
	// somebody else saved since. "0" for a section never saved. An entry of a
	// list has its own, in Versions.
	Version   string     `json:"version" example:"412"`
	ChangedBy string     `json:"changed_by,omitempty" example:"dana@example.com"`
	ChangedAt *time.Time `json:"changed_at,omitempty"`
	CanSave   bool       `json:"can_save"`
	// WhyNot is why the section cannot be saved.
	WhyNot string `json:"why_not,omitempty"`
}

// Listed is a section in the list.
type Listed struct {
	State
	// Attention is why the section needs a look, empty when it does not.
	Attention string `json:"attention,omitempty" example:"The last 4 emails could not be sent"`
}

// List is every section, in the order of the page.
type List struct {
	Sections []Listed `json:"sections"`
	// NeedAttention is how many of them need a look.
	NeedAttention int `json:"need_attention" example:"1"`
}

// list handles GET /api/v1/admin/settings/sections.
//
// @Summary      List the sections of Settings
// @Description  Returns every section of Admin > Settings with who saved it last, the version a save of it sends in If-Match, whether it can be saved and why not, and what about it needs attention (#3502). A section whose state could not be read is listed without attention.
// @Tags         Settings
// @Produce      json
// @Success      200  {object}  settingsections.List
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/sections [get]
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	latest, err := h.latest(r.Context(), "")
	if err != nil {
		reqlog.Failed(r, "settings: reading who saved the sections failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "The settings could not be loaded.")
		return
	}
	out := List{Sections: make([]Listed, len(h.Sections))}
	var g errgroup.Group
	g.SetLimit(atOnce)
	for i := range h.Sections {
		s := &h.Sections[i]
		out.Sections[i].State = h.state(s, latest)
		g.Go(func() error {
			out.Sections[i].Attention = s.needs(r)
			return nil
		})
	}
	_ = g.Wait()
	for i := range out.Sections {
		if out.Sections[i].Attention != "" {
			out.NeedAttention++
		}
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// needs is why the section needs a look, "" when it does not or when that
// could not be read, which is logged.
func (s *Section) needs(r *http.Request) string {
	if s.Attention == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(r.Context(), factsWait)
	defer cancel()
	says, err := s.Attention(ctx)
	if err != nil {
		reqlog.Failed(r, "settings: reading the state of a section failed", err)
		return ""
	}
	return says
}

// latest is the newest entry of every setting in the Change Log, or of key.
func (h *handler) latest(ctx context.Context, key string) (map[string]configlog.Latest, error) {
	out := map[string]configlog.Latest{}
	if h.DB == nil {
		return out, nil
	}
	found, err := configlog.Versions(ctx, h.DB, configlog.KindSetting, key)
	if err != nil {
		return nil, fmt.Errorf("the sections: %w", err)
	}
	for _, l := range found {
		out[l.Key] = l
	}
	return out, nil
}

func (h *handler) state(s *Section, latest map[string]configlog.Latest) State {
	out := State{ID: s.ID, Name: s.Name, Version: configlog.NeverChanged, CanSave: true}
	switch {
	case s.Fixed:
		out.CanSave, out.WhyNot = false, whyFixed
	case h.DB == nil:
		out.CanSave, out.WhyNot = false, WhyFile
	case !h.serves(s):
		out.CanSave, out.WhyNot = false, whyOff
	}
	for key, l := range latest {
		if !s.holds(key) || (out.ChangedAt != nil && l.ChangedAt.Before(*out.ChangedAt)) {
			continue
		}
		at := l.ChangedAt
		out.ChangedBy, out.ChangedAt = l.ChangedBy, &at
		if !s.isList() {
			out.Version = l.Version
		}
	}
	return out
}

func (h *handler) serves(s *Section) bool {
	return s.Path == "" || h.Serves == nil || h.Serves(s.Path)
}

func (s *Section) isList() bool { return strings.HasSuffix(s.Key, "/") }

func (s *Section) holds(key string) bool {
	if s.Key == "" || (s.Except != "" && strings.HasPrefix(key, s.Except)) {
		return false
	}
	return key == s.Key || (s.isList() && strings.HasPrefix(key, s.Key))
}

// Usual is a value that applies once the one saved here is taken away.
type Usual struct {
	Value  any    `json:"value"`
	Source string `json:"source" enums:"config,default" example:"default"`
}

// View is one section.
type View struct {
	State
	// Settings is what the section's own route answers.
	Settings json.RawMessage `json:"settings" swaggertype:"object"`
	// Sources says where each value comes from, by its name in Settings.
	Sources map[string]string `json:"sources"`
	// Usual is what applies to each value when nothing is saved here.
	Usual map[string]Usual `json:"usual"`
	// Versions is the version of each entry of a section that is a list, by
	// the entry's name. An entry that is not in it has version "0".
	Versions map[string]configlog.Latest `json:"versions,omitempty"`
	// Attention is why the section needs a look, as in the list; empty when it
	// does not, or when that could not be read.
	Attention string `json:"attention,omitempty" example:"The last 4 emails could not be sent"`
	// AlsoTold is who an alert tells besides its recipients.
	AlsoTold string `json:"also_told,omitempty" example:"the owner of the automation"`
	// Facts is what is true now beside the settings. null with FactsFailed
	// when it could not be read.
	Facts       any  `json:"facts,omitempty" swaggertype:"object"`
	FactsFailed bool `json:"facts_failed,omitempty"`
}

// get handles GET /api/v1/admin/settings/sections/{section}.
//
// @Summary      Get one section of Settings
// @Description  Returns the section's settings as its own route answers them, where each value comes from (settings: saved here, config: the configuration file, default), what applies when nothing is saved here, who saved it last, the version a save sends in If-Match, whether it can be saved, what about it needs attention, and what is true now beside it (#3502). A section that is a list, such as channels, has a version for each entry instead. facts differs by section; facts_failed is true when it could not be read, and the settings are answered without it.
// @Tags         Settings
// @Produce      json
// @Param        section  path  string  true  "The section, such as run-failures"
// @Success      200  {object}  settingsections.View
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/sections/{section} [get]
func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	s, ok := h.byID[r.PathValue("section")]
	if !ok {
		httpjson.WriteError(w, http.StatusNotFound, "This section was not found.")
		return
	}
	out := View{Sources: map[string]string{}, AlsoTold: s.AlsoTold}
	var latest map[string]configlog.Latest
	var saved map[string]bool
	var g errgroup.Group
	g.Go(func() (err error) {
		latest, err = h.latest(r.Context(), s.oneKey())
		return err
	})
	g.Go(func() (err error) {
		saved, err = h.savedKeys(r.Context(), s)
		return err
	})
	g.Go(func() (err error) {
		out.Settings, err = h.settings(r, s)
		return err
	})
	if s.Facts != nil {
		g.Go(func() error {
			ctx, cancel := context.WithTimeout(r.Context(), factsWait)
			defer cancel()
			facts, err := s.Facts(ctx)
			if err != nil {
				reqlog.Failed(r, "settings: reading the figures of a section failed", err)
				out.FactsFailed = true
				return nil
			}
			out.Facts = facts
			return nil
		})
	}
	g.Go(func() error {
		out.Attention = s.needs(r)
		return nil
	})
	if err := g.Wait(); err != nil {
		reqlog.Failed(r, "settings: reading a section failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "The settings of this section could not be loaded.")
		return
	}
	out.State = h.state(s, latest)
	out.Usual = usual(s)
	for name, u := range out.Usual {
		out.Sources[name] = u.Source
	}
	for name := range saved {
		out.Sources[name] = SourceHere
	}
	if s.isList() {
		out.Versions = map[string]configlog.Latest{}
		for key, l := range latest {
			if s.holds(key) {
				out.Versions[strings.TrimPrefix(key, s.Key)] = l
			}
		}
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// oneKey is the key to read the newest entry of, or "" to read them all.
func (s *Section) oneKey() string {
	if s.isList() || s.Key == "" {
		return ""
	}
	return s.Key
}

// savedKeys are the values the section's save holds. Their names only: a
// saved value may be a secret.
func (h *handler) savedKeys(ctx context.Context, s *Section) (map[string]bool, error) {
	out := map[string]bool{}
	if h.DB == nil || s.Key == "" || s.isList() {
		return out, nil
	}
	rows, err := h.DB.QueryContext(ctx, `
		SELECT e.key FROM platform_settings p, jsonb_each(CASE WHEN jsonb_typeof(p.value) = 'object' THEN p.value ELSE '{}' END) AS e
		 WHERE p.section = $1 AND jsonb_typeof(e.value) <> 'null'`, s.Key)
	if err != nil {
		return nil, fmt.Errorf("reading what is saved: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, fmt.Errorf("reading what is saved: %w", err)
		}
		out[key] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading what is saved: %w", err)
	}
	return out, nil
}

// settings is what the section's own route answers. A platform without a
// database, or without what a section is about, does not have the route: what
// is in force is then what applies when nothing is saved.
func (h *handler) settings(r *http.Request, s *Section) (json.RawMessage, error) {
	if h.DB == nil || !h.serves(s) {
		if s.Usual == nil {
			return json.RawMessage(`{}`), nil
		}
		raw, err := json.Marshal(s.Usual)
		if err != nil {
			return nil, fmt.Errorf("the settings of %s: %w", s.ID, err)
		}
		return raw, nil
	}
	return h.ask(r, s.Path)
}

// ask reads the section's own route as the administrator who asks.
func (h *handler) ask(r *http.Request, route string) (json.RawMessage, error) {
	if route == "" {
		return json.RawMessage(`{}`), nil
	}
	own := r.Clone(r.Context())
	own.Method, own.Body, own.ContentLength = http.MethodGet, http.NoBody, 0
	own.Header.Del("If-None-Match")
	own.Header.Del("Accept-Encoding")
	own.URL.Path, own.URL.RawPath, own.URL.RawQuery, own.RequestURI = route, "", "", route
	w := inproc.NewRecorder(maxAnswer)
	h.Routes.ServeHTTP(w, own)
	if w.Over() || w.Code() != http.StatusOK || !json.Valid(w.Body.Bytes()) {
		return nil, fmt.Errorf("the route %s answered %d", route, w.Code())
	}
	return w.Body.Bytes(), nil
}

// usual is each value when nothing is saved here: the configuration file's
// where it differs from the one the platform comes with.
func usual(s *Section) map[string]Usual {
	out := map[string]Usual{}
	builtin := fields(s.Builtin)
	for name, v := range fields(s.Usual) {
		source := SourceDefault
		if came, ok := builtin[name]; !ok || !reflect.DeepEqual(came, v) {
			source = SourceConfig
		}
		out[name] = Usual{Value: v, Source: source}
	}
	return out
}

// fields are a value's names and values as JSON has them.
func fields(v any) map[string]any {
	out := map[string]any{}
	raw, err := json.Marshal(v)
	if err != nil || json.Unmarshal(raw, &out) != nil {
		return map[string]any{}
	}
	return out
}
