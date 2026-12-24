package site

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFoldersOpen(t *testing.T) {
	assert.Equal(t, []Opens{}, (*Site)(nil).FoldersOpen())
	got := (&Site{Environments: []Environment{
		{Name: "dev"},
		{Name: "stage", InternalView: true},
		{Name: "app", Access: AccessApplication, InternalView: true},
		{Name: "prod", PublicDomains: []string{"www.example.com", "example.com"}},
	}}).FoldersOpen()
	require.Len(t, got, 4)
	assert.Equal(t, "dev", got[0].Environment)
	assert.Contains(t, got[0].OpenTo, "whoever it is shared with")
	assert.NotContains(t, got[0].OpenTo, "anyone")
	assert.Contains(t, got[1].OpenTo, "everyone signed in to the platform")
	assert.Contains(t, got[2].OpenTo, "application environment app")
	assert.Contains(t, got[3].OpenTo, "anyone, with no sign-in, at www.example.com, example.com")
	assert.Contains(t, got[3].OpenTo, "at its private addresses administrators")
}
