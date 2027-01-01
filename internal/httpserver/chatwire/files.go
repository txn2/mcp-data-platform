package chatwire

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/chat"
	"github.com/txn2/mcp-data-platform/internal/handlertransport"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/discussion"
	"github.com/txn2/mcp-data-platform/internal/portalcall"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// files keeps the files of projects' chats in the projects' Resources, by the rules
// of discussions.
type files struct {
	discussion *discussion.Service
	// portal serves the upload route of Resources.
	portal http.Handler
}

// Attach is the files that the caller of r names and can open.
func (f *files) Attach(r *http.Request, projectID string, named []string) ([]chat.File, error) {
	got, err := f.discussion.ForChat(r, projectID, named)
	if err != nil {
		return nil, inWords(err, "attaching a file to a message")
	}
	out := make([]chat.File, 0, len(got))
	for _, one := range got {
		out = append(out, chat.File{Resource: one.ResourceID, Name: one.Name, Type: one.MIMEType, Size: one.SizeBytes})
	}
	return out, nil
}

// Read is the content of a file that the caller of r names and can open.
func (f *files) Read(r *http.Request, file string) (string, io.Reader, error) {
	name, content, err := f.discussion.Content(r, file)
	return name, content, inWords(err, "reading a file to send")
}

// uploadPath is where Resources takes a file.
const uploadPath = "/api/v1/resources"

// Upload hands the file that r carries to the upload route of Resources, as the same
// caller: its limits, its scanner and its records are that route's.
func (f *files) Upload(r *http.Request, projectID string) (*chat.File, error) {
	part, err := filePart(r)
	if err != nil {
		return nil, err
	}
	var form bytes.Buffer
	w := multipart.NewWriter(&form)
	if err := errors.Join(
		w.WriteField("discussion", discussion.PlaceOfChat(projectID)),
		w.WriteField("display_name", part.FileName()),
	); err != nil {
		return nil, fmt.Errorf("writing the form of an upload: %w", err)
	}
	if _, err := w.CreatePart(part.Header); err != nil {
		return nil, fmt.Errorf("writing the form of an upload: %w", err)
	}
	before := bytes.Clone(form.Bytes())
	form.Reset()
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("writing the form of an upload: %w", err)
	}

	to := r.Clone(r.Context())
	to.URL.Path, to.URL.RawPath, to.URL.RawQuery, to.RequestURI = uploadPath, "", "", ""
	to.Pattern = ""
	// r was read by its parts, which a copy carries as a form that is parsed already.
	to.Form, to.PostForm, to.MultipartForm = nil, nil, nil
	to.Body = io.NopCloser(io.MultiReader(bytes.NewReader(before), part, &form))
	to.ContentLength = -1
	to.Header.Del("Content-Length")
	to.Header.Set("Content-Type", w.FormDataContentType())
	answer, err := handlertransport.New(f.portal).RoundTrip(to)
	if err != nil {
		return nil, fmt.Errorf("uploading a file of a chat: %w", err)
	}
	defer func() { _ = answer.Body.Close() }()
	return filed(answer)
}

// maxAnswer bounds what is read of an upload's answer.
const maxAnswer = 1 << 20

// filed reads what the upload route answered.
func filed(answer *http.Response) (*chat.File, error) {
	body, err := io.ReadAll(io.LimitReader(answer.Body, maxAnswer))
	if err != nil {
		return nil, fmt.Errorf("reading the answer of an upload: %w", err)
	}
	switch {
	case answer.StatusCode >= http.StatusInternalServerError && answer.StatusCode != http.StatusServiceUnavailable:
		return nil, fmt.Errorf("an upload answered %d", answer.StatusCode)
	case answer.StatusCode >= http.StatusBadRequest:
		return nil, &chat.RefusedError{Status: answer.StatusCode, Msg: portalcall.Reason(body)}
	}
	var res struct {
		ID       string `json:"id"`
		Name     string `json:"display_name"`
		Filename string `json:"filename"`
		Type     string `json:"mime_type"`
		Size     int64  `json:"size_bytes"`
	}
	if err := json.Unmarshal(body, &res); err != nil || res.ID == "" {
		return nil, errors.New("an upload answered with no file")
	}
	return chat.LibraryFile(res.ID, res.Filename, res.Type, res.Size), nil
}

func filePart(r *http.Request) (*multipart.Part, error) {
	parts, err := r.MultipartReader()
	if err != nil {
		return nil, &chat.RefusedError{Status: http.StatusBadRequest, Msg: "send the file as multipart/form-data, in the part named file"}
	}
	for {
		part, err := parts.NextPart()
		if err != nil {
			return nil, &chat.RefusedError{Status: http.StatusBadRequest, Msg: "the part named file is missing"}
		}
		if part.FormName() == "file" {
			return part, nil
		}
	}
}

// Discard deletes a file the caller of r uploaded and did not send.
func (f *files) Discard(r *http.Request, projectID, id string) error {
	u := access.GetUser(r.Context())
	if u == nil {
		return chat.ErrNotFound
	}
	gone, err := f.discussion.Discard(r.Context(), projectID, id, u.Email)
	if err != nil {
		return inWords(err, "deleting a file that was not sent")
	}
	if !gone {
		return &chat.RefusedError{Status: http.StatusNotFound, Msg: "there is no such file that you uploaded and did not send"}
	}
	return nil
}

// inWords is err with what was done, and a refusal in its own words.
func inWords(err error, doing string) error {
	if err == nil {
		return nil
	}
	if said, ok := errors.AsType[*threads.RefusedError](err); ok {
		return &chat.RefusedError{Status: said.Status, Msg: said.Msg}
	}
	return fmt.Errorf("while %s: %w", doing, err)
}
