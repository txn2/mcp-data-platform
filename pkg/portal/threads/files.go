package threads

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"

	"github.com/lib/pq"
)

// How a message's text is read (#3596).
const (
	// FormatMarkdown is text the reader is shown as Markdown.
	FormatMarkdown = "markdown"
	// FormatPlain is text shown as it was typed, its line breaks kept: a
	// comment written on an epic or a work item before Markdown was read there.
	FormatPlain = "plain"
)

// Why a message's file cannot be opened.
const (
	FileDeleted  = "deleted"
	FileNoAccess = "no_access"
)

// EventFile is one file of a message (#3595): a reference to a resource, which
// the project's library serves by its own rule on every read. It never carries
// a link.
type EventFile struct {
	ResourceID string `json:"resource_id" example:"3f0c9a52d1e84b7a"`
	Name       string `json:"name" example:"floor-plan.pdf"`
	MIMEType   string `json:"mime_type,omitempty" example:"application/pdf"`
	SizeBytes  int64  `json:"size_bytes,omitempty" example:"226304"`
	// Unavailable says why the reader cannot open it: it was deleted, or it was
	// moved where they have no access. Empty when they can.
	Unavailable string `json:"unavailable,omitempty" enums:"deleted,no_access"`
}

// Reaction is one of the fixed reactions to a message, and who gave it.
type Reaction struct {
	Reaction string   `json:"reaction" enums:"thumbs_up,celebrate,heart,smile,eyes,thanks" example:"thumbs_up"`
	By       []string `json:"by"`
}

// Standing is what a page of a project, or the project itself, makes of the
// caller.
type Standing struct {
	// ProjectID is the project the page belongs to, "" for a page of none.
	ProjectID string
	// Closed is set when the caller cannot open it: they left the team.
	Closed bool
	// Leads is set for a Lead of the project and an administrator.
	Leads bool
}

// Discussion is what a message holds beyond its text: its files and the
// reactions to it, each read as the request's caller may.
type Discussion interface {
	// Fill adds the files and the reactions of events.
	Fill(r *http.Request, events []ThreadEvent) error
	// Attach is the files of a message the caller is about to write in the
	// thread's place (Thread.Place). It is a *RefusedError when a file that is
	// attached cannot be.
	Attach(r *http.Request, place string, m Attaching) (Attached, error)
	// Standing is what the place makes of the caller on ctx.
	Standing(ctx context.Context, place string) (Standing, error)
}

// Attaching is a message whose files are looked for: the ones References name,
// and the pictures that stand in Body. Has are the resources it holds already.
type Attaching struct {
	Body       string
	References []string
	Has        []string
}

// Attached is the files a message gains, and its text with each picture named
// by the file that everybody in the project can open. A picture of a file the
// writer cannot open stays as it was written, and no file is attached for it.
type Attached struct {
	Files []EventFile
	Body  string
}

// RefusedError is a write refused for what it asks for, with the status and the
// words the caller is answered with.
type RefusedError struct {
	Status int
	Msg    string
}

func (e *RefusedError) Error() string { return e.Msg }

// Refused is the status and the words the caller is answered with.
func (e *RefusedError) Refused() (status int, msg string) { return e.Status, e.Msg }

// attachTx records the files of an event after the ones it has, and takes them
// off the list of uploads that wait to be posted.
func attachTx(ctx context.Context, tx *sql.Tx, e *ThreadEvent) error {
	if len(e.Files) == 0 {
		return nil
	}
	ids := make([]string, len(e.Files))
	for i, f := range e.Files {
		ids[i] = f.ResourceID
		if _, err := tx.ExecContext(ctx, `INSERT INTO portal_thread_files (page_id, project_id, event_id, resource_id, name, position, added_by)
			SELECT t.knowledge_page_id, t.project_id, $1, $2, $3, $4 + COALESCE((SELECT MAX(f.position) + 1 FROM portal_thread_files f WHERE f.event_id = $1), 0), $5
			  FROM portal_threads t WHERE t.id = $6 AND num_nonnulls(t.knowledge_page_id, t.project_id) = 1
			ON CONFLICT (event_id, resource_id) DO NOTHING`,
			e.ID, f.ResourceID, f.Name, i, e.AuthorEmail, e.ThreadID); err != nil {
			return fmt.Errorf("attaching a file to a message: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM portal_thread_uploads WHERE resource_id = ANY($1)`, pq.Array(ids)); err != nil {
		return fmt.Errorf("posting the files of a message: %w", err)
	}
	return nil
}

// detachTx takes files off an event. They stay where they are kept.
func detachTx(ctx context.Context, tx *sql.Tx, eventID string, resourceIDs []string) error {
	if len(resourceIDs) == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM portal_thread_files WHERE event_id = $1 AND resource_id = ANY($2)`, eventID, pq.Array(resourceIDs)); err != nil {
		return fmt.Errorf("taking a file off a message: %w", err)
	}
	return nil
}
