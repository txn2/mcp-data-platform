package resourcescan

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// readAll is a scanner that reads each file and refuses one that says virus.
type readAll struct{ read []string }

func (s *readAll) AdmitFile(ctx context.Context, _ string, f filescan.File) error {
	body, err := f.Part(ctx, 0, f.Size)
	if err != nil {
		return err
	}
	s.read = append(s.read, string(body))
	if strings.Contains(string(body), "virus") {
		return &filescan.RefusedError{Verdict: filescan.VerdictInfected, Signature: "Test"}
	}
	return nil
}

// rangedBlobs is storage that reads part of an object.
type rangedBlobs struct{ *memoryBlobs }

func (r rangedBlobs) GetObjectRange(ctx context.Context, bucket, key string, offset, length int64) (part []byte, size int64, err error) {
	body, _, err := r.GetObject(ctx, bucket, key)
	if err != nil {
		return nil, 0, err
	}
	return body[offset : offset+length], int64(len(body)), nil
}

// memoryBlobs is storage in memory.
type memoryBlobs struct {
	resource.S3Client
	held map[string]string
}

func (m *memoryBlobs) GetObject(_ context.Context, _, key string) (body []byte, contentType string, err error) {
	said, ok := m.held[key]
	if !ok {
		return nil, "", errors.New("no such object")
	}
	return []byte(said), "", nil
}

// #3595: each version of a file in a project's discussions is scanned, whether
// or not storage reads a part at a time, and a file anywhere else is not.
func TestDiscussion(t *testing.T) {
	blobs := &memoryBlobs{held: map[string]string{"clean": "clean", "bad": "virus"}}
	file := func(key, path string, scope resource.Scope) *resource.Resource {
		return &resource.Resource{Scope: scope, Path: path, Filename: "a.txt", S3Key: key, SizeBytes: 5}
	}
	for name, store := range map[string]resource.S3Client{"whole": blobs, "by parts": rangedBlobs{blobs}} {
		t.Run(name, func(t *testing.T) {
			scanner := &readAll{}
			scan := Discussion(scanner, store, "b")
			require.NoError(t, scan(t.Context(), file("clean", "discussions/ops-1", resource.ScopeProject)))
			var unclean *UncleanError
			require.ErrorAs(t, scan(t.Context(), file("bad", "discussions/ops-1", resource.ScopeProject)), &unclean)
			status, msg := unclean.Refused()
			assert.Equal(t, http.StatusUnprocessableEntity, status)
			assert.Equal(t, "the file is infected: Test", msg)
			require.Error(t, scan(t.Context(), file("none", "discussions/ops-1", resource.ScopeProject)))
			assert.Equal(t, []string{"clean", "virus"}, scanner.read)

			require.NoError(t, scan(t.Context(), file("bad", "plans", resource.ScopeProject)))
			require.NoError(t, scan(t.Context(), file("bad", "discussions/ops-1", resource.ScopeUser)))
			require.NoError(t, scan(t.Context(), file("bad", "plans", resource.ScopeGlobal)))
			assert.Len(t, scanner.read, 2)
			require.ErrorAs(t, scan(t.Context(), file("bad", "chat", resource.ScopeGlobal)), &unclean, "a file sent in General")
		})
	}
	assert.Nil(t, Discussion(nil, blobs, "b"))
	assert.Nil(t, Discussion(&readAll{}, nil, "b"))

	short := file("clean", "discussions/ops-1", resource.ScopeProject)
	short.SizeBytes = 99
	require.ErrorIs(t, Discussion(&readAll{}, blobs, "b")(t.Context(), short), filescan.ErrChanged)
}
