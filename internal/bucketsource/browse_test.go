package bucketsource

import (
	"context"
	"testing"

	s3client "github.com/txn2/mcp-s3/pkg/client"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// browsing is a deployment with three connections.
type browsing struct {
	fakeClients
	asked []string
	err   error
}

func (*browsing) Connections() []Connection {
	return []Connection{{Name: "web"}, {Name: "finance"}, {Name: "assets", Description: "Pictures"}}
}

func (b *browsing) Buckets(_ context.Context, connection string) ([]string, error) {
	b.asked = append(b.asked, connection)
	return []string{"two", "one"}, b.err
}

// folderClient answers one level of folders.
type folderClient struct {
	fakeClient
	prefix, delimiter string
	err               error
}

func newFolderClient() *folderClient {
	f := &folderClient{}
	f.folders = func(prefix, delimiter string) (*s3client.ListObjectsOutput, error) {
		f.prefix, f.delimiter = prefix, delimiter
		return &s3client.ListObjectsOutput{CommonPrefixes: []string{"exports/site/", "exports/shop/"}, IsTruncated: true}, f.err
	}
	return f
}

type folderClients struct{ client Client }

func (f folderClients) ReadClient(string, string) (Client, error) { return f.client, nil }

func TestBrowse_HoldsOnlyWhatTheCallerMayRead(t *testing.T) {
	b := &browsing{}
	a := &Access{Clients: b, Allowed: func(persona, connection string) bool { return persona == "web" && connection != "finance" }}
	ctx := withPersona("web")
	assert.Equal(t, []Connection{{Name: "assets", Description: "Pictures"}, {Name: "web"}}, a.Connections(ctx))
	assert.Empty(t, a.Connections(context.Background()), "a caller with no persona")

	names, err := a.Buckets(ctx, "web")
	require.NoError(t, err)
	assert.Equal(t, []string{"one", "two"}, names)
	_, err = a.Buckets(ctx, "finance")
	require.ErrorIs(t, err, ErrRefused)
	assert.Equal(t, []string{"web"}, b.asked, "a connection that is not theirs is not asked")

	b.err = codedError{}
	_, err = a.Buckets(ctx, "web")
	require.ErrorIs(t, err, ErrRefused)
	assert.Contains(t, err.Error(), "AccessDenied")
	assert.NotContains(t, err.Error(), "minio.internal")

	_, err = (&Access{Clients: &fakeClients{}}).Buckets(ctx, "web")
	require.ErrorIs(t, err, ErrRefused)
	assert.Empty(t, (*Access)(nil).Connections(ctx))
}

func TestFolders_AreOneLevelUnderThePrefix(t *testing.T) {
	client := newFolderClient()
	a := &Access{Clients: folderClients{client}, Allowed: func(persona, _ string) bool { return persona == "web" }}
	src := Source{Connection: "web", Bucket: "b", Prefix: "exports"}
	got, err := a.Folders(withPersona("web"), src, "s")
	require.NoError(t, err)
	assert.Equal(t, &Folders{Items: []string{"exports/site/", "exports/shop/"}, More: true}, got)
	assert.Equal(t, "exports/s", client.prefix)
	assert.Equal(t, "/", client.delimiter)

	_, err = a.Folders(withPersona("other"), src, "")
	require.ErrorIs(t, err, ErrRefused)
	_, err = a.Folders(withPersona("web"), src, "../x")
	require.ErrorIs(t, err, ErrRefused)
	client.err = codedError{}
	_, err = a.Folders(withPersona("web"), src, "")
	require.ErrorIs(t, err, ErrRefused)
	assert.NotContains(t, err.Error(), "secret")
}

func TestBrowse_NoToolkits(t *testing.T) {
	a := FromToolkits(nil, nil)
	assert.Empty(t, a.Connections(context.Background()))
	_, err := a.Buckets(context.Background(), "c")
	require.ErrorIs(t, err, ErrRefused)
}
