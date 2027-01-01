package chat

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/chat/chatfile"
)

const (
	// MaxFileBytes is how large a file in a chat between people is.
	MaxFileBytes = 25 << 20
	scanSource   = "chat"
	filePrefix   = "chf_"
)

// Library keeps the files of projects' chats in the Resources of the projects, where
// the library's own rule decides who opens one.
type Library interface {
	// Attach is the files that the caller of r names and can open. One of another
	// library is copied into the project's.
	Attach(r *http.Request, projectID string, files []string) ([]File, error)
	// Read is a file that the caller of r names and can open, for a chat between
	// people, which keeps a copy of its own.
	Read(r *http.Request, file string) (name string, content io.Reader, err error)
	// Upload files what r carries.
	Upload(r *http.Request, projectID string) (*File, error)
	// Discard deletes a file the caller of r uploaded and did not send.
	Discard(r *http.Request, projectID, id string) error
}

// Objects is the object store.
type Objects interface {
	PutObjectStream(ctx context.Context, bucket, key string, body io.Reader, contentType string) (int64, error)
	GetObject(ctx context.Context, bucket, key string) (body []byte, contentType string, err error)
}

// Store is where the files of chats between people are kept, encrypted.
type Store struct {
	Objects        Objects
	Bucket, Prefix string
	// Scan refuses a file that the scanner does not find clean.
	Scan func(ctx context.Context, source string, data []byte) error
}

var (
	errNoFiles = refused(http.StatusServiceUnavailable, "this platform keeps no files, so a message here has none")
	errNoFile  = refused(http.StatusNotFound, "there is no such file in this chat")
)

// Upload keeps a file for a message that the caller is about to send. One that is
// not sent within a day is deleted.
func (s *Service) Upload(r *http.Request, c Caller, chat string) (*File, error) {
	ctx := r.Context()
	o, err := s.writable(ctx, c, chat)
	if err != nil {
		return nil, err
	}
	if !s.rate.Allow(c.Email) {
		return nil, errTooFast
	}
	if !o.direct() {
		if s.cfg.Library == nil {
			return nil, errNoFiles
		}
		return s.cfg.Library.Upload(r, chat)
	}
	if s.cfg.Store.Objects == nil {
		return nil, errNoFiles
	}
	size := r.ContentLength
	if size < 0 {
		size = MaxFileBytes
	}
	leave, err := s.files.Enter(ctx, c.Email, size)
	if err != nil {
		return nil, fmt.Errorf("keeping a file of a chat: %w", err)
	}
	defer leave()
	name, data, err := received(r)
	if err != nil {
		return nil, err
	}
	return s.keep(ctx, c, chat, name, data)
}

// received is the file a request carries.
func received(r *http.Request) (name string, data []byte, err error) {
	parts, err := r.MultipartReader()
	if err != nil {
		return "", nil, refused(http.StatusBadRequest, "send the file as multipart/form-data, in the part named file")
	}
	for {
		part, err := parts.NextPart()
		if err != nil {
			return "", nil, refused(http.StatusBadRequest, "the part named file is missing")
		}
		if part.FormName() != "file" {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(part, MaxFileBytes+1))
		if err != nil {
			return "", nil, refused(http.StatusBadRequest, "the file did not arrive whole")
		}
		return part.FileName(), data, nil
	}
}

const keepFileSQL = `INSERT INTO chat_files (id, chat_id, object_key, name, mime_type, size_bytes, uploaded_by) VALUES ($1, $2, $3, $4, $5, $6, $7)`

// keep scans and encrypts a file of a chat between people. Its row is there before
// its object, so that no object is ever one that nothing would delete.
func (s *Service) keep(ctx context.Context, c Caller, chat, name string, data []byte) (*File, error) {
	switch {
	case len(data) == 0:
		return nil, refused(http.StatusBadRequest, "the file is empty")
	case len(data) > MaxFileBytes:
		return nil, refused(http.StatusRequestEntityTooLarge, fmt.Sprintf("a file in a chat between people has at most %d MB", MaxFileBytes>>20))
	}
	if s.cfg.Store.Scan != nil {
		if err := s.cfg.Store.Scan(ctx, scanSource, data); err != nil {
			return nil, fmt.Errorf("scanning a file of a chat: %w", err)
		}
	}
	f := File{ID: newID(filePrefix), Name: chatfile.Name(name), Size: int64(len(data))}
	f.Type = chatfile.TypeOf(f.Name, data)
	f.Picture = chatfile.IsPicture(f.Type)
	sealedName, err := s.cfg.Seal.SealBound(binding(boundName, chat, f.ID), f.Name)
	if err != nil {
		return nil, fmt.Errorf("encrypting a file's name: %w", err)
	}
	sealedType, err := s.cfg.Seal.SealBound(binding(boundType, chat, f.ID), f.Type)
	if err != nil {
		return nil, fmt.Errorf("encrypting a file's type: %w", err)
	}
	key := path.Join(s.cfg.Store.Prefix, "chats", f.ID)
	if _, err := s.cfg.DB.ExecContext(ctx, keepFileSQL, f.ID, chat, key, sealedName, sealedType, f.Size, c.Email); err != nil {
		return nil, fmt.Errorf("keeping a file of a chat: %w", err)
	}
	body := chatfile.Seal(s.cfg.Seal, binding(boundPart, chat, f.ID), data)
	if _, err := s.cfg.Store.Objects.PutObjectStream(ctx, s.cfg.Store.Bucket, key, body, chatfile.OctetStream); err != nil {
		return nil, fmt.Errorf("storing a file of a chat: %w", err)
	}
	f.Href = hrefOf(chat, f.ID)
	return &f, nil
}

const (
	boundName = "name"
	boundType = "type"
	boundPart = "part" // a file's content
)

func hrefOf(chat, file string) string {
	return "/api/v1/portal/chats/" + chat + "/files/" + file
}

const filesSQL = `
SELECT f.message_id, f.id, COALESCE(f.resource_id, ''), COALESCE(NULLIF(r.display_name, ''), r.filename, f.name), COALESCE(r.mime_type, f.mime_type), COALESCE(r.size_bytes, f.size_bytes),
       f.resource_id IS NULL OR r.id IS NOT NULL, f.created_at, f.uploaded_by
  FROM chat_files f LEFT JOIN resources r ON r.id = f.resource_id`

const (
	filesOfSQL   = filesSQL + ` WHERE f.message_id = ANY($1) ORDER BY f.message_id, f.position, f.id`
	filesHereSQL = filesSQL + ` JOIN chat_messages m ON m.id = f.message_id AND m.deleted_at IS NULL WHERE f.chat_id = $1 ORDER BY m.seq DESC, f.position LIMIT 200`
)

func (s *Service) filesOf(ctx context.Context, o *opened, messages []string) (map[string][]File, error) {
	out := map[string][]File{}
	if len(messages) == 0 {
		return out, nil
	}
	all, err := s.sharedFiles(ctx, o, filesOfSQL, pq.Array(messages))
	for _, f := range all {
		out[f.Message] = append(out[f.Message], f.File)
	}
	return out, err
}

// sharedFiles runs one of the statements that begin with filesSQL.
func (s *Service) sharedFiles(ctx context.Context, o *opened, query string, args ...any) ([]SharedFile, error) {
	rows, err := s.cfg.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("reading the files of a chat: %w", err)
	}
	out := []SharedFile{}
	err = each(rows, func() error {
		var f SharedFile
		var there bool
		if err := rows.Scan(&f.Message, &f.ID, &f.Resource, &f.Name, &f.Type, &f.Size, &there, &f.At, &f.By.Email); err != nil {
			return fmt.Errorf("reading a file of a chat: %w", err)
		}
		s.named(&f.File, o.id, there)
		out = append(out, f)
		return nil
	})
	return out, err
}

// LibraryFile is a file of a project's Resources as a chat answers it.
func LibraryFile(resource, name, mimeType string, size int64) *File {
	return &File{
		ID: resource, Resource: resource, Name: name, Type: mimeType, Size: size,
		Picture: chatfile.IsPicture(mimeType), Href: resourceHref(resource),
	}
}

func resourceHref(id string) string { return "/api/v1/resources/" + id + "/content" }

// named is a file's row as it is answered. One that was deleted in Resources keeps
// its name and has no address.
func (s *Service) named(f *File, chat string, there bool) {
	if f.Resource != "" {
		f.Picture = chatfile.IsPicture(f.Type)
		if there {
			f.Href = resourceHref(f.Resource)
		}
		return
	}
	f.Name, f.Type = s.opens(boundName, chat, f.ID, f.Name), s.opens(boundType, chat, f.ID, f.Type)
	if f.Name == unreadable || f.Type == unreadable {
		f.Type = chatfile.OctetStream
		return
	}
	f.Picture, f.Href = chatfile.IsPicture(f.Type), hrefOf(chat, f.ID)
}

const (
	attachLibrarySQL = `INSERT INTO chat_files (id, chat_id, message_id, position, resource_id, name, mime_type, size_bytes, uploaded_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`
	postedSQL        = `DELETE FROM portal_thread_uploads WHERE resource_id = $1`
	attachSQL        = `UPDATE chat_files f SET message_id = $1, position = x.at
		FROM unnest($2::TEXT[]) WITH ORDINALITY x(id, at)
		WHERE f.id = x.id AND f.chat_id = $3 AND f.uploaded_by = $4 AND f.message_id IS NULL`
)

// attach gives a message its files.
func (h *held) attach(ctx context.Context, m *sending) error {
	if !m.o.direct() {
		for i, f := range m.files {
			if err := h.exec(ctx, attachLibrarySQL, newID(filePrefix), h.chat, m.id, i, f.Resource, f.Name, f.Type, f.Size, m.c.Email); err != nil {
				return err
			}
			// It was uploaded for a message, and now is in one.
			if err := h.exec(ctx, postedSQL, f.Resource); err != nil {
				return err
			}
		}
		return nil
	}
	if len(m.d.Files) == 0 {
		return nil
	}
	done, err := h.ExecContext(ctx, attachSQL, m.id, pq.Array(m.d.Files), h.chat, m.c.Email)
	if err != nil {
		return fmt.Errorf("attaching the files of a message: %w", err)
	}
	if n, err := done.RowsAffected(); err != nil || int(n) != len(m.d.Files) {
		return refused(http.StatusBadRequest, "a file of this message is not there any longer; add it again")
	}
	return nil
}

const discardSQL = `DELETE FROM chat_files WHERE id = $1 AND chat_id = $2 AND uploaded_by = $3 AND message_id IS NULL`

// copied keeps a copy of each file of Resources that the message names: what its
// people cannot open there they read here. The others were uploaded.
func (s *Service) copied(r *http.Request, m *sending) error {
	for i, id := range m.d.Files {
		if strings.HasPrefix(id, filePrefix) {
			continue
		}
		if s.cfg.Library == nil || s.cfg.Store.Objects == nil {
			return errNoFiles
		}
		f, err := s.copy(r, m, id)
		if err != nil {
			return err
		}
		m.d.Files[i] = f.ID
	}
	return nil
}

func (s *Service) copy(r *http.Request, m *sending, id string) (*File, error) {
	name, content, err := s.cfg.Library.Read(r, id)
	if err != nil {
		return nil, err
	}
	leave, err := s.files.Enter(r.Context(), m.c.Email, MaxFileBytes)
	if err != nil {
		return nil, fmt.Errorf("copying a file to send: %w", err)
	}
	defer leave()
	data, err := io.ReadAll(io.LimitReader(content, MaxFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading a file to send: %w", err)
	}
	return s.keep(r.Context(), m.c, m.o.id, name, data)
}

// Discard deletes a file the caller uploaded and did not send.
func (s *Service) Discard(r *http.Request, c Caller, chat, id string) error {
	ctx := r.Context()
	o, err := s.open(ctx, c, chat)
	if err != nil {
		return err
	}
	if !o.direct() {
		if s.cfg.Library == nil {
			return errNoFile
		}
		return s.cfg.Library.Discard(r, chat, id)
	}
	done, err := s.cfg.DB.ExecContext(ctx, discardSQL, id, chat, c.Email)
	if err != nil {
		return fmt.Errorf("deleting a file of a chat: %w", err)
	}
	if n, err := done.RowsAffected(); err != nil || n == 0 {
		return errNoFile
	}
	return nil
}

const contentSQL = `
SELECT f.id, f.name, f.mime_type, f.size_bytes, f.object_key
  FROM chat_files f LEFT JOIN chat_messages m ON m.id = f.message_id
 WHERE f.id = $1 AND f.chat_id = $2 AND f.object_key IS NOT NULL AND m.deleted_at IS NULL AND (f.message_id IS NOT NULL OR f.uploaded_by = $3)`

// stored is a file of a chat between people that the caller can open, and where its
// content is.
func (s *Service) stored(ctx context.Context, c Caller, chat, id string) (f File, key string, err error) {
	rows, err := s.cfg.DB.QueryContext(ctx, contentSQL, id, chat, c.Email)
	if err != nil {
		return f, "", fmt.Errorf("reading a file of a chat: %w", err)
	}
	if err := each(rows, func() error { return scan(rows, &f.ID, &f.Name, &f.Type, &f.Size, &key) }); err != nil {
		return f, "", err
	}
	if f.ID != "" {
		s.named(&f, chat, true)
	}
	// It is not there, or its name cannot be read.
	if f.Href == "" {
		return f, "", errNoFile
	}
	return f, key, nil
}

// Content writes a file of a chat between people with write, which is called once
// with what it is and then given its content.
func (s *Service) Content(ctx context.Context, c Caller, chat, id string, write func(*File) io.Writer) error {
	o, err := s.open(ctx, c, chat)
	if err != nil {
		return err
	}
	if !o.direct() || s.cfg.Store.Objects == nil {
		return errNoFile
	}
	f, key, err := s.stored(ctx, c, chat, id)
	if err != nil {
		return err
	}
	// It is held as it is stored, which is longer, and as it is sent.
	leave, err := s.files.Enter(ctx, c.Email, f.Size*5/2)
	if err != nil {
		return fmt.Errorf("reading a file of a chat: %w", err)
	}
	defer leave()
	body, _, err := s.cfg.Store.Objects.GetObject(ctx, s.cfg.Store.Bucket, key)
	if err != nil {
		return fmt.Errorf("reading a stored file of a chat: %w", err)
	}
	// All of it is opened before the first byte is sent.
	content, err := chatfile.Open(s.cfg.Seal, binding(boundPart, chat, f.ID), body, int(f.Size))
	if err != nil {
		return fmt.Errorf("the file %s: %w", f.ID, err)
	}
	if _, err := write(&f).Write(content); err != nil {
		return fmt.Errorf("sending a file of a chat: %w", err)
	}
	return nil
}
