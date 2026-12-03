package portaldomain

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type versionsFake map[int]*AssetVersion

func (f versionsFake) GetByVersion(_ context.Context, _ string, v int) (*AssetVersion, error) {
	if v == 99 {
		return nil, errors.New("boom")
	}
	return f[v], nil
}

func TestServed(t *testing.T) {
	ctx := context.Background()
	versions := versionsFake{1: {Version: 1, S3Key: "k1", S3Bucket: "old", ContentType: "text/html", SizeBytes: 3}}
	newest := &Asset{ID: "a", S3Key: "k2", S3Bucket: "b", ContentType: "text/markdown", SizeBytes: 9, CurrentVersion: 2}

	got, err := Served(ctx, versions, newest)
	require.NoError(t, err)
	assert.Same(t, newest, got, "an asset in no released application is served as it is")
	assert.Equal(t, 2, newest.ServedVersion())

	held := *newest
	held.ReleasedVersion = 1
	assert.Equal(t, 1, held.ServedVersion())
	got, err = Served(ctx, versions, &held)
	require.NoError(t, err)
	assert.Equal(t, "k1", got.S3Key)
	assert.Equal(t, "old", got.S3Bucket)
	assert.Equal(t, "text/html", got.ContentType)
	assert.Equal(t, int64(3), got.SizeBytes)
	assert.Equal(t, 1, got.CurrentVersion)
	assert.Equal(t, "k2", held.S3Key, "the asset read is not changed in place")

	same := *newest
	same.ReleasedVersion = 2
	got, err = Served(ctx, versions, &same)
	require.NoError(t, err)
	assert.Same(t, &same, got)

	for name, v := range map[string]int{"missing": 7, "unreadable": 99} {
		bad := *newest
		bad.ReleasedVersion = v
		_, err = Served(ctx, versions, &bad)
		assert.Error(t, err, name)
	}
	_, err = Served(ctx, nil, &held)
	require.Error(t, err, "a held version with no store to read it is never answered with the newest")
	got, err = Served(ctx, versions, nil)
	require.NoError(t, err)
	assert.Nil(t, got)
}

// TestShowAt: a reader of a published version is shown its record (number,
// type, size, object, when it was written) and only the captures up to it;
// the newest version changes nothing, and one that cannot be read is an
// error (#2510).
func TestShowAt(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	versions := versionsFake{3: {Version: 3, S3Key: "k3", ContentType: "text/csv", SizeBytes: 30, CreatedAt: at}}
	a := &Asset{
		ID: "a", S3Key: "k5", S3Bucket: "b", ContentType: "text/html", SizeBytes: 50, CurrentVersion: 5, PublishedVersion: 3,
		UpdatedAt: at.Add(time.Hour), Provenance: Provenance{Captures: []ProvenanceCapture{{Version: 2}, {Version: 3}, {}, {Version: 5}}},
	}
	require.NoError(t, ShowAt(ctx, versions, a, 5))
	assert.Equal(t, "k5", a.S3Key, "the newest changes nothing")
	require.NoError(t, ShowAt(ctx, versions, a, 3))
	assert.Equal(t, 3, a.CurrentVersion)
	assert.Zero(t, a.PublishedVersion, "a reader is not told the version is pinned")
	assert.Equal(t, "k3", a.S3Key)
	assert.Equal(t, "b", a.S3Bucket, "a version with no bucket keeps the asset's")
	assert.Equal(t, "text/csv", a.ContentType)
	assert.Equal(t, int64(30), a.SizeBytes)
	assert.Equal(t, at, a.UpdatedAt)
	assert.Equal(t, []ProvenanceCapture{{Version: 2}, {Version: 3}, {}}, a.Provenance.Captures)

	b := &Asset{ID: "b", CurrentVersion: 5}
	require.Error(t, ShowAt(ctx, versions, b, 4), "missing")
	require.Error(t, ShowAt(ctx, versions, b, 99), "unreadable")
	require.Error(t, ShowAt(ctx, nil, b, 3), "no store")
	assert.Equal(t, 5, b.CurrentVersion)
}
