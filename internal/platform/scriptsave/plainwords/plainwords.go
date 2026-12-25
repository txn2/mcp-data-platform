// Package plainwords says why a save of an automation's code is refused in
// the words of the person at the page (#3406), beside the sentences the save
// gate gives an assistant.
package plainwords

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/bodyselect"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlint"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/internal/platform/scripttest"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Why a save is refused.
const (
	NoCode      = "no_code"
	TooLong     = "too_long"
	Mistakes    = "mistakes"
	NoTests     = "no_tests"
	TestsFailed = "tests_failed"
	TooLittle   = "too_little_tested"
	NotTested   = "result_not_tested"
	Other       = "other"
)

// Refusal is one reason that the code cannot be saved.
type Refusal struct {
	Why   string `json:"why" enums:"no_code,too_long,mistakes,no_tests,tests_failed,too_little_tested,result_not_tested,other" example:"mistakes"`
	Title string `json:"title" example:"It cannot be saved: 1 mistake"`
	Text  string `json:"text,omitempty"`
	Items []Item `json:"items"`
}

// Item is one place in the code.
type Item struct {
	Line   int    `json:"line,omitempty" example:"12"`
	ToLine int    `json:"to_line,omitempty" example:"14"`
	Name   string `json:"name,omitempty" example:"test_main"`
	Text   string `json:"text,omitempty" example:"A colon is missing."`
	Hint   string `json:"hint,omitempty" example:"Write “:” at the end of the line."`
}

const cannot = "It cannot be saved: "

// splitIt is the hint for a function that is too much at once.
const splitIt = "Move parts of it to functions of their own."

// OfSource is why the source is refused before the gate reads it, and nil when
// it is not.
func OfSource(source string) []Refusal {
	if strings.TrimSpace(source) == "" {
		return one(NoCode, "there is no code", "Write the code first, or discard your changes to get the saved code back.", nil)
	}
	if n := len(source); n > script.MaxSourceBytes {
		return one(TooLong, "the code is too long", fmt.Sprintf("The code is %d KB. The most is %d KB. Move functions to a library.",
			(n+1023)/1024, script.MaxSourceBytes/1024), nil)
	}
	report := scriptrun.Validate(source)
	if report.OK {
		return nil
	}
	return mistakes(source, report.Findings)
}

// Of is every reason the gate refuses the save, and none when it only asks
// what will be different.
func Of(res scriptsave.Result) []Refusal {
	out := []Refusal{}
	if !res.Refused() || res.ChangeNeeded {
		return out
	}
	if len(res.Lint.Refused) > 0 {
		out = append(out, mistakes(res.Lint.Source, res.Lint.Refused)...)
	}
	for _, why := range res.Others {
		out = append(out, one(Other, "something it needs is not right", why, nil)...)
	}
	if res.Tests != nil {
		out = append(out, tests(res.Tests)...)
	}
	if len(out) == 0 {
		out = one(Other, "one thing is missing", res.Refusal, nil)
	}
	return out
}

func one(why, title, text string, items []Item) []Refusal {
	if items == nil {
		items = []Item{}
	}
	return []Refusal{{Why: why, Title: cannot + title, Text: text, Items: items}}
}

func mistakes(source string, found []scriptrun.Finding) []Refusal {
	items := make([]Item, 0, len(found))
	for _, f := range found {
		if f.Severity == scriptrun.SeverityWarning {
			continue
		}
		text, hint := finding(source, f)
		items = append(items, Item{Line: f.Line, Text: text, Hint: hint})
	}
	return one(Mistakes, count(len(items), "mistake"), "", items)
}

func tests(r *scripttest.Report) []Refusal {
	switch {
	case r.SaveRefusal() == "":
		return nil
	case len(r.Tests) == 0:
		return one(NoTests, "there are no tests", "At least one test is needed. A test runs the code with the recorded answers "+
			"of an earlier run and compares the result.", nil)
	case r.Failed > 0:
		return failed(r)
	case r.Coverage.Percent < scripttest.MinCoverage:
		return one(TooLittle, "too little is tested", fmt.Sprintf("The tests reach %d%% of the code. At least %d%% is needed. No test reaches these lines:",
			int(r.Coverage.Percent), int(scripttest.MinCoverage)), Gaps(r.Coverage.MissedLines))
	default:
		items := make([]Item, 0, len(r.Unread))
		for _, name := range r.Unread {
			items = append(items, Item{Name: name})
		}
		return one(NotTested, "a result is not tested", "No test looks at these parts of the result. Add a line to a test that compares a whole row.", items)
	}
}

func failed(r *scripttest.Report) []Refusal {
	items := make([]Item, 0, r.Failed)
	nothing, blind := 0, 0
	for _, t := range r.Tests {
		if t.Passed {
			continue
		}
		text := t.Failure
		switch {
		case t.ComparesNothing:
			nothing++
			text = "This test does not compare anything."
		case t.IgnoresData:
			blind++
			text = "This test also passes with wrong data."
		}
		items = append(items, Item{Line: t.Line, Name: t.Name, Text: text})
	}
	switch len(items) {
	case nothing:
		return one(TestsFailed, "a test compares nothing", "Add a line that says what the result must be, for example with assert.eq.", items)
	case blind:
		return one(TestsFailed, "a test does not find mistakes", "Compare a value that comes from the data.", items)
	}
	return one(TestsFailed, fmt.Sprintf("%d of %s failed", r.Failed, count(len(r.Tests), "test")),
		"Correct the code. If the new result is right, correct the test.", items)
}

// Gaps is lines, ascending, as the stretches they form.
func Gaps(lines []int) []Item {
	out := []Item{}
	for _, n := range lines {
		if last := len(out) - 1; last >= 0 && out[last].ToLine == n-1 {
			out[last].ToLine = n
			continue
		}
		out = append(out, Item{Line: n, ToLine: n})
	}
	return out
}

func count(n int, thing string) string {
	if n == 1 {
		return "1 " + thing
	}
	return fmt.Sprintf("%d %ss", n, thing)
}

// words is a finding's sentence and what to do about it; %s in the sentence is
// the name the finding is about.
type words struct{ text, hint string }

var rules = map[string]words{
	scriptlint.RuleMissingDocstring: {"The function “%s” has no description.", "Write one sentence in three quotes below the “def” line."},
	scriptlint.RuleUnusedVariable:   {"“%s” is set but never used.", "Delete it, or use it."},
	scriptlint.RuleUnusedParameter:  {"“%s” is given to the function but never used.", "Delete it, or use it."},
	scriptlint.RuleShadowedName:     {"“%s” is already the name of something built in.", "Choose another name."},
	scriptlint.RuleCyclomatic:       {"The function “%s” makes too many decisions.", splitIt},
	scriptlint.RuleCognitive:        {"The function “%s” is too hard to follow.", splitIt},
	scriptlint.RuleFunctionLength:   {"The function “%s” is too long.", splitIt},
	scriptlint.RuleNestingDepth:     {"The function “%s” has too many levels inside each other.", "Move the inner part to a function of its own."},
	scriptlint.RuleSQLFromValues:    {"The query is put together from values.", "Write :name in the query and give the value in params."},
	scriptlint.RuleCallInLoop:       {"It asks a service once for each item of a list.", "Ask for all items in one call."},
	scriptlint.RuleStateWithoutRead: {"It writes the memory for the next run but never reads it.", "Read run.state first, or do not write it."},
	scriptlint.RuleTopLevelWork:     {"This line does work outside a function.", "Move it into main()."},
}

// syntax is the parser's messages, the first that fits.
var syntax = []struct {
	is *regexp.Regexp
	words
}{
	{regexp.MustCompile(`want ':'`), words{"A colon is missing.", "Write “:” at the end of the line."}},
	{regexp.MustCompile(`(?i)in string|string literal|unclosed string`), words{"A text is not closed.", "Write the same quote at the end of the text."}},
	{regexp.MustCompile(`want '?[)\]}]|want '[,)\]}]'|unclosed`), words{"A bracket is not closed.", "Add the closing bracket."}},
	{regexp.MustCompile(`(?i)indent`), words{"The spaces at the start of the line do not fit.", "Use the same number of spaces as the lines around it."}},
}

var (
	undefined = regexp.MustCompile("undefined: `?([A-Za-z_][A-Za-z0-9_]*)")
	word      = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]{2,}`)
	named     = regexp.MustCompile("`([^`]+)`")
)

// like is the name in source that name was most likely meant as, or "".
func like(source, name string) string {
	seen := map[string]bool{name: true}
	names := []string{}
	for _, w := range word.FindAllString(source, -1) {
		if !seen[w] {
			seen[w] = true
			names = append(names, w)
		}
	}
	return bodyselect.Closest(name, names)
}

func finding(source string, f scriptrun.Finding) (text, hint string) {
	if w, ok := rules[f.Rule]; ok {
		if !strings.Contains(w.text, "%s") {
			return w.text, w.hint
		}
		if m := named.FindStringSubmatch(f.Message); m != nil {
			return fmt.Sprintf(w.text, m[1]), w.hint
		}
	}
	if m := undefined.FindStringSubmatch(f.Message); m != nil {
		text = "The name “" + m[1] + "” is not defined."
		if near := like(source, m[1]); near != "" {
			return text, "Did you mean “" + near + "”?"
		}
		return text, f.Hint
	}
	if f.Rule == "" {
		for _, s := range syntax {
			if s.is.MatchString(f.Message) {
				return s.text, s.hint
			}
		}
	}
	return f.Message, f.Hint
}
