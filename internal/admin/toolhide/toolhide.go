// Package toolhide hides tools from assistants and shows them again (#3441,
// #3444). The hidden tools are one list of names and rules, tools.deny, and a
// change of it is one entry of the Change Log however many tools it names.
//
// Hiding a tool does not block it: a caller that knows the name still uses it
// when the persona allows that.
package toolhide

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/configlog/changemade"
	"github.com/txn2/mcp-data-platform/internal/configlog/changewords"
	"github.com/txn2/mcp-data-platform/pkg/configstore"
)

// Why a tool is hidden.
const (
	// ByName is a tool that was hidden itself.
	ByName = "name"
	// ByRule is a rule such as crm__delete_* that its name fits.
	ByRule = "rule"
	// ByFile is a tool that the configuration file's list of shown tools
	// leaves out.
	ByFile = "file"
)

// Hidden is why assistants are not told of a tool.
type Hidden struct {
	Why string `json:"why" example:"rule" enums:"name,rule,file"`
	// Rule is the rule that hides it, for why rule.
	Rule string `json:"rule,omitempty" example:"crm__delete_*"`
}

// Rules is what decides which tools assistants are told of.
type Rules struct {
	// Hide are names and rules, and Show, from the configuration file, the
	// only tools shown when it is not empty.
	Hide []string
	Show []string
}

// Of is why a tool is hidden, or nothing.
func (r Rules) Of(tool string) *Hidden {
	if len(r.Show) > 0 && firstMatch(r.Show, tool) == "" {
		return &Hidden{Why: ByFile}
	}
	others := slices.DeleteFunc(slices.Clone(r.Hide), func(rule string) bool { return rule == tool })
	if rule := firstMatch(others, tool); rule != "" {
		return &Hidden{Why: ByRule, Rule: rule}
	}
	if slices.Contains(r.Hide, tool) {
		return &Hidden{Why: ByName}
	}
	return nil
}

// Fits reports whether a rule hides a tool, the way the list for assistants
// reads it.
func Fits(rule, tool string) bool {
	ok, err := filepath.Match(rule, tool)
	return err == nil && ok
}

func firstMatch(rules []string, tool string) string {
	i := slices.IndexFunc(rules, func(rule string) bool { return Fits(rule, tool) })
	if i < 0 {
		return ""
	}
	return rules[i]
}

// Versions reads who last changed something.
type Versions interface {
	Versions(ctx context.Context, kind, key string) ([]configlog.Latest, error)
}

// Service changes the hidden tools.
type Service struct {
	Store configstore.Store
	// Hide is the list in force and Show the configuration file's.
	Hide func(context.Context) []string
	Show func() []string

	mu sync.Mutex
}

// ErrReadOnly is a server whose configuration is a file.
var ErrReadOnly = errors.New("this is set in the server's configuration file and cannot be changed here")

// Rules are the rules in force.
func (s *Service) Rules(ctx context.Context) Rules {
	return Rules{Hide: s.Hide(ctx), Show: s.Show()}
}

// ReadOnly reports whether the list can only be changed in the file.
func (s *Service) ReadOnly() bool { return s.Store == nil || s.Store.Mode() != "database" }

// Outcome is what became of a change.
type Outcome struct {
	// Applied are the tools that changed; the opposite change of exactly these
	// takes it back.
	Applied []string
	// Skipped says why each other tool stays as it was.
	Skipped map[string]string
	Rules   Rules
	// Version is the list's new version, empty when nothing changed.
	Version string
}

// attempts bounds how often a change is made again because another server
// changed the list in between.
const attempts = 5

// Change hides tools or shows them again, as one change. The list is read and
// written against its version, so two administrators on two servers both have
// their way.
func (s *Service) Change(ctx context.Context, author string, hide bool, tools []string) (Outcome, error) {
	if s.ReadOnly() {
		return Outcome{}, ErrReadOnly
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var err error
	for range attempts {
		var out Outcome
		out, err = s.changeOnce(ctx, author, hide, tools)
		if _, stale := errors.AsType[*basedon.StaleError](err); !stale {
			return out, err
		}
	}
	return Outcome{}, err
}

func (s *Service) changeOnce(ctx context.Context, author string, hide bool, tools []string) (Outcome, error) {
	version, err := s.version(ctx)
	if err != nil {
		return Outcome{}, err
	}
	list, err := s.stored(ctx)
	if err != nil {
		return Outcome{}, err
	}
	out := Outcome{Applied: []string{}, Skipped: map[string]string{}}
	now := Rules{Hide: list, Show: s.Show()}
	for _, tool := range tools {
		if why := refusal(now, tool, hide); why != "" {
			out.Skipped[tool] = why
			continue
		}
		out.Applied = append(out.Applied, tool)
	}
	out.Rules = Rules{Hide: with(list, out.Applied, hide), Show: now.Show}
	if len(out.Applied) == 0 {
		return out, nil
	}
	text, err := json.Marshal(out.Rules.Hide)
	if err != nil {
		return Outcome{}, fmt.Errorf("writing the hidden tools: %w", err)
	}
	if version != "" {
		ctx = basedon.With(ctx, version)
	}
	ctx, made := changemade.Watch(ctx)
	if err := s.Store.Set(ctx, changewords.KeyHiddenTools, string(text), author); err != nil {
		return Outcome{}, fmt.Errorf("saving the hidden tools: %w", err)
	}
	out.Version = made.Version()
	return out, nil
}

// refusal is why a tool stays as it is, or nothing.
func refusal(now Rules, tool string, hide bool) string {
	is := now.Of(tool)
	switch {
	case hide && is != nil:
		return "The tool is already hidden."
	case hide:
		return ""
	case is == nil:
		return "The tool is already visible."
	case is.Why == ByRule:
		return "The rule " + is.Rule + " hides this tool."
	case is.Why == ByFile:
		return "The tool is not in the list of visible tools in the configuration file of the server."
	default:
		return ""
	}
}

func with(list, tools []string, hide bool) []string {
	out := slices.DeleteFunc(slices.Clone(list), func(rule string) bool { return rule == "" || slices.Contains(tools, rule) })
	if hide {
		out = append(out, tools...)
	}
	slices.Sort(out)
	return append([]string{}, slices.Compact(out)...)
}

// stored is the list to change, read from the store itself: one that cannot
// be read is not taken for an empty one.
func (s *Service) stored(ctx context.Context) ([]string, error) {
	entry, err := s.Store.Get(ctx, changewords.KeyHiddenTools)
	if err != nil && !errors.Is(err, configstore.ErrNotFound) {
		return nil, fmt.Errorf("reading the hidden tools: %w", err)
	}
	if err == nil {
		var out []string
		if json.Unmarshal([]byte(entry.Value), &out) == nil {
			return out, nil
		}
	}
	return s.Hide(ctx), nil
}

func (s *Service) version(ctx context.Context) (string, error) {
	last, _, err := s.Last(ctx)
	return last.Version, err
}

// Last is who last changed the hidden tools: version 0 and nobody when the log
// has no change. A store that keeps no versions knows none.
func (s *Service) Last(ctx context.Context) (last configlog.Latest, known bool, err error) {
	return LastOf(ctx, s.Store, changewords.KeyHiddenTools)
}

// LastOf is who last changed a text of the platform.
func LastOf(ctx context.Context, store configstore.Store, key string) (last configlog.Latest, known bool, err error) {
	reader, ok := store.(Versions)
	if !ok {
		return configlog.Latest{}, false, nil
	}
	found, err := reader.Versions(ctx, configlog.KindPlatform, key)
	if err != nil {
		return configlog.Latest{}, false, fmt.Errorf("reading the version: %w", err)
	}
	if len(found) == 0 {
		return configlog.Latest{Kind: configlog.KindPlatform, Key: key, Version: configlog.NeverChanged}, true, nil
	}
	return found[0], true, nil
}
