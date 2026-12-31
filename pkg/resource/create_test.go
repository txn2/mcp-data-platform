package resource

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newResourceInput is a valid create, which each test varies one field of.
func newResourceInput() NewResource {
	return NewResource{
		Scope: ScopeGlobal, Path: "samples", Filename: "weather.csv",
		DisplayName: "Daily Weather", Description: "Highs and lows",
		Tags: []string{}, Content: bytes.NewReader([]byte("day,high\nmon,71\n")), MIMEType: "text/csv",
	}
}

func createClaims() *Claims {
	return &Claims{Sub: "user-1", Email: "analyst@example.com"}
}

// TestCreateResourceOffHTTP covers the create path as a caller that is not the
// upload route reaches it: no request, no multipart form, just the record and
// its bytes. It is the entry point manage_resource and any other non-browser
// writer goes through, so it is exercised here rather than only through the
// handler.
func TestCreateResourceOffHTTP(t *testing.T) {
	store, s3 := newMockStore(), newMockS3()
	deps := Deps{Store: store, S3Client: s3, S3Bucket: "b", URIScheme: "mcp"}

	res, err := CreateResource(t.Context(), deps, createClaims(), newResourceInput())

	require.NoError(t, err)
	assert.Equal(t, "mcp://global/samples/weather.csv", res.URI)
	assert.Equal(t, "user-1", res.UploaderSub)
	assert.Equal(t, int64(16), res.SizeBytes)
	assert.Equal(t, "day,high\nmon,71\n", string(s3.objects[res.S3Key]))
}

func TestCreateResourceFallsBackToTheDefaultURIScheme(t *testing.T) {
	deps := Deps{Store: newMockStore(), S3Client: newMockS3(), S3Bucket: "b"}

	res, err := CreateResource(t.Context(), deps, createClaims(), newResourceInput())

	require.NoError(t, err)
	assert.Equal(t, DefaultURIScheme+"://global/samples/weather.csv", res.URI,
		"a caller that names no scheme gets the platform's, not an empty one")
}

func TestCreateResourceHonoursAConfiguredURIScheme(t *testing.T) {
	deps := Deps{Store: newMockStore(), S3Client: newMockS3(), S3Bucket: "b", URIScheme: "custom"}

	res, err := CreateResource(t.Context(), deps, createClaims(), newResourceInput())

	require.NoError(t, err)
	assert.Equal(t, "custom://global/samples/weather.csv", res.URI)
}

func TestCreateResourceWithoutBlobStorage(t *testing.T) {
	store := newMockStore()

	res, err := CreateResource(t.Context(), Deps{Store: store, URIScheme: "mcp"}, createClaims(), newResourceInput())

	require.NoError(t, err, "a deployment with no blob client still records the row, as the upload route does")
	assert.NotEmpty(t, res.S3Key)
}

// duplicateInsertStore answers the way Postgres does when the scope/category/
// filename unique index rejects a row.
type duplicateInsertStore struct{ mockStore }

func (*duplicateInsertStore) Insert(context.Context, Resource) error {
	return fmt.Errorf("pq: duplicate key value violates unique constraint %q", "resources_uri_key")
}

func TestCreateResourceReportsADuplicateAsAConflict(t *testing.T) {
	s3 := newMockS3()
	deps := Deps{
		Store: &duplicateInsertStore{mockStore: *newMockStore()}, S3Client: s3, S3Bucket: "b", URIScheme: "mcp",
	}

	_, err := CreateResource(t.Context(), deps, createClaims(), newResourceInput())

	require.Error(t, err)
	assert.Contains(t, err.Error(), "already exists")
	assert.Empty(t, s3.objects, "a create that leaves no row must leave no object either")
}

// takenStore refuses the names that another file has, as the unique index does.
type takenStore struct {
	mockStore
	taken map[string]bool
	asked []string
}

func (s *takenStore) Insert(ctx context.Context, r Resource) error {
	s.asked = append(s.asked, r.Filename)
	if s.taken[r.Filename] {
		return fmt.Errorf("pq: duplicate key value violates unique constraint %q", "resources_uri_key")
	}
	return s.mockStore.Insert(ctx, r)
}

// TestCreateResourceTakesTheNextName: a name that another file got while this
// one was being stored is exchanged for the next one, and only when the writer
// has one to give.
func TestCreateResourceTakesTheNextName(t *testing.T) {
	names := func(given ...string) func(context.Context) (string, error) {
		return func(context.Context) (string, error) {
			if len(given) == 0 {
				return "", errors.New("the names could not be read")
			}
			name := given[0]
			given = given[1:]
			return name, nil
		}
	}
	for name, c := range map[string]struct {
		next  func(context.Context) (string, error)
		asked []string
		fails string
	}{
		"the second is free":   {names("weather-2.csv", "weather-3.csv"), []string{"weather.csv", "weather-2.csv", "weather-3.csv"}, ""},
		"no name to be had":    {names(), []string{"weather.csv"}, "the names could not be read"},
		"it gives a taken one": {func(context.Context) (string, error) { return "weather.csv", nil }, slices.Repeat([]string{"weather.csv"}, maxNames), "already exists"},
	} {
		t.Run(name, func(t *testing.T) {
			s3, store := newMockS3(), &takenStore{mockStore: *newMockStore(), taken: map[string]bool{"weather.csv": true, "weather-2.csv": true}}
			in := newResourceInput()
			in.NextName = c.next
			res, err := CreateResource(t.Context(), Deps{Store: store, S3Client: s3, S3Bucket: "b", URIScheme: "mcp"}, createClaims(), in)
			assert.Equal(t, c.asked, store.asked)
			if c.fails != "" {
				require.ErrorContains(t, err, c.fails)
				assert.Empty(t, s3.objects)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "weather-3.csv", res.Filename)
			assert.Equal(t, "mcp://global/samples/weather-3.csv", res.URI)
			assert.Contains(t, s3.objects, res.S3Key)
		})
	}
}

// recordingVersions captures the revision a create records as version 1.
type recordingVersions struct {
	mockStore
	recorded []Revision
	err      error
}

func (r *recordingVersions) AddRevision(_ context.Context, rev Revision) (*Version, error) {
	r.recorded = append(r.recorded, rev)
	if r.err != nil {
		return nil, r.err
	}
	return &Version{ResourceID: rev.ResourceID, Version: len(r.recorded), S3Key: rev.S3Key}, nil
}

func (*recordingVersions) ListVersions(context.Context, string) ([]Version, error) { return nil, nil }

func (*recordingVersions) GetVersion(context.Context, string, int) (*Version, error) {
	return nil, errors.New("not found")
}

func (*recordingVersions) PruneVersions(context.Context, string, int) ([]Version, error) {
	return nil, nil
}

func TestCreateResourceStartsTheVersionTrailAtTheUpload(t *testing.T) {
	versions := &recordingVersions{mockStore: *newMockStore()}
	deps := Deps{
		Store: versions, Versions: versions, S3Client: newMockS3(), S3Bucket: "b", URIScheme: "mcp",
	}

	res, err := CreateResource(t.Context(), deps, createClaims(), newResourceInput())

	require.NoError(t, err)
	require.Len(t, versions.recorded, 1)
	assert.Equal(t, res.ID, versions.recorded[0].ResourceID)
	assert.Equal(t, res.S3Key, versions.recorded[0].S3Key)
	assert.Equal(t, "analyst@example.com", versions.recorded[0].UploaderEmail)
	assert.True(t, versions.recorded[0].Initial,
		"version 1 records the head the create wrote; moving it again owes a second tile and index pass (#2286)")
}

func TestCreateResourceSurvivesAnUnrecordableFirstVersion(t *testing.T) {
	versions := &recordingVersions{mockStore: *newMockStore(), err: errors.New("connection refused")}
	deps := Deps{
		Store: versions, Versions: versions, S3Client: newMockS3(), S3Bucket: "b", URIScheme: "mcp",
	}

	res, err := CreateResource(t.Context(), deps, createClaims(), newResourceInput())

	require.NoError(t, err, "the resource exists and is usable; a missing v1 row is a repairable gap, not a failure")
	assert.NotEmpty(t, res.ID)
}
