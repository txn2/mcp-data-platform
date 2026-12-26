// Package textsapi serves the two texts assistants read first: the Description
// (#3445) and the Agent instructions (#3446). A text is saved through the
// configuration entries; here are its original, its earlier versions, the
// personas that have their own, and what the platform says by itself.
//
// Who may ask: every route is behind the administrators' sign-in. The texts are
// read by every assistant that connects, so they hold nothing secret.
package textsapi

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/agentinstructions"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/namesort"
	"github.com/txn2/mcp-data-platform/internal/toolnames"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform/instructions"
)

// Config is what the routes read.
type Config struct {
	// DB holds the Change log, nil without a database.
	DB *sql.DB
	// Name is the name of the platform.
	Name string
	// Texts are what is in force.
	Description, Instructions func(ctx context.Context) string
	// Originals are the texts of the configuration file, by key.
	Originals map[string]string
	// Editable is false where settings come from a file only.
	Editable bool
	Personas func() []*persona.Persona
	// Tools are the names of all tools.
	Tools func() []string
	// DescriptionKey and InstructionsKey name the configuration entries.
	DescriptionKey, InstructionsKey string
}

const (
	description  = "description"
	instructed   = "instructions"
	originPortal = "portal"
	originFile   = "file"
	originNone   = "none"
)

// Persona is a persona with a text of its own.
type Persona struct {
	Name  string `json:"name" example:"finance"`
	Title string `json:"title" example:"Finance"`
	// Does is replaces, when its text stands in place of this one, before or
	// after when it is added to it.
	Does string `json:"does" example:"replaces" enums:"replaces,before,after"`
	Text string `json:"text"`
}

// Unknown is a name that looks like a tool and is none.
type Unknown struct {
	Name string `json:"name" example:"trino_explain"`
	// Use is the tool that took its place.
	Use string `json:"use,omitempty" example:"trino_query"`
}

// Text is one of the two texts.
type Text struct {
	// Key names the entry to save: PUT and DELETE /admin/config/entries/{key}.
	Key   string `json:"key" example:"server.agent_instructions"`
	Value string `json:"value"`
	// Origin is portal for a text saved here, file for the original, and none
	// when nothing is written.
	Origin string `json:"origin" example:"portal" enums:"portal,file,none"`
	// Original is the text of the configuration file, empty for none.
	Original string `json:"original"`
	Editable bool   `json:"editable"`
	// Version goes with a save in If-Match.
	Version string `json:"version" example:"412"`
	// ChangedBy and ChangedAt are of a text saved here.
	ChangedBy string     `json:"changed_by,omitempty" example:"dana@example.com"`
	ChangedAt *time.Time `json:"changed_at,omitempty"`
	// MaxBytes is how long the text may be, missing for no limit.
	MaxBytes int `json:"max_bytes,omitempty" example:"32768"`
	// Platform is the name of the platform, which assistants get with the
	// description.
	Platform string    `json:"platform" example:"acme-data-platform"`
	Personas []Persona `json:"personas"`
	// UnknownTools are names in the text that look like tools and are none.
	UnknownTools []Unknown `json:"unknown_tools"`
	// Rules are what the platform tells assistants by itself, and Baseline the
	// same as the one text they read. Only the instructions have them.
	Rules    []instructions.Rule `json:"rules,omitempty"`
	Baseline string              `json:"baseline,omitempty"`
}

// Version is an earlier text.
type Version struct {
	// ID is its change in the Change log, which has the whole text. It is
	// "original" for the text there was before the first change.
	ID string `json:"id" example:"398"`
	// At and By are missing for that one.
	At *time.Time `json:"at,omitempty"`
	By string     `json:"by,omitempty" example:"dana@example.com"`
	// Start is how the text begins, at most 300 characters.
	Start string `json:"start" example:"Sales and stores of the whole company, from 2019 to today."`
	// Original marks a change that went back to the original text.
	Original bool `json:"original"`
}

// Versions are the texts there were, the present one first.
type Versions struct {
	Items []Version `json:"items"`
	Total int       `json:"total" example:"34"`
}

// Checked is what a text would mean.
type Checked struct {
	Bytes int `json:"bytes" example:"1204"`
	// TooLong is a sentence when the text cannot be saved, Notice one when it is
	// longer than it should be.
	TooLong      string    `json:"too_long,omitempty"`
	Notice       string    `json:"notice,omitempty"`
	UnknownTools []Unknown `json:"unknown_tools"`
}

// Register adds the routes to mux behind auth, the administrators' sign-in.
func Register(mux *http.ServeMux, auth func(http.Handler) http.Handler, c *Config) {
	mux.Handle("GET /api/v1/admin/texts/{text}", auth(http.HandlerFunc(c.text)))
	mux.Handle("GET /api/v1/admin/texts/{text}/versions", auth(http.HandlerFunc(c.versions)))
	mux.Handle("POST /api/v1/admin/texts/{text}/check", auth(http.HandlerFunc(c.check)))
}

// key is the entry a path names, empty after an answer that there is none.
func (c *Config) key(w http.ResponseWriter, r *http.Request) string {
	switch r.PathValue("text") {
	case description:
		return c.DescriptionKey
	case instructed:
		return c.InstructionsKey
	}
	httpjson.WriteError(w, http.StatusNotFound, "This text was not found.")
	return ""
}

// text handles GET /api/v1/admin/texts/{text}.
//
// @Summary      Read a text that assistants read first
// @Description  The description of the platform or the agent instructions: the text in force, the original, who changed it and when, the personas that have a text of their own, names in it that look like tools and are none, and for the instructions the rules the platform adds by itself.
// @Tags         Config
// @Produce      json
// @Param        text  path  string  true  "description or instructions"
// @Success      200  {object}  Text
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/texts/{text} [get]
func (c *Config) text(w http.ResponseWriter, r *http.Request) {
	key := c.key(w, r)
	if key == "" {
		return
	}
	out := Text{Key: key, Original: c.Originals[key], Editable: c.Editable, Platform: c.Name, Version: "0", Personas: []Persona{}}
	tools := c.Tools()
	if key == c.InstructionsKey {
		out.Value, out.MaxBytes = c.Instructions(r.Context()), agentinstructions.MaxCustomizedBytes
		out.Rules, out.Baseline = instructions.Rules(tools), instructions.Build(tools)
	} else {
		out.Value = c.Description(r.Context())
	}
	out.UnknownTools = unknown(out.Value, tools)
	out.Personas = c.personas(key)
	if err := c.changed(r.Context(), key, &out); err != nil {
		listanswer.Failed(w, r, "the text", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// changed adds where the text comes from, and who changed it.
func (c *Config) changed(ctx context.Context, key string, to *Text) error {
	to.Origin = originNone
	if to.Value != "" {
		to.Origin = originFile
	}
	if c.DB == nil || !c.Editable {
		return nil
	}
	var saved bool
	var latest []configlog.Latest
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		if err := c.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM config_entries WHERE key = $1)`, key).Scan(&saved); err != nil {
			return fmt.Errorf("reading whether the text was changed: %w", err)
		}
		return nil
	})
	g.Go(func() (err error) {
		if latest, err = configlog.Versions(ctx, c.DB, configlog.KindPlatform, key); err != nil {
			return fmt.Errorf("reading who changed the text: %w", err)
		}
		return nil
	})
	if err := g.Wait(); err != nil {
		return fmt.Errorf("reading the text: %w", err)
	}
	if len(latest) > 0 {
		to.Version = latest[0].Version
	}
	if !saved {
		return nil
	}
	to.Origin = originPortal
	if len(latest) > 0 {
		to.ChangedBy, to.ChangedAt = latest[0].ChangedBy, &latest[0].ChangedAt
	}
	return nil
}

func (c *Config) personas(key string) []Persona {
	out := []Persona{}
	for _, p := range c.Personas() {
		own, added, where := p.Context.DescriptionOverride, p.Context.DescriptionPrefix, "before"
		if key == c.InstructionsKey {
			own, added, where = p.Context.AgentInstructionsOverride, p.Context.AgentInstructionsSuffix, "after"
		}
		one := Persona{Name: p.Name, Title: p.DisplayName, Does: "replaces", Text: own}
		if own == "" {
			one.Does, one.Text = where, added
		}
		if one.Title == "" {
			one.Title = one.Name
		}
		if one.Text != "" {
			out = append(out, one)
		}
	}
	slices.SortStableFunc(out, func(a, b Persona) int { return namesort.Compare(a.Title, b.Title) })
	return out
}

func unknown(text string, tools []string) []Unknown {
	names := toolnames.Unknown(text, tools)
	out := make([]Unknown, 0, len(names))
	for _, name := range names {
		out = append(out, Unknown{Name: name, Use: toolnames.Retired[name]})
	}
	return out
}

const (
	shownVersions = 200
	startOf       = 300
	maxBody       = 1 << 20
	decimal       = 10
)

// versions handles GET /api/v1/admin/texts/{text}/versions.
//
// @Summary      List the versions of a text
// @Description  Every text there was, the present one first, each with how it begins. The Change log has the whole text of each.
// @Tags         Config
// @Produce      json
// @Param        text  path  string  true  "description or instructions"
// @Success      200  {object}  Versions
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/texts/{text}/versions [get]
func (c *Config) versions(w http.ResponseWriter, r *http.Request) {
	key := c.key(w, r)
	if key == "" {
		return
	}
	out, err := c.readVersions(r.Context(), key)
	if err != nil {
		listanswer.Failed(w, r, "the earlier versions", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (c *Config) readVersions(ctx context.Context, key string) (Versions, error) {
	out := Versions{Items: []Version{}}
	if c.DB == nil {
		return out, nil
	}
	rows, err := c.DB.QueryContext(ctx, `SELECT id, changed_at, changed_by, action = 'delete',
		LEFT(CASE WHEN action = 'delete' THEN $2 ELSE COALESCE(value_text, '') END, $3), COUNT(*) OVER ()
		FROM config_changelog WHERE kind = $1 AND key = $4 ORDER BY id DESC LIMIT $5`, configlog.KindPlatform, c.Originals[key], startOf, key, shownVersions)
	if err != nil {
		return out, fmt.Errorf("reading the earlier versions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var one Version
		var id int64
		if err := rows.Scan(&id, &one.At, &one.By, &one.Original, &one.Start, &out.Total); err != nil {
			return out, fmt.Errorf("reading the earlier versions: %w", err)
		}
		one.ID = strconv.FormatInt(id, decimal)
		out.Items = append(out.Items, one)
	}
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("reading the earlier versions: %w", err)
	}
	if first := []rune(c.Originals[key]); len(first) > 0 && out.Total > 0 && out.Total == len(out.Items) {
		out.Items = append(out.Items, Version{ID: "original", Start: string(first[:min(len(first), startOf)]), Original: true})
		out.Total++
	}
	return out, nil
}

// check handles POST /api/v1/admin/texts/{text}/check.
//
// @Summary      Check a text before it is saved
// @Description  Tells whether the text is too long to save or longer than it should be, and which names in it look like tools and are none. Nothing is saved.
// @Tags         Config
// @Accept       json
// @Produce      json
// @Param        text  path  string     true  "description or instructions"
// @Param        body  body  CheckText  true  "The text"
// @Success      200  {object}  Checked
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/texts/{text}/check [post]
func (c *Config) check(w http.ResponseWriter, r *http.Request) {
	key := c.key(w, r)
	if key == "" {
		return
	}
	var req CheckText
	if err := httpjson.DecodeBody(w, r, &req, maxBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "The text is not valid or is larger than 1 MB.")
		return
	}
	out := Checked{Bytes: len(req.Value), UnknownTools: unknown(req.Value, c.Tools())}
	if key == c.InstructionsKey {
		if err := agentinstructions.CheckCustomizedSize(req.Value); err != nil {
			out.TooLong = err.Error()
		}
		out.Notice = agentinstructions.CustomizedNotice(req.Value)
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// CheckText is a text to check.
type CheckText struct {
	Value string `json:"value" example:"Weeks start on Monday."`
}
