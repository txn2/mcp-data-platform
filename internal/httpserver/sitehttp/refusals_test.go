package sitehttp

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/site"
)

func TestFiles_AnUploadOfTooManyFilesSaysHowMany(t *testing.T) {
	f := newFixture(t)
	f.devFiles(1, map[string]string{"index.html": pageV1})
	files := map[string][]byte{}
	for i := range maxUploaded + 1 {
		files[fmt.Sprintf("p%d.txt", i)] = []byte("x")
	}
	rec := f.upload(t, userOwner, "1", "", files)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "you chose 501 files. Choose at most 500, or publish the whole folder")
	assert.Len(t, f.store.releases[siteID], 1, "nothing of it is published")
}

func TestPortal_ARenameOfAnEnvironmentIsNothingElse(t *testing.T) {
	f := newFixture(t)
	for _, body := range []map[string]any{{"rename_to": "qa", "status": "offline"}, {"rename_to": "qa", "requires_approval": true}} {
		rec := f.do(t, http.MethodPut, siteBase+"/environments/stage", userOwner, body)
		assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), "rename_to renames the environment and nothing else")
	}
	assert.NotNil(t, f.store.sites[siteID].Environment("stage"))
	assert.Nil(t, f.store.sites[siteID].Environment("qa"))
	assert.False(t, f.store.sites[siteID].Environment("stage").RequiresApproval)
	assert.Equal(t, site.EnvDev, f.store.sites[siteID].MainEnvironment)
}
