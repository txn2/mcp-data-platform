package threads

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// A topic is a thread about a project, with a title (#3597). Its first message
// is what it was started with, and it is open or closed: ThreadStatusOpen and
// ThreadStatusResolved. internal/portal/topics lists and changes topics; what
// is written in one goes through this store, like every other message.

// MetaAssistant is set in the metadata of a topic's message that an assistant
// wrote for the person it is by.
const MetaAssistant = "assistant"

// Errors a write in a topic refuses with.
var (
	// ErrTopicClosed is a reply to a closed topic.
	ErrTopicClosed = errors.New("this topic is closed")
	// ErrOpensTopic is a delete of a topic's first message alone.
	ErrOpensTopic = errors.New("the first message of a topic is deleted with the topic")
)

// openingOf is the id of the first message of the thread $1, for a statement.
const openingOf = `(SELECT o.id FROM portal_thread_events o WHERE o.thread_id = $1 ORDER BY o.created_at, o.id LIMIT 1)`

// projectPlace starts the place of a project's topics.
const projectPlace = targetTypeProject + ":"

// PlaceOfProject is the place of a project's topics, as Discussion takes it.
func PlaceOfProject(projectID string) string { return projectPlace + projectID }

// ProjectOfPlace is the project whose topics a place holds, false for a page.
func ProjectOfPlace(place string) (projectID string, ok bool) {
	return strings.CutPrefix(place, projectPlace)
}

// Place names what holds the files of the thread's messages, as Discussion and
// the upload form take it: the page it is about by its id, or "project:" and
// the id of the project whose topic it is. Any other thread has none.
func (t *Thread) Place() string {
	if t.ProjectID != "" {
		return PlaceOfProject(t.ProjectID)
	}
	return t.KnowledgePageID
}

// IsTopic reports whether the thread is a topic of a project.
func (t *Thread) IsTopic() bool { return t.TargetType == targetTypeProject }

// topicStatus is the status of a closed topic and of an open one.
func topicStatus(closed bool) string {
	if closed {
		return ThreadStatusResolved
	}
	return ThreadStatusOpen
}

const (
	setTopicStatus = `UPDATE portal_threads SET status = $2, updated_at = NOW() WHERE id = $1`
	dropEvent      = `DELETE FROM portal_thread_events WHERE thread_id = $1 AND id = $2`
)

// CloseTopic closes a topic, or opens it again, in the transaction that locked
// it, and records who did. It answers the id of that record.
func CloseTopic(ctx context.Context, tx *sql.Tx, id string, closed bool, by Signer) (eventID string, err error) {
	from, to := topicStatus(!closed), topicStatus(closed)
	if _, err := tx.ExecContext(ctx, setTopicStatus, id, to); err != nil {
		return "", fmt.Errorf("closing or opening a topic: %w", err)
	}
	e := ThreadEvent{
		ID: NewThreadID(eventIDKind), ThreadID: id, EventType: statusChangeEventType(to), AuthorID: by.ID, AuthorEmail: by.Email,
		Metadata: statusChangeMetadata(from, to),
	}
	return e.ID, insertEventTx(ctx, tx, &e)
}

// UndoCloseTopic takes back what CloseTopic recorded as eventID, after which the
// topic is as closed as it was.
func UndoCloseTopic(ctx context.Context, tx *sql.Tx, id, eventID string, was bool) error {
	if _, err := tx.ExecContext(ctx, setTopicStatus, id, topicStatus(was)); err != nil {
		return fmt.Errorf("putting back whether a topic is closed: %w", err)
	}
	if _, err := tx.ExecContext(ctx, dropEvent, id, eventID); err != nil {
		return fmt.Errorf("removing the record that a topic was closed or opened: %w", err)
	}
	return nil
}
