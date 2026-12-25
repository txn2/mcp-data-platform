package webhookwire

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epcollect"
	"github.com/txn2/mcp-data-platform/internal/webhook/whimap"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

var inbox = whsource.Source{Name: "inbox", Config: whsource.Config{Input: whsource.InputIMAP, Persona: "analyst"}}

func TestPutFile_CreatesThenReplaces(t *testing.T) {
	h, w := newWindowResources(fakeByURI{err: sql.ErrNoRows})
	uri, id, err := h.PutFile(ctx, inbox, whimap.File{Folder: "webhooks/inbox/attachments/2026-10-21/inbox-7-3", Name: "minutes.pdf", ContentType: "application/pdf", Data: []byte("%PDF")})
	require.NoError(t, err)
	assert.Equal(t, "new", id)
	assert.Empty(t, uri, "the fake writer stamps no address")
	require.Len(t, w.created, 1)
	got := w.created[0]
	assert.Equal(t, resource.ScopePersona, got.Scope)
	assert.Equal(t, "analyst", got.ScopeID, "an attachment lands in the source persona's library")
	assert.Equal(t, "webhooks/inbox/attachments/2026-10-21/inbox-7-3", got.Path)
	assert.Equal(t, []string{"webhook", "mail", "inbox"}, got.Tags)
	assert.Equal(t, "minutes.pdf", got.DisplayName)

	h.byURI = fakeByURI{found: &resource.Resource{ID: "new"}}
	_, id, err = h.PutFile(ctx, inbox, whimap.File{Folder: "webhooks/inbox/attachments/2026-10-21/inbox-7-3", Name: "minutes.pdf", ContentType: "application/pdf", Data: []byte("%PDF-2")})
	require.NoError(t, err)
	assert.Equal(t, "new", id)
	assert.Equal(t, []string{"new"}, w.replaced, "the same message read again is a new version, not a second file")
}

// TestPutFile_KeepsTheNameItArrivedWith (#3119): an attachment filed under its
// name made safe keeps the name it arrived with as its given name and title;
// one that arrived with none is titled by the name it is filed under.
func TestPutFile_KeepsTheNameItArrivedWith(t *testing.T) {
	h, w := newWindowResources(fakeByURI{err: sql.ErrNoRows})
	_, _, err := h.PutFile(ctx, inbox, whimap.File{Folder: "f", Name: "top-10-on-fb.png", Given: "Top 10% on FB.png", ContentType: "image/png", Data: []byte("p")})
	require.NoError(t, err)
	_, _, err = h.PutFile(ctx, inbox, whimap.File{Folder: "f", Name: "attachment", Given: " ", ContentType: "text/plain", Data: []byte("t")})
	require.NoError(t, err)
	require.Len(t, w.created, 2)
	assert.Equal(t, "top-10-on-fb.png", w.created[0].Filename)
	assert.Equal(t, "Top 10% on FB.png", w.created[0].OriginalFilename)
	assert.Equal(t, "Top-10-on-FB.png", w.created[0].GivenName(), "#3026: the given name recorded is the address's spelling")
	assert.Equal(t, "Top 10% on FB.png", w.created[0].DisplayName)
	assert.Equal(t, "attachment", w.created[1].DisplayName)
}

// TestPutFile_TheSameBytesWriteNothing: reading a message again saves no
// second copy of an attachment, as a resource or as a version (#3038).
func TestPutFile_TheSameBytesWriteNothing(t *testing.T) {
	held := &resource.Resource{ID: "kept", URI: "mcp://persona/analyst/f/a.txt", S3Key: "k", SizeBytes: 4}
	h, w := newWindowResources(fakeByURI{found: held})
	w.rows["kept"] = held
	var readErr error
	h.content = func(_ context.Context, res *resource.Resource) ([]byte, error) {
		assert.Equal(t, "k", res.S3Key)
		return []byte("same"), readErr
	}
	put := func(data string) string {
		uri, id, err := h.PutFile(ctx, inbox, whimap.File{Folder: "f", Name: "a.txt", ContentType: "text/plain", Data: []byte(data)})
		require.NoError(t, err)
		assert.Equal(t, "kept", id)
		return uri
	}
	assert.Equal(t, held.URI, put("same"))
	assert.Empty(t, w.revised)
	put("diff")
	assert.Len(t, w.revised, 1, "other bytes of the same length are a new version")
	put("longer")
	assert.Len(t, w.revised, 2)
	readErr = errBoom
	put("same")
	assert.Len(t, w.revised, 3, "a stored file that cannot be read is written again")
}

func TestPutFile_Refusals(t *testing.T) {
	h, w := newWindowResources(fakeByURI{err: errBoom})
	_, _, err := h.PutFile(ctx, inbox, whimap.File{Folder: "f", Name: "a.txt", ContentType: "text/plain", Data: nil})
	require.ErrorIs(t, err, errBoom)

	h.byURI = fakeByURI{err: sql.ErrNoRows}
	w.err["create"] = errBoom
	_, _, err = h.PutFile(ctx, inbox, whimap.File{Folder: "f", Name: "a.txt", ContentType: "text/plain", Data: nil})
	require.ErrorIs(t, err, errBoom)

	h.byURI = fakeByURI{found: &resource.Resource{ID: "gone"}}
	_, _, err = h.PutFile(ctx, inbox, whimap.File{Folder: "f", Name: "a.txt", ContentType: "text/plain", Data: nil})
	require.Error(t, err, "a replace of a resource that vanished is reported")
}

func TestDeleteAttachments_RemovesTheFolder(t *testing.T) {
	h, w := newWindowResources(fakeByURI{})
	for i := range attachmentsPage + 5 {
		id := fmt.Sprintf("a%03d", i)
		w.rows[id] = &resource.Resource{ID: id}
	}
	var asked []resource.Filter
	h.byURI = fakeByURI{list: func(f resource.Filter) ([]resource.Resource, error) {
		asked = append(asked, f)
		ids := make([]string, 0, len(w.rows))
		for id := range w.rows {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		page := ids[:min(f.Limit, len(ids))]
		out := make([]resource.Resource, 0, len(page))
		for _, id := range page {
			out = append(out, *w.rows[id])
		}
		return out, nil
	}}
	require.NoError(t, h.DeleteAttachments(ctx, inbox))
	assert.Empty(t, w.rows)
	require.Len(t, asked, 2, "a full page is followed by another listing")
	assert.Equal(t, "webhooks/inbox/attachments", asked[0].Path)
	assert.Equal(t, []resource.ScopeFilter{{Scope: resource.ScopePersona, ScopeID: "analyst"}}, asked[0].Scopes)
	assert.Equal(t, []string{"webhooks/inbox/attachments"}, w.deletedFolders, "#2836: the emptied folders go with the files")
}

// TestAttachmentLibrary is the repair's view of a source's library (#2836):
// every file under the attachments folder, paged, and folder moves and deletes
// in the source's library under the platform's authority.
func TestAttachmentLibrary(t *testing.T) {
	h, w := newWindowResources(fakeByURI{})
	all := make([]resource.Resource, attachmentsPage+3)
	for i := range all {
		all[i] = resource.Resource{ID: fmt.Sprintf("r%03d", i), Path: "webhooks/inbox/attachments/2026-11-04/inbox-7-3", Filename: "a.pdf", SizeBytes: int64(i)}
	}
	var asked []resource.Filter
	h.byURI = fakeByURI{list: func(f resource.Filter) ([]resource.Resource, error) {
		asked = append(asked, f)
		return all[f.Offset:min(f.Offset+f.Limit, len(all))], nil
	}}
	files, err := h.ListAttachments(ctx, inbox)
	require.NoError(t, err)
	require.Len(t, files, len(all))
	assert.Equal(t, whimap.StoredFile{ID: "r002", Folder: "webhooks/inbox/attachments/2026-11-04/inbox-7-3", Name: "a.pdf", Size: 2}, files[2])
	require.Len(t, asked, 2)
	assert.Equal(t, attachmentsPage, asked[1].Offset)
	assert.Equal(t, resource.SortUpdatedAsc, asked[0].Sort, "a stable order, so the pages neither skip nor repeat")

	require.NoError(t, h.MoveFolder(ctx, inbox, "a/old", "a/new"))
	assert.Equal(t, []resource.FolderRename{{Library: resource.ScopeFilter{Scope: resource.ScopePersona, ScopeID: "analyst"}, From: "a/old", To: "a/new"}}, w.moves)

	// A copy's addresses go to the file that stays before it is deleted
	// (#2842); with nothing to hand them to, nothing is deleted.
	w.rows["x"] = &resource.Resource{ID: "x"}
	require.Error(t, h.RemoveCopy(ctx, inbox, "x", "k"), "no handover wired")
	var handed [][2]string
	h.handOver = func(_ context.Context, from, to string) error {
		handed = append(handed, [2]string{from, to})
		return nil
	}
	require.Error(t, h.RemoveCopy(ctx, inbox, "x", ""), "no file to hand the addresses to")
	assert.Contains(t, w.rows, "x")
	require.NoError(t, h.RemoveCopy(ctx, inbox, "x", "k"))
	assert.Equal(t, [][2]string{{"x", "k"}}, handed)
	assert.NotContains(t, w.rows, "x")
	w.rows["y"] = &resource.Resource{ID: "y"}
	h.handOver = func(context.Context, string, string) error { return errBoom }
	require.ErrorIs(t, h.RemoveCopy(ctx, inbox, "y", "k"), errBoom)
	assert.Contains(t, w.rows, "y", "a failed handover deletes nothing")

	require.NoError(t, h.DeleteSourceFolder(ctx, inbox))
	assert.Contains(t, w.deletedFolders, "webhooks/inbox")
	w.err["delete_folder"] = fmt.Errorf("deleting folder: %w", resource.ErrFolderNotEmpty)
	require.NoError(t, h.DeleteSourceFolder(ctx, inbox), "a folder still holding someone's own file is left")
	w.err["delete_folder"] = fmt.Errorf("deleting folder: %w", resource.ErrFolderEmpty)
	require.NoError(t, h.DeleteFolder(ctx, inbox, "never/stored"), "a folder that was never stored is not an error")
	w.err["delete_folder"] = errBoom
	require.ErrorIs(t, h.DeleteSourceFolder(ctx, inbox), errBoom)
	w.err["move"] = errBoom
	require.ErrorIs(t, h.MoveFolder(ctx, inbox, "a", "b"), errBoom)
	h.byURI = fakeByURI{list: func(resource.Filter) ([]resource.Resource, error) { return nil, errBoom }}
	_, err = h.ListAttachments(ctx, inbox)
	require.ErrorIs(t, err, errBoom)
}

func TestDeleteAttachments_Refusals(t *testing.T) {
	h, w := newWindowResources(fakeByURI{list: func(resource.Filter) ([]resource.Resource, error) { return nil, errBoom }})
	require.ErrorIs(t, h.DeleteAttachments(ctx, inbox), errBoom)

	w.rows["a"] = &resource.Resource{ID: "a"}
	h.byURI = fakeByURI{list: func(resource.Filter) ([]resource.Resource, error) { return []resource.Resource{{ID: "a"}}, nil }}
	w.err["delete"] = errBoom
	require.ErrorIs(t, h.DeleteAttachments(ctx, inbox), errBoom)

	delete(w.err, "delete")
	stuck := make([]resource.Resource, attachmentsPage)
	for i := range stuck {
		stuck[i] = resource.Resource{ID: fmt.Sprintf("s%03d", i)}
	}
	h.byURI = fakeByURI{list: func(resource.Filter) ([]resource.Resource, error) { return stuck, nil }}
	assert.ErrorContains(t, h.DeleteAttachments(ctx, inbox), "still listed after its delete",
		"a listing that never empties is reported rather than read forever")
}

var contactForm = whsource.Source{Name: "form-contact", Config: whsource.Config{Input: whsource.InputForm}}

// #2333: a form's file is saved in its source's library under the folder the
// source's attachments are removed from, at the address it was promised.
func TestFormFiles(t *testing.T) {
	h, w := newWindowResources(fakeByURI{})
	h.adminPersona = "admin"
	files := formFiles{r: h}
	f := epcollect.File{
		EventID: "ev1", At: time.Date(2026, 10, 26, 9, 0, 0, 0, time.UTC), Field: "photos",
		Name: "logo.png", ContentType: "image/png", Data: []byte("png"),
	}
	folder := "webhooks/form-contact/attachments/2026-10-26/ev1/photos"
	assert.Equal(t, resource.BuildURI("mcp", resource.ScopePersona, "admin", folder, "logo.png"), files.FileURI(contactForm, f))
	assert.True(t, strings.HasPrefix(folder, whimap.AttachmentsFolder(contactForm.Name)+"/"), "removed with the source")

	saved, err := files.PutFile(ctx, contactForm, f)
	require.NoError(t, err)
	require.Len(t, w.created, 1)
	got := w.created[0]
	assert.Equal(t, folder, got.Path)
	assert.Equal(t, "logo.png", got.Filename)
	assert.Equal(t, "image/png", got.MIMEType)
	assert.Equal(t, []string{"webhook", "form", "form-contact"}, got.Tags)
	assert.Contains(t, got.Description, "the form contact")

	require.NoError(t, files.DeleteFile(ctx, saved.ID))
	assert.Empty(t, w.rows)

	w.err["create"] = errBoom
	_, err = files.PutFile(ctx, contactForm, f)
	require.ErrorIs(t, err, errBoom)
}

// #3572: an attachment or a form's file over the upload limit in force is
// refused with the setting named and nothing written; the limit is read for
// each file, so a raised one takes the next.
func TestPutFile_HoldsTheUploadLimitInForce(t *testing.T) {
	h, w := newWindowResources(fakeByURI{err: sql.ErrNoRows})
	limit := int64(3)
	h.limit = func(context.Context) int64 { return limit }
	mail := whimap.File{Folder: "f", Name: "a.txt", ContentType: "text/plain", Data: []byte("four")}
	_, _, err := h.PutFile(ctx, inbox, mail)
	var tooLarge *resource.UploadLimitError
	require.ErrorAs(t, err, &tooLarge)
	assert.Contains(t, err.Error(), "Admin > Settings > Resources")
	_, err = formFiles{r: h}.PutFile(ctx, contactForm, epcollect.File{EventID: "e", Field: "f", Name: "a.txt", Data: []byte("four")})
	require.ErrorAs(t, err, &tooLarge)
	assert.Empty(t, w.created)

	limit = 4
	_, _, err = h.PutFile(ctx, inbox, mail)
	require.NoError(t, err)
	assert.Len(t, w.created, 1)
}

// strictIndex finds what the writer made, whose Create refuses an address that
// is taken, as the resource store does.
type strictIndex struct {
	fakeByURI
	held map[string]*resource.Resource
}

func (s strictIndex) GetByURI(_ context.Context, uri string) (*resource.Resource, error) {
	if r := s.held[uri]; r != nil {
		return r, nil
	}
	return nil, sql.ErrNoRows
}

type strictWriter struct {
	*fakeWriter
	held map[string]*resource.Resource
}

func (s strictWriter) Create(ctx context.Context, in resource.NewResource, c resource.Claims) (*resource.Resource, error) {
	uri := resource.BuildURI("mcp", in.Scope, in.ScopeID, in.Path, in.Filename)
	if s.held[uri] != nil {
		return nil, fmt.Errorf("the address %s is taken", uri)
	}
	res, err := s.fakeWriter.Create(ctx, in, c)
	if err == nil {
		res.ID, res.URI = in.Filename, uri
		s.held[uri], s.rows[res.ID] = res, res
	}
	return res, err
}

// TestFormFile_SentAgainIsFoundThere (#3584): the files of answers sent again
// are at the same address, where a try that a server's stop ended left them.
func TestFormFile_SentAgainIsFoundThere(t *testing.T) {
	h, w := newWindowResources(fakeByURI{})
	held := map[string]*resource.Resource{}
	h.uriScheme, h.byURI, h.w = "mcp", strictIndex{held: held}, strictWriter{w, held}
	h.content = func(context.Context, *resource.Resource) ([]byte, error) { return []byte("photo"), nil }
	files := formFiles{h}
	form := whsource.Source{Name: "form-claims", Config: whsource.Config{Persona: "analyst"}}
	file := epcollect.File{EventID: "ev1", Field: "photo", Name: "a.png", ContentType: "image/png", Data: []byte("photo"), At: time.Unix(1_800_000_000, 0)}

	first, err := files.PutFile(ctx, form, file)
	require.NoError(t, err)
	assert.Equal(t, files.FileURI(form, file), first.URI)
	assert.True(t, first.Created)
	held[first.URI].SizeBytes = int64(len(file.Data))
	again, err := files.PutFile(ctx, form, file)
	require.NoError(t, err, "the address is taken by the first try")
	assert.Equal(t, epcollect.SavedFile{URI: first.URI, ID: first.ID}, again, "it is found, not made")
	assert.Len(t, w.created, 1)
	assert.Empty(t, w.revised, "the same bytes write nothing")

	file.Data = []byte("cut off")
	again, err = files.PutFile(ctx, form, file)
	require.NoError(t, err)
	assert.Equal(t, first.ID, again.ID)
	assert.False(t, again.Created, "the resource was there")
	assert.Len(t, w.revised, 1, "a file that is not the one sent is replaced")
}
