package grantsource

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

type fixed []string

func (f fixed) WritableFolders(context.Context, Grantee) ([]string, error) { return f, nil }

func TestInstallAndUnderSQL(t *testing.T) {
	assert.Nil(t, Installed())
	Install(fixed{"reports"})
	got, err := Installed().WritableFolders(context.Background(), Grantee{})
	assert.NoError(t, err)
	assert.Equal(t, []string{"reports"}, got)
	Install(nil)
	assert.Nil(t, Installed())
	assert.Equal(t, "(p = f OR left(p, length(f) + 1) = f || '/')", UnderSQL("p", "f"))
}

type fixedShares map[string]string

func (f fixedShares) SharePermission(_ context.Context, id string, _ Grantee) string { return f[id] }

func TestInstallShares(t *testing.T) {
	assert.Nil(t, InstalledShares())
	Install(fixed{"reports"})
	InstallShares(fixedShares{"r1": "viewer"})
	assert.Equal(t, "viewer", InstalledShares().SharePermission(context.Background(), "r1", Grantee{}))
	assert.NotNil(t, Installed(), "each source is installed on its own")
	InstallShares(nil)
	assert.Nil(t, InstalledShares())
	assert.NotNil(t, Installed())
	Install(nil)
}
