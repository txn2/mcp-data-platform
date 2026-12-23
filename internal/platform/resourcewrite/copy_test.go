package resourcewrite_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/indexpolicy"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcewrite"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// rangedBlobs is storage that can read part of an object.
type rangedBlobs struct {
	*memBlobs
	reads int
	short bool
	err   error
}

func (b *rangedBlobs) GetObjectRange(ctx context.Context, bucket, key string, offset, length int64) (body []byte, size int64, err error) {
	b.reads++
	if b.err != nil {
		return nil, 0, b.err
	}
	data, _, err := b.GetObject(ctx, bucket, key)
	if err != nil {
		return nil, 0, err
	}
	part := data[offset : offset+length]
	if b.short {
		part = part[:len(part)-1]
	}
	return part, int64(len(data)), nil
}

type moves struct {
	seen []resource.MoveEvent
	gone []string
}

func (m *moves) RecordMove(_ context.Context, ev resource.MoveEvent) { m.seen = append(m.seen, ev) }

func ranged(t *testing.T) (*fixture, *rangedBlobs, *moves) {
	t.Helper()
	f := &fixture{store: newMemStore(), blobs: newMemBlobs()}
	b, m := &rangedBlobs{memBlobs: f.blobs}, &moves{}
	f.writer = resourcewrite.New(resourcewrite.Deps{
		Store: f.store, Blobs: b, Bucket: testBucket, URIScheme: testScheme, Moves: m,
		Registered:   func(r *resource.Resource) { f.registered = append(f.registered, r) },
		Unregistered: func(uri string) { m.gone = append(m.gone, uri) },
	})
	return f, b, m
}

func contentOf(t *testing.T, f *fixture, res *resource.Resource) []byte {
	t.Helper()
	data, _, err := f.blobs.GetObject(context.Background(), testBucket, res.S3Key)
	require.NoError(t, err)
	return data
}

func to(scope, path, name string) toolkit.ResourceCopy {
	return toolkit.ResourceCopy{Scope: scope, Path: path, Filename: name}
}

func TestCopyFilesAnotherFileAndLeavesTheSource(t *testing.T) {
	ctx := context.Background()
	f, blobs, _ := ranged(t)
	in := newResource()
	big := bytes.Repeat([]byte("0123456789"), 2_000_000) // past two reads
	in.Content = bytes.NewReader(big)
	src, err := f.writer.Create(ctx, in, analyst())
	require.NoError(t, err)

	who := analyst()
	who.IsAdmin = true
	got, version, err := f.writer.Copy(ctx, src.ID, to("global", "photos", "Team Photo.CSV"), who)
	require.NoError(t, err)
	assert.Equal(t, 1, version)
	assert.NotEqual(t, src.ID, got.ID)
	assert.Equal(t, "mcp://global/photos/team-photo.csv", got.URI)
	assert.Equal(t, src.DisplayName, got.DisplayName)
	assert.Equal(t, big, contentOf(t, f, got))
	assert.Equal(t, 3, blobs.reads)
	vs, err := f.store.ListVersions(ctx, got.ID)
	require.NoError(t, err)
	require.Len(t, vs, 1)
	after, err := f.store.Get(ctx, src.ID)
	require.NoError(t, err)
	assert.Equal(t, src.URI, after.URI)

	_, _, err = f.writer.Copy(ctx, src.ID, to("global", "photos", "team-photo.csv"), who)
	require.ErrorIs(t, err, resourcewrite.ErrRefused)
	assert.Contains(t, err.Error(), "if_exists=replace")
	again := to("global", "photos", "team-photo.csv")
	again.Replace = true
	same, version, err := f.writer.Copy(ctx, src.ID, again, who)
	require.NoError(t, err)
	assert.Equal(t, got.ID, same.ID)
	assert.Equal(t, 2, version)

	self := to("", "datasets", "")
	self.Replace = true
	_, _, err = f.writer.Copy(ctx, src.ID, self, analyst())
	require.ErrorContains(t, err, "the file itself")
}

// A copy of a file no site shows yet is hidden until the same time, and one
// recorded onto a file already there leaves that file's times (#3253).
func TestCopyKeepsWhenSitesShowTheFile(t *testing.T) {
	ctx := context.Background()
	f, _, _ := ranged(t)
	from, until := "2027-03-01T08:00:00.123456Z", "2027-04-01T00:00:00Z"
	in := newResource()
	in.VisibleFrom, in.VisibleUntil = &from, &until
	src, err := f.writer.Create(ctx, in, analyst())
	require.NoError(t, err)

	got, _, err := f.writer.Copy(ctx, src.ID, to("", "photos", "copy.csv"), analyst())
	require.NoError(t, err)
	require.NotNil(t, got.VisibleFrom)
	assert.Equal(t, src.VisibleFrom, got.VisibleFrom)
	assert.Equal(t, src.VisibleUntil, got.VisibleUntil)

	cleared := ""
	shown, err := f.writer.Update(ctx, got.ID, resource.Update{VisibleFrom: &cleared, VisibleUntil: &cleared}, analyst())
	require.NoError(t, err)
	assert.Nil(t, shown.VisibleFrom)
	again := to("", "photos", "copy.csv")
	again.Replace = true
	shown, _, err = f.writer.Copy(ctx, src.ID, again, analyst())
	require.NoError(t, err)
	assert.Nil(t, shown.VisibleFrom)
}

func TestCopyIsCheckedBeforeAnythingIsWritten(t *testing.T) {
	ctx := context.Background()
	f, blobs, _ := ranged(t)
	src, err := f.writer.Create(ctx, newResource(), analyst())
	require.NoError(t, err)
	before := len(f.blobs.objects)

	_, _, err = f.writer.Copy(ctx, src.ID, to("global", "photos", ""), analyst())
	require.ErrorIs(t, err, resourcewrite.ErrRefused)
	other := resource.Claims{Sub: "user-2", Email: "other@example.com"}
	_, _, err = f.writer.Copy(ctx, src.ID, to("", "photos", ""), other)
	require.ErrorIs(t, err, resourcewrite.ErrNoSuchResource, "a source they cannot read")
	_, _, err = f.writer.Copy(ctx, src.ID, to("", "photos", "run.exe"), analyst())
	require.Error(t, err)
	assert.Zero(t, blobs.reads)

	blobs.short = true
	_, _, err = f.writer.Copy(ctx, src.ID, to("", "photos", ""), analyst())
	require.Error(t, err, "a file cut short is not copied")
	blobs.short, blobs.err = false, errors.New("storage down")
	_, _, err = f.writer.Copy(ctx, src.ID, to("", "photos", ""), analyst())
	require.Error(t, err)
	assert.Len(t, f.blobs.objects, before)

	f.store.getByURIErr = errors.New("db down")
	_, _, err = f.writer.Copy(ctx, src.ID, to("", "photos", ""), analyst())
	require.ErrorContains(t, err, "db down")
}

func TestCopyOnStorageThatReadsWholeObjects(t *testing.T) {
	f := newFixture(t)
	f.writer = resourcewrite.New(resourcewrite.Deps{
		Store: f.store, Blobs: struct{ resource.S3Client }{f.blobs}, Bucket: testBucket, URIScheme: testScheme,
	})
	src, err := f.writer.Create(context.Background(), newResource(), analyst())
	require.NoError(t, err)
	labeled := to("", "photos", "")
	labeled.DisplayName, labeled.Tags = "Copy", []string{"x"}
	got, _, err := f.writer.Copy(context.Background(), src.ID, labeled, analyst())
	require.NoError(t, err)
	assert.Equal(t, "Copy", got.DisplayName)
	assert.Equal(t, []string{"x"}, got.Tags)
	assert.Equal(t, contentOf(t, f, src), contentOf(t, f, got))
	clear(f.blobs.objects)
	_, _, err = f.writer.Copy(context.Background(), src.ID, to("", "other", ""), analyst())
	require.ErrorContains(t, err, "could not read the file")
}

func TestMove(t *testing.T) {
	ctx := context.Background()
	f, _, m := ranged(t)
	gone := &m.gone
	src, err := f.writer.Create(ctx, newResource(), analyst())
	require.NoError(t, err)

	_, err = f.writer.Move(ctx, src.ID, toolkit.ResourceAddress{Scope: "global"}, analyst())
	require.ErrorIs(t, err, resourcewrite.ErrRefused)
	_, err = f.writer.Move(ctx, src.ID, toolkit.ResourceAddress{Path: "../x"}, analyst())
	require.Error(t, err)
	_, err = f.writer.Move(ctx, src.ID, toolkit.ResourceAddress{Path: "x"}, resource.Claims{Sub: "user-2"})
	require.ErrorIs(t, err, resourcewrite.ErrNoSuchResource)

	got, err := f.writer.Move(ctx, src.ID, toolkit.ResourceAddress{Path: "archive"}, analyst())
	require.NoError(t, err)
	assert.Equal(t, src.ID, got.ID)
	assert.Equal(t, "mcp://user/user-1/archive/weather.csv", got.URI)
	assert.Equal(t, []string{src.URI}, *gone)
	require.Len(t, m.seen, 1)
	assert.Equal(t, src.URI, m.seen[0].FromURI)

	still, err := f.writer.Move(ctx, src.ID, toolkit.ResourceAddress{Path: "archive"}, analyst())
	require.NoError(t, err)
	assert.Equal(t, got.URI, still.URI)
	assert.Len(t, m.seen, 1, "where it already is")

	who := analyst()
	who.IsAdmin = true
	got, err = f.writer.Move(ctx, src.ID, toolkit.ResourceAddress{Scope: "global"}, who)
	require.NoError(t, err)
	assert.Equal(t, "mcp://global/archive/weather.csv", got.URI)
	_, err = f.writer.Move(ctx, src.ID, toolkit.ResourceAddress{Path: "x"}, resource.Claims{Sub: "user-3"})
	require.ErrorIs(t, err, resourcewrite.ErrRefused, "reading it is not moving it")
}

// A copy keeps its source's index policy and whether a writer chose it, under
// the rules at the new address; a named index wins, and a copy onto a file
// leaves that file's policy (#3192).
func TestCopyKeepsTheIndexPolicy(t *testing.T) {
	ctx := context.Background()
	rules, err := indexpolicy.NewResolver(indexpolicy.Config{Rules: []indexpolicy.Rule{
		{Path: "byrule/**", Index: "none"}, {Path: "capped/**", Max: "metadata"},
	}})
	require.NoError(t, err)
	f := newFixtureWith(t, rules)
	file := func(path, name, index string) *resource.Resource {
		in := newResource()
		in.Path, in.Filename, in.MIMEType, in.Index = path, name, "text/plain", index
		res, err := f.writer.Create(ctx, in, analyst())
		require.NoError(t, err)
		return res
	}
	none, metadata, full := file("in", "none.txt", "none"), file("in", "meta.txt", "metadata"), file("in", "full.txt", "full")
	ruled := file("byrule/daily", "ruled.txt", "")
	require.Equal(t, "none", ruled.IndexPolicy)
	for name, c := range map[string]struct {
		src          *resource.Resource
		path, asked  string
		want         string
		wantExplicit bool
	}{
		"none":            {none, "a", "", "none", true},
		"metadata":        {metadata, "a", "", "metadata", true},
		"named":           {none, "b", "full", "full", true},
		"capped":          {full, "capped/x", "", "metadata", true},
		"a rule's choice": {ruled, "a", "", "none", false},
		"a rule's, named": {ruled, "b", "full", "full", true},
	} {
		where := to("", c.path, "")
		where.Index = c.asked
		got, _, err := f.writer.Copy(ctx, c.src.ID, where, analyst())
		require.NoError(t, err, name)
		assert.Equal(t, c.want, got.IndexPolicy, name)
		assert.Equal(t, c.wantExplicit, got.IndexPolicyExplicit, name)
	}
	onto := to("", "in", "meta.txt")
	onto.Replace = true
	got, version, err := f.writer.Copy(ctx, none.ID, onto, analyst())
	require.NoError(t, err)
	assert.Equal(t, 2, version)
	assert.Equal(t, "metadata", got.IndexPolicy, "a replaced file keeps its own")
}

// Every method that takes an id takes the file's address, and acts on the
// file it finds (#3196).
func TestTheWriterTakesAnAddress(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	src, err := f.writer.Create(ctx, newResource(), analyst())
	require.NoError(t, err)
	got, err := f.writer.Get(ctx, src.URI, analyst())
	require.NoError(t, err)
	assert.Equal(t, src.ID, got.ID)
	name := "Renamed"
	updated, err := f.writer.Update(ctx, src.URI, resource.Update{DisplayName: &name}, analyst())
	require.NoError(t, err)
	assert.Equal(t, src.ID, updated.ID)
	moved, err := f.writer.Move(ctx, src.URI, to("", "elsewhere", "").ResourceAddress, analyst())
	require.NoError(t, err)
	assert.Equal(t, src.ID, moved.ID)
	_, _, err = f.writer.Copy(ctx, moved.URI, to("", "photos", ""), analyst())
	require.NoError(t, err)
}
