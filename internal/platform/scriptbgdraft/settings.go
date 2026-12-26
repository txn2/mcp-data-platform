package scriptbgdraft

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/personaname"
	"github.com/txn2/mcp-data-platform/internal/platform/settingsjson"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
)

// The Draft limits section of Admin > Settings (#3246): how long people other
// than administrators may run a draft, by persona. An administrator's own
// limit is scripts.draft.max_seconds, and no persona's may pass it.

// SettingsSection is the platform_settings section the limits are kept in.
const SettingsSection = "draft_limits"

// draftLimitsPath is where the limits are read and written.
const draftLimitsPath = "/api/v1/admin/settings/draft-limits"

// maxLimitsBody bounds a write.
const maxLimitsBody = 16 << 10

// PersonaLimit is how long a draft by a member of one persona may run.
type PersonaLimit struct {
	Persona string `json:"persona" example:"analyst"`
	Seconds int    `json:"seconds" example:"300"`
}

// Limits is the Draft limits section.
type Limits struct {
	// Personas allowed a draft past 60 seconds, each with its own limit.
	Personas []PersonaLimit `json:"personas"`
}

// LimitsResponse is what the settings routes answer.
type LimitsResponse struct {
	Limits
	// MaxSeconds is scripts.draft.max_seconds: an administrator's limit and
	// the most any persona's may be.
	MaxSeconds int `json:"max_seconds" example:"900"`
	// DefaultSeconds is everyone else's limit.
	DefaultSeconds int `json:"default_seconds" example:"60"`
	// PerPerson is how many drafts past DefaultSeconds one person may have
	// running at once, and PerReplica how many each server runs (#3528).
	PerPerson  int `json:"per_person" example:"2"`
	PerReplica int `json:"per_replica" example:"4"`
	// UnknownPersonas are those listed that do not exist any more. Their
	// limit reaches nobody.
	UnknownPersonas []string   `json:"unknown_personas"`
	UpdatedBy       string     `json:"updated_by,omitempty" example:"admin@example.com"`
	UpdatedAt       *time.Time `json:"updated_at,omitempty"`
}

type limitsStore interface {
	Get(ctx context.Context) (settingsjson.Stored[Limits], error)
	Set(ctx context.Context, v Limits, author string) error
}

// Settings is the Draft limits section as saved, read on each draft so a save
// applies on every replica at once. A nil Settings allows no persona.
type Settings struct {
	store limitsStore
	cfg   Config
}

// NewSettings returns the section over db under cfg, nil without a db.
func NewSettings(db *sql.DB, cfg Config) *Settings {
	if db == nil {
		return nil
	}
	return &Settings{store: settingsjson.New[Limits](db, SettingsSection), cfg: cfg}
}

func (s *Settings) read(ctx context.Context) (settingsjson.Stored[Limits], error) {
	if s == nil || s.store == nil {
		return settingsjson.Stored[Limits]{Value: Limits{Personas: []PersonaLimit{}}}, nil
	}
	saved, err := s.store.Get(ctx)
	if errors.Is(err, settingsjson.ErrNotFound) {
		return settingsjson.Stored[Limits]{Value: Limits{Personas: []PersonaLimit{}}}, nil
	}
	if err != nil {
		return settingsjson.Stored[Limits]{}, fmt.Errorf("reading the draft limits: %w", err)
	}
	if saved.Value.Personas == nil {
		saved.Value.Personas = []PersonaLimit{}
	}
	return saved, nil
}

// For is how long a draft by a member of persona may run: zero when no limit
// names the persona. persona is a resolved name, which joins the names of
// somebody who holds several: the longest limit among them counts (#3528). It
// is never more than scripts.draft.max_seconds. A read that fails is logged and allows nothing
// past the default.
func (s *Settings) For(ctx context.Context, persona string) time.Duration {
	if s == nil || persona == "" {
		return 0
	}
	saved, err := s.read(ctx)
	if err != nil {
		slog.WarnContext(ctx, "scripts: reading the draft limits failed", "error", logsan.SanitizeForLog(err.Error()))
		return 0
	}
	longest := 0
	for _, p := range saved.Value.Personas {
		if personaname.Holds(persona, p.Persona) {
			longest = max(longest, p.Seconds)
		}
	}
	return min(time.Duration(longest)*time.Second, s.cfg.Max())
}

// check refuses limits an administrator may not set: a persona named twice,
// not at all or that does not exist, and a limit at the default or past the
// ceiling. An entry that is saved already stays as it is: its persona may have
// been deleted and the ceiling lowered since, and neither keeps the others
// from being saved.
func (v Limits) check(maxSeconds int, saved Limits, known func(string) bool) error {
	seen := map[string]bool{}
	for _, p := range v.Personas {
		if p.Persona != "" && !seen[p.Persona] && slices.Contains(saved.Personas, p) {
			seen[p.Persona] = true
			continue
		}
		switch {
		case p.Persona == "":
			return errors.New("each limit names a persona")
		case seen[p.Persona]:
			return fmt.Errorf("the persona %s is listed twice", p.Persona)
		case !known(p.Persona):
			return fmt.Errorf("the persona %s does not exist; choose one that does", p.Persona)
		case p.Seconds > maxSeconds:
			return fmt.Errorf("the persona %s's %d seconds is more than the ceiling of %d set by %s", p.Persona, p.Seconds, maxSeconds, MaxSecondsKey)
		case p.Seconds <= DefaultSeconds:
			return fmt.Errorf("the persona %s's %d seconds is not more than the %d every draft may run; remove the persona instead", p.Persona, p.Seconds, DefaultSeconds)
		}
		seen[p.Persona] = true
	}
	return nil
}

// RegisterSettings mounts the admin routes behind wrap. Without a wrap, or
// without a database to save in, it mounts none. known reports whether a
// persona exists.
func RegisterSettings(mux *http.ServeMux, wrap func(http.Handler) http.Handler, s *Settings, author func(*http.Request) string, known func(string) bool) {
	if wrap == nil || s == nil {
		return
	}
	h := &limitsHandler{settings: s, author: author, known: known}
	mux.Handle("GET "+draftLimitsPath, wrap(http.HandlerFunc(h.get)))
	mux.Handle("PUT "+draftLimitsPath, wrap(http.HandlerFunc(h.put)))
}

type limitsHandler struct {
	settings *Settings
	author   func(*http.Request) string
	known    func(string) bool
}

// get handles GET /api/v1/admin/settings/draft-limits.
//
// @Summary      Get the draft limits
// @Description  Returns how long people other than administrators may run a draft (#3246): each persona listed may run a draft for up to its seconds, past 60 in the background; everyone else is held to default_seconds. max_seconds is scripts.draft.max_seconds, an administrator's limit and the most any persona's may be. A person with several personas gets the longest of theirs. per_person and per_replica are how many such drafts run at once, and unknown_personas the personas listed that do not exist any more (#3528).
// @Tags         Settings
// @Produce      json
// @Success      200  {object}  scriptbgdraft.LimitsResponse
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/draft-limits [get]
func (h *limitsHandler) get(w http.ResponseWriter, r *http.Request) {
	saved, err := h.settings.read(r.Context())
	if err != nil {
		reqlog.Failed(r, "scripts: reading the draft limits failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "the draft limits could not be read")
		return
	}
	out := LimitsResponse{
		Limits: saved.Value, MaxSeconds: int(h.settings.cfg.Max() / time.Second), DefaultSeconds: DefaultSeconds,
		PerPerson: PerPerson, PerReplica: MaxBackground, UnknownPersonas: []string{}, UpdatedBy: saved.UpdatedBy,
	}
	for _, p := range saved.Value.Personas {
		if !h.known(p.Persona) {
			out.UnknownPersonas = append(out.UnknownPersonas, p.Persona)
		}
	}
	if !saved.UpdatedAt.IsZero() {
		out.UpdatedAt = &saved.UpdatedAt
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// put handles PUT /api/v1/admin/settings/draft-limits.
//
// @Summary      Set the draft limits
// @Description  Replaces the personas allowed drafts past 60 seconds and each one's limit (#3246). A limit is more than 60 and at most scripts.draft.max_seconds; a persona is listed once and has to exist; an entry that is saved already may stay as it is. Only an administrator sets them, in the portal or with a token: a call made by a tool, an agent's through the platform-admin connection among them, is refused with 403, so an agent cannot raise its own limit.
// @Tags         Settings
// @Accept       json
// @Produce      json
// @Param        body  body  scriptbgdraft.Limits  true  "The limits"
// @Success      200  {object}  scriptbgdraft.LimitsResponse
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/draft-limits [put]
func (h *limitsHandler) put(w http.ResponseWriter, r *http.Request) {
	if selfcall.ByTool(r.Context()) {
		httpjson.WriteError(w, http.StatusForbidden, "draft limits are set by an administrator in the portal, never by a tool call")
		return
	}
	var in Limits
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxLimitsBody)).Decode(&in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, `the body is a JSON object with personas, a list of {"persona", "seconds"}`)
		return
	}
	if in.Personas == nil {
		in.Personas = []PersonaLimit{}
	}
	saved, err := h.settings.read(r.Context())
	if err != nil {
		reqlog.Failed(r, "scripts: reading the draft limits failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "the draft limits could not be read")
		return
	}
	if err := in.check(int(h.settings.cfg.Max()/time.Second), saved.Value, h.known); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	slices.SortFunc(in.Personas, func(a, b PersonaLimit) int { return strings.Compare(a.Persona, b.Persona) })
	if err := h.settings.store.Set(r.Context(), in, h.author(r)); err != nil {
		reqlog.Failed(r, "scripts: saving the draft limits failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "the draft limits could not be saved")
		return
	}
	h.get(w, r)
}
