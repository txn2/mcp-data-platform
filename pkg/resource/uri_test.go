package resource

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildURI(t *testing.T) {
	tests := []struct {
		scheme   string
		scope    Scope
		scopeID  string
		category string
		filename string
		want     string
	}{
		{"mcp", ScopeGlobal, "", "playbooks", "readme.md", "mcp://global/playbooks/readme.md"},
		{"mcp", ScopePersona, "finance", "templates", "spec.yaml", "mcp://persona/finance/templates/spec.yaml"},
		{"mcp", ScopeUser, "user-123", "samples", "data.csv", "mcp://user/user-123/samples/data.csv"},
		{"acme", ScopeGlobal, "", "references", "guide.md", "acme://global/references/guide.md"},
		{"", ScopeGlobal, "", "samples", "test.csv", "mcp://global/samples/test.csv"}, // default scheme
		{"mcp", ScopeGlobal, "", "", "readme.md", "mcp://global/readme.md"},
		{"mcp", ScopeProject, "p1", "", "report.pdf", "mcp://project/p1/report.pdf"},
	}
	for _, tt := range tests {
		got := BuildURI(tt.scheme, tt.scope, tt.scopeID, tt.category, tt.filename)
		if got != tt.want {
			t.Errorf("BuildURI(%q, %q, %q, %q, %q) = %q, want %q",
				tt.scheme, tt.scope, tt.scopeID, tt.category, tt.filename, got, tt.want)
		}
	}
}

func TestBuildS3Key(t *testing.T) {
	got := BuildS3Key(ScopeGlobal, "", "res-id", "file.txt")
	want := "resources/global/global/res-id/file.txt"
	if got != want {
		t.Errorf("BuildS3Key global = %q, want %q", got, want)
	}

	got = BuildS3Key(ScopePersona, "finance", "res-id", "spec.yaml")
	want = "resources/persona/finance/res-id/spec.yaml"
	if got != want {
		t.Errorf("BuildS3Key persona = %q, want %q", got, want)
	}

	got = BuildS3Key(ScopeUser, "u-123", "res-id", "data.csv")
	want = "resources/user/u-123/res-id/data.csv"
	if got != want {
		t.Errorf("BuildS3Key user = %q, want %q", got, want)
	}
}

func TestParseURI(t *testing.T) {
	tests := []struct {
		scheme  string
		uri     string
		scope   Scope
		scopeID string
		path    string
		ok      bool
	}{
		{"mcp", "mcp://global/playbooks/readme.md", ScopeGlobal, "", "playbooks/readme.md", true},
		{"mcp", "mcp://persona/finance/templates/spec.yaml", ScopePersona, "finance", "templates/spec.yaml", true},
		{"mcp", "mcp://user/u-123/samples/data.csv", ScopeUser, "u-123", "samples/data.csv", true},
		{"acme", "acme://global/refs/guide.md", ScopeGlobal, "", "refs/guide.md", true},
		{"mcp", "other://global/test", "", "", "", false}, // wrong scheme
		{"mcp", "mcp://unknown/test", "", "", "", false},  // unknown scope
		{"mcp", "mcp://persona", "", "", "", false},       // missing path
		{"mcp", "mcp://user/", "", "", "", false},         // missing scope_id path
	}
	for _, tt := range tests {
		parsed, err := ParseURI(tt.scheme, tt.uri)
		if tt.ok {
			if err != nil {
				t.Errorf("ParseURI(%q, %q) unexpected error: %v", tt.scheme, tt.uri, err)
				continue
			}
			if parsed.Scope != tt.scope || parsed.ScopeID != tt.scopeID || parsed.Path != tt.path {
				t.Errorf("ParseURI(%q, %q) = (%q, %q, %q), want (%q, %q, %q)",
					tt.scheme, tt.uri, parsed.Scope, parsed.ScopeID, parsed.Path, tt.scope, tt.scopeID, tt.path)
			}
		} else if err == nil {
			t.Errorf("ParseURI(%q, %q) expected error", tt.scheme, tt.uri)
		}
	}
}

// rows is a store of files by id, whose addresses are their URIs.
type rows struct {
	files []Resource
	err   error
}

func (r rows) find(match func(Resource) bool) (*Resource, error) {
	if r.err != nil {
		return nil, r.err
	}
	for i := range r.files {
		if match(r.files[i]) {
			return &r.files[i], nil
		}
	}
	return nil, fmt.Errorf("scanning resource: %w", sql.ErrNoRows)
}

func (r rows) Get(_ context.Context, id string) (*Resource, error) {
	return r.find(func(f Resource) bool { return f.ID == id })
}

func (r rows) GetByURI(_ context.Context, uri string) (*Resource, error) {
	return r.find(func(f Resource) bool { return f.URI == uri })
}

// An id and an address find the same file, in the stored scheme and in the
// default one; a file the caller may not open reads in exactly the words of
// one that is not there (#3191, #3196).
func TestFind(t *testing.T) {
	st := rows{files: []Resource{
		{ID: "a", Scope: ScopeUser, ScopeID: "ann", URI: "acme://user/ann/x/a.csv"},
		{ID: "b", Scope: ScopeUser, ScopeID: "bob", URI: "acme://user/bob/x/b.csv"},
	}}
	ann := Claims{Sub: "ann"}
	for _, name := range []string{"a", "acme://user/ann/x/a.csv", "mcp://user/ann/x/a.csv"} {
		got, err := ann.Find(t.Context(), st, "acme", name)
		require.NoError(t, err, name)
		assert.Equal(t, "a", got.ID, name)
	}
	for _, pair := range [][2]string{{"b", "nope"}, {"acme://user/bob/x/b.csv", "acme://user/bob/x/nope.csv"}, {"mcp://user/bob/x/b.csv", "mcp://user/bob/x/nope.csv"}} {
		_, hidden := ann.Find(t.Context(), st, "acme", pair[0])
		_, absent := ann.Find(t.Context(), st, "acme", pair[1])
		require.ErrorIs(t, hidden, ErrNoSuchResource)
		require.ErrorIs(t, absent, ErrNoSuchResource)
		words := `there is no managed resource %q you can see: ` + ErrNoSuchResource.Error()
		assert.Equal(t, fmt.Sprintf(words, pair[0]), hidden.Error())
		assert.Equal(t, fmt.Sprintf(words, pair[1]), absent.Error())
	}
	_, err := ann.Find(t.Context(), st, "mcp", "mcp://user/ann/x/a.csv")
	require.ErrorIs(t, err, ErrNoSuchResource, "a deployment on the default scheme has one form")

	down := errors.New("connection refused")
	for _, name := range []string{"a", "mcp://user/ann/x/a.csv"} {
		_, err = ann.Find(t.Context(), rows{err: down}, "acme", name)
		require.ErrorIs(t, err, down)
		assert.NotErrorIs(t, err, ErrNoSuchResource, "a lookup that failed is not a file that is gone")
	}
}
