package sitetool

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// The zip of a release is for who manages the site, and leaves no copy in
// Resources.
func TestZip(t *testing.T) {
	ctx := context.Background()
	f, lander := exportFixture(t)
	publishMixed(t, f)
	z, err := f.tool.Exports.Zip(ctx, sitesvc.Actor{Email: "ada@example.com", Admin: true}, ExportRequest{Site: siteName, Environment: site.EnvDev})
	require.NoError(t, err)
	assert.Regexp(t, `^`+siteName+`.*\.zip$`, z.Name)
	var out bytes.Buffer
	require.NoError(t, z.Write(&out))
	files := unzip(t, out.Bytes())
	assert.Equal(t, "<h1>home</h1>", string(files[indexName]))
	assert.Equal(t, png3093, files["img/logo.png"])
	assert.Empty(t, lander.filed)

	_, err = f.tool.Exports.Zip(ctx, sitesvc.Actor{Email: "joe@example.com"}, ExportRequest{Site: siteName, Environment: site.EnvDev})
	require.Error(t, err)
	_, err = f.tool.Exports.Zip(ctx, sitesvc.Actor{Admin: true}, ExportRequest{Site: "gone"})
	require.ErrorIs(t, err, site.ErrNotFound)
	_, err = f.tool.Exports.Zip(ctx, sitesvc.Actor{Admin: true}, ExportRequest{Site: siteName, Environment: "prod"})
	require.Error(t, err, "prod has no release to pack")
}
