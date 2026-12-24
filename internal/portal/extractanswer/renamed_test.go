package extractanswer

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

type fakeLander struct {
	toolkit.ResourceLander
	dest toolkit.ResourceDestination
	body string
	err  error
}

func (l *fakeLander) LandResource(_ context.Context, dest toolkit.ResourceDestination, r io.Reader, _ string) (*toolkit.ResourceLanding, error) {
	b, _ := io.ReadAll(r)
	l.dest, l.body = dest, string(b)
	return &toolkit.ResourceLanding{Reference: "mcp:resource:list", URI: "mcp://user/u/extract-reports/list.csv", Version: 2}, l.err
}

// renamedArchive is n members in a folder whose name was changed, and one that
// was not renamed.
func renamedArchive(n int) *Archive {
	out := &Archive{Format: "zip", Members: make([]Member, 0, n+1)}
	for i := range n {
		m := Member{Member: fmt.Sprintf("Team Photos/%04d.png", i)}
		m.Path, m.Filename = "sites/harbor/media/team-photos", fmt.Sprintf("%04d.png", i)
		out.Members = append(out.Members, m)
	}
	same := Member{Member: "./docs/a.pdf"}
	same.Path, same.Filename = "sites/harbor/media/docs", "a.pdf"
	out.Members = append(out.Members, same)
	return out
}

func TestSummarize_EveryRenamedMemberIsGiven(t *testing.T) {
	x := Call{Archive: "mcp:resource:a", Folder: "sites/harbor/media/", Summary: true}
	l := &fakeLander{}
	x.Lander = l

	few := Summarize(t.Context(), x, renamedArchive(renamedInline))
	require.Len(t, few.RenamedMembers, renamedInline)
	assert.Equal(t, RenamedMember{Member: "Team Photos/0000.png", Address: "sites/harbor/media/team-photos/0000.png"}, few.RenamedMembers[0])
	assert.Nil(t, few.RenamedFile)
	assert.Empty(t, l.body)

	many := Summarize(t.Context(), x, renamedArchive(600))
	assert.Equal(t, 600, many.Renamed)
	assert.Empty(t, many.RenamedMembers)
	assert.Equal(t, &RenamedFile{Reference: "mcp:resource:list", URI: "mcp://user/u/extract-reports/list.csv", Version: 2}, many.RenamedFile)
	assert.Contains(t, many.Message, "renamed_file")
	rows, err := csv.NewReader(strings.NewReader(l.body)).ReadAll()
	require.NoError(t, err)
	require.Len(t, rows, 601)
	assert.Equal(t, []string{"Team Photos/0599.png", "sites/harbor/media/team-photos/0599.png"}, rows[600])
	assert.Empty(t, l.dest.Scope, "in the caller's own library, never the folder a site may serve")
	assert.Equal(t, "extract-reports", l.dest.Path)
	assert.Equal(t, "sites-harbor-media-renamed.csv", l.dest.Filename)

	l.err = errors.New("full")
	assert.Len(t, Summarize(t.Context(), x, renamedArchive(600)).RenamedMembers, 600, "the list is never lost")
	x.Lander, x.Archive, x.Source = nil, "", "s3://b/p on connection c"
	assert.Len(t, Summarize(t.Context(), x, renamedArchive(600)).RenamedMembers, 600)
}

func TestSummarize_NothingRenamedSaysNothing(t *testing.T) {
	out := renamedArchive(0)
	s := Summarize(t.Context(), Call{Folder: "sites/harbor/media"}, out)
	assert.Zero(t, s.Renamed)
	assert.Empty(t, s.RenamedMembers)
	assert.NotContains(t, s.Message, "renamed_members")
}
