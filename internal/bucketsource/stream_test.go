package bucketsource

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	s3client "github.com/txn2/mcp-s3/pkg/client"
)

// etagClient answers each range with the etag its turn names.
type etagClient struct {
	*fakeClient
	etags []string
}

func (c *etagClient) GetObjectRange(ctx context.Context, bucket, key string, offset, length int64) (*s3client.ObjectContent, error) {
	if offset > 0 && offset >= int64(len(c.bodies[key])) {
		return nil, s3client.ErrRangeNotSatisfiable
	}
	got, err := c.fakeClient.GetObjectRange(ctx, bucket, key, offset, length)
	if err == nil && len(c.etags) > 0 {
		got.ETag = c.etags[min(len(c.lengths), len(c.etags))-1]
	}
	return got, err
}

func streamed(body string, lim Limits, etags ...string) *Bucket {
	return &Bucket{client: &etagClient{fakeClient: &fakeClient{bodies: map[string]string{"k": body}}, etags: etags}, lim: lim}
}

// TestStream_ReadsARangeAtATime (#3572): an object of several ranges is read
// whole, one range held at a time, and one that ends on a range's edge ends
// there; an empty object is empty.
func TestStream_ReadsARangeAtATime(t *testing.T) {
	for _, size := range []int64{0, 10, streamChunk, 2*streamChunk + 7} {
		body := strings.Repeat("x", int(size))
		b := streamed(body, Limits{})
		s, err := b.Stream(context.Background(), Object{Key: "k"})
		require.NoError(t, err)
		got, err := io.ReadAll(s)
		require.NoError(t, err)
		assert.Len(t, got, int(size))
		require.NoError(t, s.Err())
		if size > 0 {
			assert.Equal(t, "text/html", s.ContentType)
		}
	}
}

// TestStream_Refusals: an object past a limit, one replaced between two
// ranges and a store failure each end the stream with the source's words.
func TestStream_Refusals(t *testing.T) {
	big := strings.Repeat("x", int(streamChunk)+10)
	for name, tc := range map[string]struct {
		b    *Bucket
		want string
	}{
		"past the object limit": {streamed(big, Limits{MaxObjectBytes: streamChunk + 1, ObjectBytesKey: "the setting"}), "the setting allows"},
		"past the total":        {streamed(big, Limits{MaxTotalBytes: streamChunk + 1, TotalBytesKey: "the total"}), "the total allows"},
		"replaced":              {streamed(big, Limits{}, "a", "b"), "was replaced while it was read"},
	} {
		s, err := tc.b.Stream(context.Background(), Object{Key: "k"})
		require.NoError(t, err, name)
		_, err = io.ReadAll(s)
		require.ErrorIs(t, err, ErrRefused, name)
		assert.Contains(t, s.Err().Error(), tc.want, name)
	}
	_, err := streamed("0123456789", Limits{MaxObjectBytes: 5}).Stream(context.Background(), Object{Key: "k"})
	require.ErrorIs(t, err, ErrRefused, "a first range past the limit")
	_, err = (&Bucket{client: &fakeClient{getErr: codedError{}}}).Stream(context.Background(), Object{Key: "k"})
	require.ErrorIs(t, err, ErrRefused)
	assert.NotContains(t, err.Error(), "secret")
}
