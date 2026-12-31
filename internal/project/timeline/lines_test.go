package timeline

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project/timeline/change"
	"github.com/txn2/mcp-data-platform/internal/project/timeline/discussed"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
)

// TestTheSentenceOfAComment: where it is, and the files that are no pictures.
func TestTheSentenceOfAComment(t *testing.T) {
	r := &row{key: "pcx1", kind: KindProject, action: change.Commented, project: "prj_a", item: "kp_1", subject: projectevent.SubjectWorkItem, ref: "WEB-4", from: "Order the tills"}
	say := func() string { return plain(sentenceOfComment(r)) }
	assert.Equal(t, "commented on WEB-4 Order the tills", say())
	r.comment = &discussed.Comment{Files: []discussed.File{{Name: "shot.png", Picture: true}, {Name: "plan.pdf"}, {Name: "prices.csv"}}}
	r.n = 1
	assert.Equal(t, "replied to a comment on WEB-4 Order the tills with plan.pdf, prices.csv", say())
	assert.Equal(t, "/portal/projects/prj_a/work/WEB-4#comment-x1", sentenceOfComment(r)[1].Path)
	r.subject, r.comment, r.n, r.to, r.kind = change.SubjectOwn, nil, 0, "th9", project.KindKnowledgePage
	assert.Equal(t, "commented on Order the tills", say())
	assert.True(t, strings.HasSuffix(sentenceOfComment(r)[1].Path, "#thread-th9"))
}

// TestTheValuesOfAnEntry (#3736).
func TestTheValuesOfAnEntry(t *testing.T) {
	v := func(label, kind, words string, value any) worklog.Value {
		return worklog.Value{Label: label, Type: kind, Text: words, Value: value}
	}
	e := &worklog.Entry{LogLabel: "Sign-off", Values: []worklog.Value{
		v("sign-off", attribute.TypeText, "Done\nand dusted", nil), v("By whom", attribute.TypePerson, "Mia Chen", "mia@example.com"), v("Until", attribute.TypeDate, "2027-02-01", nil),
	}}
	assert.Equal(t, []Part{{Text: ": Done and dusted"}, {Text: ", By whom "}, {Person: "mia@example.com"}, {Text: ", Until "}, {Day: "2027-02-01"}}, valuesOf(e))
	assert.Empty(t, valuesOf(nil))
	assert.Empty(t, valuesOf(&worklog.Entry{}))
}

// TestWhereAVersionOpens: at the version where a page shows one.
func TestWhereAVersionOpens(t *testing.T) {
	for kind, want := range map[string]string{
		project.KindAsset: "/x?version=3", project.KindResource: "/x?version=3", project.KindAutomation: "/x/versions?version=3", project.KindPrompt: "", project.KindKnowledgePage: "",
	} {
		assert.Equal(t, want, versionPath(kind, "/x", 3), kind)
		assert.Empty(t, versionPath(kind, "", 3))
	}
}

// TestThePagesOfASearch: a page starts after its cursor, whatever stands at the
// same time, and has one more than fits.
func TestThePagesOfASearch(t *testing.T) {
	at := func(m int) time.Time { return time.Date(2026, 12, 1, 9, m, 0, 0, time.UTC) }
	sc := &scope{Limit: 2, found: []row{{key: "b", at: at(9)}, {key: "c", at: at(5)}, {key: "b", at: at(5)}, {key: "a", at: at(5)}, {key: "z", at: at(1), action: change.RolledBack}}}
	s := &Service{}
	page := func(after place) string {
		rows, err := s.pageRows(t.Context(), sc, after)
		assert.NoError(t, err)
		out := make([]string, 0, len(rows))
		for _, r := range rows {
			out = append(out, fmt.Sprintf("%s%d", r.key, r.at.Minute()))
		}
		return strings.Join(out, " ")
	}
	assert.Equal(t, "b9 c5 b5", page(place{}))
	assert.Equal(t, "b5 a5 z1", page(place{At: at(5).UnixMicro(), Key: "c"}))
	assert.Equal(t, "z1", page(place{At: at(5).UnixMicro(), Key: "a"}))
	assert.Empty(t, page(place{At: at(1).UnixMicro(), Key: "z"}))
	n, back, err := s.sumChanges(t.Context(), sc)
	assert.NoError(t, err)
	assert.Equal(t, []int{5, 1}, []int{n, back})
	for i := range sc.found {
		sc.found[i].line = KindWork
	}
	sc.found[1].line = project.KindAsset
	cells, err := s.changeCells(t.Context(), sc, []time.Time{at(0), at(5), at(6), at(10)})
	assert.NoError(t, err)
	assert.Equal(t, map[string][]Cell{
		KindWork:          {{Column: 0, Changes: 1, RolledBack: 1}, {Column: 1, Changes: 2}, {Column: 2, Changes: 1}},
		project.KindAsset: {{Column: 1, Changes: 1}},
	}, cells)
}

// TestWhatIsDoneWithALogbook: an action of the list is one the tool names and
// both sentences say, with the words of the list.
func TestWhatIsDoneWithALogbook(t *testing.T) {
	v := &view{Reading: &project.Reading{}, projects: map[string]string{"prj_a": "Website"}}
	for _, a := range change.LogActions {
		r := &row{kind: KindProject, action: a[0], project: "prj_a", subject: projectevent.SubjectGroup, item: "log_1", note: "Time"}
		assert.Equal(t, a[1]+" Time", plain(v.sentence(r)))
		assert.Equal(t, capital(a[1])+" Time", v.entry(r).Summary)
		assert.Contains(t, Actions, a[0])
		assert.Contains(t, change.WhatSQL, "'"+a[0]+"'")
	}
}
