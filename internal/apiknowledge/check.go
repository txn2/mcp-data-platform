package apiknowledge

import (
	"context"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/secretscan"
	"github.com/txn2/mcp-data-platform/internal/toolnames"
	"github.com/txn2/mcp-data-platform/internal/untrusted"
)

// Kinds of item an archive holds.
const (
	KindPage       = "page"
	KindAutomation = "automation"
)

// Finding is one item held for an administrator, and why: the field and the
// kind of what was found, never the value.
type Finding struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// Checker is what every page and automation passes before it applies:
// invisible, bidirectional and control characters removed, no tool the
// deployment does not register, no credential shape and none of the
// deployment's own secret values.
type Checker struct {
	// Registered lists every tool the deployment registers.
	Registered func() []string
	// Secrets finds credentials, the deployment's stored values included.
	Secrets secretscan.Detector
}

// Check cleans a's text in place and returns the items it holds back. An
// error is a scan that could not run, which refuses the archive rather than
// apply text it could not check.
func (c Checker) Check(ctx context.Context, a *Archive) ([]Finding, error) {
	clean(a)
	var registered []string
	if c.Registered != nil {
		registered = c.Registered()
	}
	held := map[string]string{}
	fields := make([]secretscan.Field, 0, len(a.Pages))
	for _, p := range a.Pages {
		key := itemKey(KindPage, p.Slug)
		if unknown := toolnames.Unknown(p.Title+"\n"+p.Summary+"\n"+p.Body, registered); len(unknown) > 0 {
			held[key] = unknownTools(unknown)
		}
		fields = append(fields,
			secretscan.Field{Name: key + "\x00title", Value: p.Title},
			secretscan.Field{Name: key + "\x00summary", Value: p.Summary},
			secretscan.Field{Name: key + "\x00body", Value: p.Body})
	}
	for _, au := range a.Automations {
		key := itemKey(KindAutomation, au.Name)
		if unknown := toolnames.Unknown(au.Source, registered); len(unknown) > 0 {
			held[key] = unknownTools(unknown)
		}
		fields = append(fields, secretscan.Field{Name: key + "\x00source", Value: au.Source})
	}
	found, err := c.Secrets.Scan(ctx, fields)
	if err != nil {
		return nil, fmt.Errorf("checking the archive for credentials: %w", err)
	}
	for _, f := range found {
		key, field, _ := strings.Cut(f.Field, "\x00")
		if _, ok := held[key]; !ok {
			held[key] = fmt.Sprintf("It holds what looks like %s, in the %s. The vendor has to take it out.", f.Kind, places[field])
		}
	}
	return findings(held), nil
}

// places are the fields of an item in the words of a reader.
var places = map[string]string{"title": "title", "summary": "short text", "body": "text of the page", "source": "code"}

func unknownTools(names []string) string {
	if len(names) == 1 {
		return "It names a tool that this portal does not have: " + names[0] + "."
	}
	return "It names tools that this portal does not have: " + strings.Join(names, ", ") + "."
}

func clean(a *Archive) {
	a.Vendor = untrusted.Line(a.Vendor)
	for i := range a.Pages {
		p := &a.Pages[i]
		p.Title = untrusted.Line(p.Title)
		p.Summary = untrusted.Line(p.Summary)
		p.Body = untrusted.Clean(p.Body)
		for j := range p.Tags {
			p.Tags[j] = untrusted.Line(p.Tags[j])
		}
	}
	for i := range a.Automations {
		a.Automations[i].Source = untrusted.Clean(a.Automations[i].Source)
	}
}

func itemKey(kind, name string) string { return kind + ":" + name }

func findings(held map[string]string) []Finding {
	out := make([]Finding, 0, len(held))
	for key, reason := range held {
		kind, name, _ := strings.Cut(key, ":")
		out = append(out, Finding{Kind: kind, Name: name, Reason: reason})
	}
	sortFindings(out)
	return out
}
