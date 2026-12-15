// Package axe is the accessibility rule set a capture runs on its page
// (#3076): axe-core, pinned and embedded (SOURCE.md), and the reading of what
// it found, bounded and as a capture repeats it. internal/headless hands the
// rule set to the page over the DevTools protocol, so nothing is fetched when
// a capture runs and no Content-Security-Policy of the page applies to it.
package axe

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
)

// Source is the rule set, as the page is handed it.
//
//go:embed axe.min.js
var Source string

// Run runs the rule set over the page's document and resolves to its
// violations as [rule, impact, help, elements, [selectors]]. Frames are not
// entered: a frame is its own page.
const Run = `axe.run(document,{iframes:false,elementRef:false,resultTypes:["violations"],selectors:true,ancestry:false,xpath:false,absolutePaths:false})` +
	`.then(function(r){return JSON.stringify(r.violations.map(function(v){return [v.id,v.impact||"",v.help||"",v.nodes.length,` +
	`v.nodes.slice(0,3).map(function(n){return [].concat(n.target[0]||"").join(" ")})]}))})`

const (
	// MaxProblems bounds the problems one check lists; Accessibility.Total
	// counts every one.
	MaxProblems = 100
	// maxSelectors is how many elements of one problem are named.
	maxSelectors = 3
	// maxSelectorText bounds one listed selector, maxHelpText a problem's
	// explanation and maxRuleText its rule's name.
	maxSelectorText = 200
	maxHelpText     = 300
	maxRuleText     = 80
)

// The impacts a problem is rated at, most severe first.
var impacts = []string{"critical", "serious", "moderate", "minor"}

// CheckFailed is what Accessibility.Error says when the rules could not run.
const CheckFailed = "The check could not run on this page."

// errUnread is an answer runAxe never writes.
var errUnread = errors.New("axe: an unexpected finding")

// Accessibility is what the rule set found on a page as it was drawn (#3076).
type Accessibility struct {
	// Problems is each rule the page breaks, most severe first, at most
	// MaxProblems of them, never nil.
	Problems []Problem `json:"problems"`
	// Total is how many rules the page breaks.
	Total int `json:"total" example:"4"`
	// ByImpact is how many of them are rated at each impact.
	ByImpact map[string]int `json:"by_impact"`
	// Error is set when the check could not run; the picture is still drawn.
	Error string `json:"error,omitempty"`
}

// Problem is one rule a page breaks. Its text is the rule set's own, and its
// selectors are bounded and stripped of control characters, since the page
// chooses its own ids and classes; no field's value is ever included.
type Problem struct {
	Rule   string `json:"rule" example:"image-alt"`
	Impact string `json:"impact" example:"serious"`
	// Help is the problem in one line.
	Help string `json:"help" example:"Images must have alternate text"`
	// Elements is how many elements break the rule.
	Elements int `json:"elements" example:"2"`
	// Selectors names the first few of them.
	Selectors []string `json:"selectors"`
}

// Failed is a check that could not run.
func Failed() *Accessibility {
	return &Accessibility{Problems: []Problem{}, ByImpact: byImpact(nil), Error: CheckFailed}
}

// valueSelector is the part of a selector that names an attribute holding a
// field's value, which a finding never repeats.
var valueSelector = regexp.MustCompile(`(?i)\[value[^\]]*\]`)

// violation is one entry of runAxe's answer.
type violation struct {
	rule, impact, help string
	elements           int
	selectors          []string
}

// UnmarshalJSON reads [rule, impact, help, elements, [selectors]].
func (v *violation) UnmarshalJSON(b []byte) error {
	fields := []any{&v.rule, &v.impact, &v.help, &v.elements, &v.selectors}
	var parts []json.RawMessage
	if err := json.Unmarshal(b, &parts); err != nil || len(parts) != len(fields) {
		return errUnread
	}
	for i, dst := range fields {
		if err := json.Unmarshal(parts[i], dst); err != nil {
			return err //nolint:wrapcheck // read as a check that could not run
		}
	}
	return nil
}

// Read is what the rule set found, from what Run resolved to, bounded and as
// a capture repeats it.
func Read(raw string) *Accessibility {
	var found []violation
	if err := json.Unmarshal([]byte(raw), &found); err != nil {
		return Failed()
	}
	problems := make([]Problem, 0, len(found))
	for _, v := range found {
		problems = append(problems, v.problem())
	}
	slices.SortStableFunc(problems, func(a, b Problem) int {
		return cmp.Or(cmp.Compare(rank(a.Impact), rank(b.Impact)), cmp.Compare(b.Elements, a.Elements))
	})
	return &Accessibility{Problems: problems[:min(len(problems), MaxProblems)], Total: len(problems), ByImpact: byImpact(problems)}
}

// problem is v as a finding lists it.
func (v violation) problem() Problem {
	impact := v.impact
	if rank(impact) == len(impacts) {
		impact = "minor"
	}
	p := Problem{Rule: Plain(v.rule, maxRuleText), Impact: impact, Help: Plain(v.help, maxHelpText), Elements: max(v.elements, 0), Selectors: []string{}}
	for _, s := range v.selectors[:min(len(v.selectors), maxSelectors)] {
		p.Selectors = append(p.Selectors, Plain(strings.TrimSpace(valueSelector.ReplaceAllString(s, "")), maxSelectorText))
	}
	return p
}

// rank is an impact's place, most severe first; one the list does not name
// comes last.
func rank(impact string) int {
	if i := slices.Index(impacts, impact); i >= 0 {
		return i
	}
	return len(impacts)
}

// byImpact counts problems at each impact, every impact named.
func byImpact(problems []Problem) map[string]int {
	out := make(map[string]int, len(impacts))
	for _, i := range impacts {
		out[i] = 0
	}
	for _, p := range problems {
		out[p.Impact]++
	}
	return out
}

// Plain is text a page wrote, as a capture repeats it: without control
// characters and cut to at most limit bytes.
func Plain(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == 0x2028 || r == 0x2029 {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	if len(s) > limit {
		s = strings.ToValidUTF8(s[:limit], "") + "..."
	}
	return s
}
