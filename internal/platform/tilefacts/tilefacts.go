// Package tilefacts is what the tiles in an assistant's conversation show that
// the assistant itself has no use for (#3539, #3540): the connections and the
// questions a person can start with, and the query behind a table of rows.
//
// It travels in a result's _meta. The MCP Apps contract hands that to the tile
// and keeps it out of the model's context, so none of it costs the assistant
// anything, and a program that drops it still shows the rest of the tile.
package tilefacts

import (
	"context"
	"database/sql"
	"log/slog"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// Key is the _meta key the facts are under.
const Key = "mcp-data-platform/tile"

const (
	// maxQuestions is how many questions the tile offers.
	maxQuestions = 3
	// maxQuestion is the longest prompt offered in its own words. A longer one
	// is offered by its name.
	maxQuestion = 140
)

// Platform is what the tile of platform_info shows beside the tool's answer.
type Platform struct {
	// Connections are the names of the connections the caller's persona reaches.
	Connections []string `json:"connections,omitempty"`
	// Questions are from the persona's prompts. The ones an administrator
	// wrote are in the tile's own configuration and go before these.
	Questions []string `json:"questions,omitempty"`
	// Help is who to write to, as the deployment names it.
	Help string `json:"help,omitempty"`
	// People names the addresses in the answer's notices.
	People map[string]string `json:"people,omitempty"`
}

// Sources is where the facts of the platform's tile come from. Each may be nil.
type Sources struct {
	Connections *connreach.Lister
	Prompts     prompt.Store
	Names       func(ctx context.Context, addresses []string) (map[string]string, error)
	Help        string
}

// For is the _meta of one platform_info answer: what persona reaches, and the
// names of the people whose addresses the answer already carries. A source that
// fails is logged and left out, because the answer itself is still good.
func (s Sources) For(ctx context.Context, persona string, addresses []string) mcp.Meta {
	out := Platform{Help: s.Help}
	var g errgroup.Group
	if persona != "" {
		g.Go(func() error {
			for _, c := range s.Connections.ForPersona(ctx, persona, false) {
				if !slices.Contains(out.Connections, c.Name) {
					out.Connections = append(out.Connections, c.Name)
				}
			}
			return nil
		})
		g.Go(func() error {
			out.Questions = s.questions(ctx, persona)
			return nil
		})
	}
	g.Go(func() error {
		out.People = s.people(ctx, addresses)
		return nil
	})
	_ = g.Wait()
	return mcp.Meta{Key: out}
}

// NamesIn reads the names of the platform's people in db; nil without one.
func NamesIn(db *sql.DB) func(ctx context.Context, addresses []string) (map[string]string, error) {
	if db == nil {
		return nil
	}
	return user.NewPostgresStore(db).Names
}

// people names addresses; one without a name is left out.
func (s Sources) people(ctx context.Context, addresses []string) map[string]string {
	if s.Names == nil || len(addresses) == 0 {
		return nil
	}
	names, err := s.Names(ctx, addresses)
	if err != nil {
		slog.WarnContext(ctx, "platform tile: names are left out", "error", logsan.SanitizeForLog(err.Error()))
		return nil
	}
	return names
}

// questions are the first prompts that persona can use as they stand: its own
// before the ones everybody has.
func (s Sources) questions(ctx context.Context, persona string) []string {
	if s.Prompts == nil {
		return nil
	}
	enabled := true
	var out []string
	for _, f := range []prompt.ListFilter{
		{Scope: prompt.ScopePersona, Personas: []string{persona}},
		{Scope: prompt.ScopeGlobal},
	} {
		f.Enabled, f.Status, f.ExcludeSource = &enabled, prompt.StatusApproved, prompt.SourceSystem
		list, err := s.Prompts.List(ctx, f)
		if err != nil {
			slog.WarnContext(ctx, "platform tile: questions are left out", "error", logsan.SanitizeForLog(err.Error()))
			return out
		}
		for i := range list {
			if q := question(&list[i]); q != "" && !slices.Contains(out, q) {
				out = append(out, q)
			}
			if len(out) == maxQuestions {
				return out
			}
		}
	}
	return out
}

// question is a prompt as a person would send it: its own words where they are
// one short line, else a request to use it by its name. A prompt that needs
// values first is no question to press.
func question(p *prompt.Prompt) string {
	for _, a := range p.Arguments {
		if a.Required {
			return ""
		}
	}
	text := strings.TrimSpace(p.Content)
	if text != "" && !strings.ContainsAny(text, "\n{") && utf8.RuneCountInString(text) <= maxQuestion {
		return text
	}
	name := strings.TrimSpace(p.DisplayName)
	if name == "" {
		name = p.Name
	}
	return "Use the prompt “" + name + "”"
}
