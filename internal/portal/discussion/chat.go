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

// PlaceOfChat is the place of a project's chat, or of General by its id, as the upload
// form takes it.
func PlaceOfChat(chat string) string { return chatPlace + chat }

// placeOfGeneral is the place of the chat that everyone is in, whose files are in the
// Global library.
const placeOfGeneral = chatPlace + libscope.GeneralID

// chatFolder is the folder of the files of a project's chat.
const chatFolder = libscope.Discussions + "/chat"

// ForChat is the files that the caller of r names for a message of General or of a
// project's chat, by the rule of Attach.
func (s *Service) ForChat(r *http.Request, chat string, references []string) ([]threads.EventFile, error) {
	got, err := s.Attach(r, PlaceOfChat(chat), threads.Attaching{References: references})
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

// Discard deletes a file that the person uploaded into General or a project's chat and
// did not send. It answers false for any other.
func (s *Service) Discard(ctx context.Context, chat, id, by string) (bool, error) {
	projectID := chat
	if PlaceOfChat(chat) == placeOfGeneral {
		projectID = ""
	}
	var theirs bool
	if err := s.cfg.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM portal_thread_uploads
		WHERE resource_id = $1 AND COALESCE(project_id, '') = $2 AND page_id IS NULL AND LOWER(uploaded_by) = LOWER($3))`, id, projectID, by).Scan(&theirs); err != nil {
		return false, fmt.Errorf("reading a file nobody posted: %w", err)
	}
	if !theirs || s.files.Store == nil {
		return false, nil
	}
	return s.sweepOne(ctx, id)
}

// ofAChat reports whether a file is where those of General or of a project's chat are.
func ofAChat(res *resource.Resource) bool {
	return res.Scope == resource.ScopeProject && res.Path == chatFolder || res.Scope == resource.ScopeGlobal && res.Path == libscope.GeneralChat
}

// Erase deletes for good a file of General or of a project's chat that no message shows
// any longer. One that somebody moved out of the folder of the chat is kept.
func (s *Service) Erase(ctx context.Context, id string) error {
	if s.files.Store == nil {
		return nil
	}
	res, err := s.files.Store.Get(ctx, id)
	if resource.IsNotFound(err) || err == nil && !ofAChat(res) {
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
