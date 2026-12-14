package textpatch

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const tightDoc = "## Scope\nOld text.\n\n## Method\nSteps here.\n"

func headingsOf(body string, syntax Syntax) []string {
	secs := Outline(body, syntax)
	out := make([]string, 0, len(secs))
	for _, s := range secs {
		out = append(out, s.Heading)
	}
	return out
}

func TestReplaceSectionKeepsTheNextHeading(t *testing.T) {
	tests := []struct {
		name, body, section, text, want string
	}{
		{"no line break", tightDoc, "Scope", "## Scope\nNew.", "## Scope\nNew.\n\n## Method\nSteps here.\n"},
		{"one line break", tightDoc, "Scope", "## Scope\nNew.\n", "## Scope\nNew.\n\n## Method\nSteps here.\n"},
		{"a blank line already", tightDoc, "Scope", "## Scope\nNew.\n\n", "## Scope\nNew.\n\n## Method\nSteps here.\n"},
		{"two blank lines are kept", tightDoc, "Scope", "## Scope\nNew.\n\n\n", "## Scope\nNew.\n\n\n## Method\nSteps here.\n"},
		{"trailing spaces", tightDoc, "Scope", "## Scope\nNew.\n\n  ", "## Scope\nNew.\n\n  \n## Method\nSteps here.\n"},
		{"the last section gains nothing", tightDoc, "Method", "## Method\nNew.", "## Scope\nOld text.\n\n## Method\nNew."},
		{"an empty text deletes", tightDoc, "Scope", "", "## Method\nSteps here.\n"},
		{"CRLF", "## A\r\na\r\n\r\n## B\r\nb\r\n", "A", "## A\r\nnew", "## A\r\nnew\r\n\r\n## B\r\nb\r\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := applyOK(t, tt.body, Edit{Op: OpReplaceSection, Section: tt.section, Text: tt.text})
			assert.Equal(t, tt.want, res.Body)
			want := "## Method"
			if strings.Contains(tt.body, "## B") {
				want = "## B"
			}
			assert.Contains(t, headingsOf(res.Body, SyntaxMarkdown), want)
		})
	}
}

func TestReplaceSectionShowsTheSeparationInItsDiff(t *testing.T) {
	res := applyOK(t, "## A\na\n## B\nb\n", Edit{Op: OpReplaceSection, Section: "A", Text: "## A\nnew"})
	assert.Equal(t, "## A\nnew\n\n## B\nb\n", res.Body)
	assert.Contains(t, res.Diff, "+new\n+\n ## B")
}

func TestMoveSectionKeepsEveryHeading(t *testing.T) {
	const body = "Intro.\n\n## One\n1\n\n## Two\n2\n\n## Three\n3"
	tests := []struct {
		name, want string
		edit       Edit
	}{
		{"the unterminated last section to the start", "## Three\n3\n\nIntro.\n\n## One\n1\n\n## Two\n2\n\n", Edit{Section: "Three", Position: PositionStart}},
		{"the unterminated last section before another", "Intro.\n\n## Three\n3\n\n## One\n1\n\n## Two\n2\n\n", Edit{Section: "Three", Before: "One"}},
		{"a section after the unterminated last", "Intro.\n\n## Two\n2\n\n## Three\n3\n\n## One\n1\n\n", Edit{Section: "One", Position: PositionEnd}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.edit.Op = OpMoveSection
			res := applyOK(t, body, tt.edit)
			assert.Equal(t, tt.want, res.Body)
			assert.ElementsMatch(t, []string{"## One", "## Two", "## Three"}, headingsOf(res.Body, SyntaxMarkdown))
			assert.Equal(t, headingLine(tt.want, "## "+tt.edit.Section), res.Edits[0].Line)
		})
	}
}

// headingLine is the 1-based line heading is on.
func headingLine(body, heading string) int {
	before, _, _ := strings.Cut(body, heading)
	return 1 + strings.Count(before, "\n")
}

func TestHTMLRegionsAreJoinedAsWritten(t *testing.T) {
	const body = "<h2>A</h2><p>a</p><h2>B</h2><p>b</p>"
	res, err := Apply(body, []Edit{{Op: OpReplaceSection, Section: "A", Text: "<h2>A</h2><p>new</p>"}}, Options{Syntax: SyntaxHTML})
	require.NoError(t, err)
	assert.Equal(t, "<h2>A</h2><p>new</p><h2>B</h2><p>b</p>", res.Body)
	res, err = Apply(body, []Edit{{Op: OpMoveSection, Section: "B", Position: PositionStart}}, Options{Syntax: SyntaxHTML})
	require.NoError(t, err)
	assert.Equal(t, "<h2>B</h2><p>b</p><h2>A</h2><p>a</p>", res.Body)
}

func TestSectionSpanIsWhatReplaceSectionReplaces(t *testing.T) {
	for _, s := range Outline(tightDoc, SyntaxMarkdown) {
		start, end := s.Span()
		assert.True(t, strings.HasPrefix(tightDoc[start:end], s.Heading))
		assert.Equal(t, s.SizeBytes, end-start)
	}
}

// TestSectionName: the name of a section selects that section alone, and a
// section no name can select has none.
func TestSectionName(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       []string
	}{
		{"unique headings", "# A\n\n## B\n", []string{"# A", "## B"}},
		{"a title under two parents", "# R\n## One\n### Notes\n## Two\n### Notes\n", []string{"# R", "## One", "R > One > Notes", "## Two", "R > Two > Notes"}},
		{"the same path twice", "# A\n## B\n## B\n", []string{"# A", "", ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			secs := Outline(tc.body, SyntaxMarkdown)
			got := make([]string, 0, len(secs))
			for i := range secs {
				got = append(got, SectionName(secs, i))
			}
			assert.Equal(t, tc.want, got)
		})
	}
}
