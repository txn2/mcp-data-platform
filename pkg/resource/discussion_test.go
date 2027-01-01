package resource

import (
	"bytes"
	"context"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCanChange (#3595): a file somebody attached to a discussion is theirs to
// change and delete while they are on the team, whatever their role, and no
// other file of the project is. The files of a topic are in the folder itself
// (#3597).
func TestCanChange(t *testing.T) {
	InstallProjectFolderRule(func(address string, _ []string) (read, write []string) {
		switch address {
		case "member@example.com":
			return []string{"p1"}, []string{"p1"}
		case "viewer@example.com":
			return []string{"p1"}, nil
		}
		return nil, nil
	})
	t.Cleanup(func() { InstallProjectFolderRule(nil) })
	claims := func(email string) Claims { return Claims{Sub: email, Email: email} }
	file := func(path, by string) *Resource {
		return &Resource{Scope: ScopeProject, ScopeID: "p1", Path: path, UploaderSub: by, UploaderEmail: by}
	}
	viewer, left := "viewer@example.com", "left@example.com"
	for name, c := range map[string]struct {
		who  string
		file *Resource
		want bool
	}{
		"a Viewer's own":                  {viewer, file("discussions/ops-42", viewer), true},
		"another person's":                {viewer, file("discussions/ops-42", "x@example.com"), false},
		"their own elsewhere":             {viewer, file("contracts", viewer), false},
		"a folder that starts as it does": {viewer, file("discussions-old/x", viewer), false},
		"their own in a topic":            {viewer, file("discussions", viewer), true},
		"another person's in a topic":     {viewer, file("discussions", "x@example.com"), false},
		"a topic of a team they left":     {left, file("discussions", left), false},
		"a person who left":               {left, file("discussions/ops-42", left), false},
		"a Member, any file":              {"member@example.com", file("discussions/ops-42", viewer), true},
	} {
		assert.Equal(t, c.want, claims(c.who).CanChange(c.file), name)
		assert.Equal(t, c.want, CanEditResource(claims(c.who), c.file), name)
	}
	assert.False(t, CanModifyResource(claims(viewer), file("discussions/ops-42", viewer)), "it is not theirs to move or to give access to")
}

type turnedAwayError struct{}

func (turnedAwayError) Error() string                     { return "no such item" }
func (turnedAwayError) Refused() (status int, msg string) { return http.StatusNotFound, "no such item" }

func discussionUpload(t *testing.T, fields ...string) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	require.NoError(t, w.WriteField("discussion", "kp1"))
	for i := 0; i < len(fields); i += 2 {
		require.NoError(t, w.WriteField(fields[i], fields[i+1]))
	}
	writeFilePart(t, w, "Plan A.txt", "text/plain", []byte("the plan"))
	require.NoError(t, w.Close())
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/resources", &buf)
	r.Header.Set("Content-Type", w.FormDataContentType())
	return r
}

// TestUploadIntoADiscussion (#3595): the discussion says where the file goes
// and admits it, and one that is refused leaves nothing in storage.
func TestUploadIntoADiscussion(t *testing.T) {
	viewer := func(*http.Request) (*Claims, error) { return &Claims{Sub: "v", Email: "viewer@example.com"}, nil }
	placed := func(admit func(context.Context, *Resource) error) func(context.Context, *Claims, string, string) (*NewResource, error) {
		return func(_ context.Context, _ *Claims, page, name string) (*NewResource, error) {
			return &NewResource{Scope: ScopeProject, ScopeID: "p1", Path: "discussions/" + page, Filename: "2-" + name, Description: "Attached", Admit: admit}, nil
		}
	}
	for name, c := range map[string]struct {
		place  func(context.Context, *Claims, string, string) (*NewResource, error)
		fields []string
		want   int
	}{
		"kept":               {placed(nil), nil, http.StatusCreated},
		"described":          {placed(nil), []string{"description", "Mine", "display_name", "The plan"}, http.StatusCreated},
		"no discussions":     {nil, nil, http.StatusServiceUnavailable},
		"a folder of theirs": {placed(nil), []string{"path", "contracts"}, http.StatusBadRequest},
		"not theirs to see":  {func(context.Context, *Claims, string, string) (*NewResource, error) { return nil, turnedAwayError{} }, nil, http.StatusNotFound},
		"not placed":         {func(context.Context, *Claims, string, string) (*NewResource, error) { return nil, errors.New("boom") }, nil, http.StatusInternalServerError},
		"not admitted":       {placed(func(context.Context, *Resource) error { return turnedAwayError{} }), nil, http.StatusNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			store, s3 := newMockStore(), &mockS3{objects: map[string][]byte{}}
			h := newTestHandler(store, s3, viewer)
			h.deps.Discussion = c.place
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, discussionUpload(t, c.fields...))
			require.Equal(t, c.want, rec.Code, rec.Body)
			assert.NotContains(t, rec.Body.String(), "boom")
			if c.want != http.StatusCreated {
				assert.Empty(t, s3.objects)
				assert.Empty(t, store.resources)
				return
			}
			require.Len(t, store.resources, 1)
			for _, r := range store.resources {
				assert.Equal(t, "discussions/kp1", r.Path)
				assert.Equal(t, ScopeProject, r.Scope)
				if c.fields == nil {
					assert.Equal(t, "Attached", r.Description)
					assert.Equal(t, "Plan A.txt", r.DisplayName)
				} else {
					assert.Equal(t, "Mine", r.Description)
					assert.Equal(t, "The plan", r.DisplayName)
				}
			}
		})
	}
}
