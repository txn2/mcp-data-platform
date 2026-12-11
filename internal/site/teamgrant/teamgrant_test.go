package teamgrant

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/site"
)

func TestOpens(t *testing.T) {
	view := Grant{Level: site.LevelView, Environments: []string{"dev"}}
	assert.True(t, view.Opens("dev"))
	assert.False(t, view.Opens("prod"))
	assert.True(t, (&Grant{Level: site.LevelView}).Opens("prod"), "no environments is every one")
	assert.True(t, (&Grant{Level: site.LevelManage, Environments: []string{"dev"}}).Opens("prod"), "manage is site-wide")
}

type teams struct {
	asked string
	err   error
}

func (f *teams) Standing(_ context.Context, _, email, _ string) (Standing, error) {
	f.asked = email
	return Standing{ByEmail: true, Manages: true}, f.err
}

func TestStandingOf(t *testing.T) {
	ctx := context.Background()
	t.Cleanup(func() { Install(nil) })
	assert.Equal(t, Standing{}, StandingOf(ctx, "prj_1", "sam@example.com", ""), "no reader installed opens nothing")
	f := &teams{}
	Install(f)
	assert.Equal(t, Standing{ByEmail: true, Manages: true}, StandingOf(ctx, "prj_1", " Sam@Example.com ", ""))
	assert.Equal(t, "sam@example.com", f.asked, "the address is read normalized")
	f.err = errors.New("db down")
	assert.Equal(t, Standing{}, StandingOf(ctx, "prj_1", "sam@example.com", ""), "a failed read fails closed")
}
