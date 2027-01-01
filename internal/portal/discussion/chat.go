package discussion

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcewrite"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// chatPlace starts the place of a project's chat (#3602), whose files are kept as
// those of its topics are, in a folder of their own.
const chatPlace = "chat:"

// PlaceOfChat is the place of a project's chat, as the upload form takes it.
func PlaceOfChat(projectID string) string { return chatPlace + projectID }

// chatFolder is the folder of the files of a project's chat.
const chatFolder = libscope.Discussions + "/chat"

// ForChat is the files that the caller of r names for a message of a project's
// chat, by the rule of Attach.
func (s *Service) ForChat(r *http.Request, projectID string, references []string) ([]threads.EventFile, error) {
	got, err := s.Attach(r, PlaceOfChat(projectID), threads.Attaching{References: references})
	return got.Files, err
}

// Content is the name and the content of a file the caller of r names and can open.
func (s *Service) Content(r *http.Request, reference string) (name string, content io.Reader, err error) {
	if s.files.Store == nil {
		return "", nil, &threads.RefusedError{Status: http.StatusServiceUnavailable, Msg: "files cannot be attached here: this deployment keeps no Resources"}
	}
	c, err := s.claims(r)
	if err != nil {
		return "", nil, err
	}
	res, err := s.named(r.Context(), c, reference)
	if err != nil {
		return "", nil, err
	}
	if content, err = resourcewrite.Stored(r.Context(), s.files.S3Client, s.files.S3Bucket, res); err != nil {
		return "", nil, fmt.Errorf("reading a file to attach: %w", err)
	}
	return res.DownloadName(), content, nil
}

// Discard deletes a file that the person uploaded into a project's chat and did not
// send. It answers false for any other.
func (s *Service) Discard(ctx context.Context, projectID, id, by string) (bool, error) {
	var theirs bool
	if err := s.cfg.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM portal_thread_uploads
		WHERE resource_id = $1 AND project_id = $2 AND LOWER(uploaded_by) = LOWER($3))`, id, projectID, by).Scan(&theirs); err != nil {
		return false, fmt.Errorf("reading a file nobody posted: %w", err)
	}
	if !theirs || s.files.Store == nil {
		return false, nil
	}
	return s.sweepOne(ctx, id)
}

// Erase deletes for good a file of a project's chat that no message shows any
// longer. One that somebody moved out of the folder of the chat is kept.
func (s *Service) Erase(ctx context.Context, id string) error {
	if s.files.Store == nil {
		return nil
	}
	res, err := s.files.Store.Get(ctx, id)
	if resource.IsNotFound(err) || err == nil && res.Path != chatFolder {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading a file of a chat: %w", err)
	}
	var shown bool
	if err := s.cfg.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM chat_files WHERE resource_id = $1)
		OR EXISTS (SELECT 1 FROM portal_thread_files WHERE resource_id = $1)`, id).Scan(&shown); err != nil {
		return fmt.Errorf("reading who shows a file of a chat: %w", err)
	}
	if shown {
		return nil
	}
	if err := resource.DeleteResource(ctx, s.files, res); err != nil && !errors.Is(err, resource.ErrNoSuchResource) {
		return fmt.Errorf("erasing a file of a chat: %w", err)
	}
	s.told(ctx, res)
	return nil
}
