package topics

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// What a topic's title and tags may be.
const (
	titleMax = 200
	tagsMax  = 10
	tagMax   = 50
)

// errChanging wraps why a topic was not changed.
const errChanging = "changing a topic: %w"

func blank(s string) bool { return strings.TrimSpace(s) == "" }

// line is text in one line, without what is not printed.
func line(text string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)), " ")
}

func titled(title string) (string, error) {
	title = line(title)
	switch {
	case title == "":
		return "", refused(http.StatusBadRequest, "a topic needs a title")
	case utf8.RuneCountInString(title) > titleMax:
		return "", refused(http.StatusBadRequest, fmt.Sprintf("the title of a topic has at most %d characters", titleMax))
	}
	return title, nil
}

// tagWord is a tag as it is kept: in one line, in small letters.
func tagWord(tag string) string { return strings.ToLower(line(tag)) }

// tagged is tags as they are kept, each once.
func tagged(tags []string) ([]string, error) {
	out := []string{}
	for _, tag := range tags {
		tag = tagWord(tag)
		if tag == "" || slices.Contains(out, tag) {
			continue
		}
		if utf8.RuneCountInString(tag) > tagMax {
			return nil, refused(http.StatusBadRequest, fmt.Sprintf("a tag has at most %d characters", tagMax))
		}
		out = append(out, tag)
	}
	if len(out) > tagsMax {
		return nil, refused(http.StatusBadRequest, fmt.Sprintf("a topic has at most %d tags", tagsMax))
	}
	return out, nil
}

// Change is what is changed about a topic: what is left out stays.
type Change struct {
	Title  *string   `json:"title,omitempty" example:"Parking at Old Mill"`
	Tags   *[]string `json:"tags,omitempty" example:"booking"`
	Pinned *bool     `json:"pinned,omitempty" example:"true"`
	Closed *bool     `json:"closed,omitempty" example:"true"`
	// Answer is the id of the reply that answers the topic, null or "" for none.
	Answer *string `json:"answer,omitempty" example:"evt_5QYV0K3MZ1"`
}

// UnmarshalJSON reads "answer": null as "no answer", where a missing one changes
// nothing.
func (c *Change) UnmarshalJSON(raw []byte) error {
	type plain Change
	if err := json.Unmarshal(raw, (*plain)(c)); err != nil {
		return fmt.Errorf("reading a change to a topic: %w", err)
	}
	var named map[string]json.RawMessage
	if err := json.Unmarshal(raw, &named); err != nil {
		return fmt.Errorf("reading a change to a topic: %w", err)
	}
	if _, there := named["answer"]; there && c.Answer == nil {
		c.Answer = new(string)
	}
	return nil
}

// clean is the change as it is kept, a refusal for one that cannot be.
func (c Change) clean() (Change, error) {
	if c.Title != nil {
		title, err := titled(*c.Title)
		if err != nil {
			return c, err
		}
		c.Title = &title
	}
	if c.Tags != nil {
		tags, err := tagged(*c.Tags)
		if err != nil {
			return c, err
		}
		c.Tags = &tags
	}
	return c, nil
}

// beyondPin reports a change of more than whether the topic is pinned.
func (c Change) beyondPin() bool {
	return c.Title != nil || c.Tags != nil || c.Closed != nil || c.Answer != nil
}

func (c Change) none() bool { return c.Pinned == nil && !c.beyondPin() }

// may refuses a change the caller may not make.
func (c caller) may(t *threads.Thread, to Change) error {
	if to.Pinned != nil && !c.leads {
		return refused(http.StatusForbidden, "only a Lead of the project pins its topics")
	}
	if to.beyondPin() && !c.changes(t) {
		return refused(http.StatusForbidden, "only a Lead of the project and whoever started the topic change it")
	}
	return nil
}

// Changed answers a change, with what takes it back for 10 minutes.
type Changed struct {
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// change changes a topic.
//
// @Summary      Change a topic
// @Description  Changes the title or the tags of a topic, pins it, closes it or opens it again, or marks the reply that answers it (null for none). What is left out stays. A Lead of the project and an administrator may, and whoever started the topic, who does not pin. A closed topic can be read and takes no replies, and its answer is not changed. The answer's undo takes the change back within 10 minutes, for whoever made it, as long as nobody changed the same since.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id     path  string  true  "Project ID"
// @Param        topic  path  string  true  "Topic ID"
// @Param        body   body  Change  true  "What changes"
// @Success      200  {object}  Changed
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/topics/{topic} [patch]
func (s *Service) change(w http.ResponseWriter, r *http.Request, c caller, t *threads.Thread) {
	var asked Change
	if err := httpjson.DecodeBody(w, r, &asked, maxBody); err != nil {
		failed(w, r, "", refused(http.StatusBadRequest, "invalid request body"))
		return
	}
	to, err := asked.clean()
	if err == nil {
		err = c.may(t, to)
	}
	var ticket *undo.Ticket
	if err == nil {
		ticket, err = s.apply(r.Context(), c, t.ID, to)
		s.write.Audit(r, c.user, "change_topic", s.named(c, t.ID), err)
	}
	if err != nil {
		failed(w, r, "the topic could not be changed"+tryAgain, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, Changed{Undo: ticket})
}

// named is what the audit log says of a topic: which one it is.
func (*Service) named(c caller, topicID string) map[string]any {
	return map[string]any{"project_id": c.project, "thread_id": topicID}
}

// kept is a change to a topic with what was there before it, to take it back.
type kept struct {
	Project string `json:"project"`
	Topic   string `json:"topic"`
	// Was and Now hold what was changed, and nothing else.
	Was Change `json:"was"`
	Now Change `json:"now"`
	// Event is the record that it was closed or opened.
	Event string `json:"event,omitempty"`
}

// apply makes a change, and keeps what it replaced. A change to what is there
// already changes nothing and keeps nothing.
func (s *Service) apply(ctx context.Context, c caller, topicID string, to Change) (*undo.Ticket, error) {
	var ticket *undo.Ticket
	err := s.locked(ctx, c.project, topicID, func(tx *sql.Tx, is Change) error {
		k := kept{Project: c.project, Topic: topicID}
		k.Was, k.Now = differing(is, to)
		if k.Now.none() {
			return nil
		}
		if err := k.write(ctx, tx, c, is); err != nil {
			return err
		}
		if s.cfg.Steps == nil || c.email == "" {
			return nil
		}
		var err error
		if ticket, err = s.cfg.Steps.Keep(ctx, tx, undo.Step{Kind: undoTopic, Subject: topicID, By: c.email, Before: k}); err != nil {
			return fmt.Errorf("keeping how a topic was: %w", err)
		}
		return nil
	})
	return ticket, err
}

// write writes what k changes of a topic that is as is.
func (k *kept) write(ctx context.Context, tx *sql.Tx, c caller, is Change) error {
	if err := answerable(ctx, tx, k.Topic, is, k.Now); err != nil {
		return err
	}
	if err := set(ctx, tx, k.Topic, k.Now); err != nil || k.Now.Closed == nil {
		return err
	}
	var err error
	if k.Event, err = threads.CloseTopic(ctx, tx, k.Topic, *k.Now.Closed, threads.Signer{ID: c.user.UserID, Email: c.user.Email}); err != nil {
		return fmt.Errorf(errChanging, err)
	}
	return nil
}

const lockSQL = `SELECT title, tags, pinned, status = '` + threads.ThreadStatusResolved + `', COALESCE(answer_event_id, '')
	FROM portal_threads WHERE id = $1 AND project_id = $2 AND deleted_at IS NULL FOR UPDATE`

// locked runs do in a transaction that holds the topic, with how it is now.
func (s *Service) locked(ctx context.Context, projectID, topicID string, do func(tx *sql.Tx, now Change) error) error {
	tx, err := s.cfg.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf(errChanging, err)
	}
	defer func() { _ = tx.Rollback() }()
	var title, answer string
	var tags []string
	var pinned, closed bool
	err = tx.QueryRowContext(ctx, lockSQL, topicID, projectID).Scan(&title, (*pq.StringArray)(&tags), &pinned, &closed, &answer)
	if errors.Is(err, sql.ErrNoRows) {
		return refused(http.StatusNotFound, noTopic)
	}
	if err != nil {
		return fmt.Errorf("reading a topic to change it: %w", err)
	}
	if err := do(tx, Change{Title: &title, Tags: &tags, Pinned: &pinned, Closed: &closed, Answer: &answer}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf(errChanging, err)
	}
	return nil
}

// differing is what of to is not so already, and what is there instead.
func differing(is, to Change) (was, now Change) {
	was.Title, now.Title = replaced(is.Title, to.Title)
	was.Pinned, now.Pinned = replaced(is.Pinned, to.Pinned)
	was.Closed, now.Closed = replaced(is.Closed, to.Closed)
	was.Answer, now.Answer = replaced(is.Answer, to.Answer)
	if to.Tags != nil && !slices.Equal(*to.Tags, *is.Tags) {
		was.Tags, now.Tags = is.Tags, to.Tags
	}
	return was, now
}

// replaced is a value and the one that takes its place, nil and nil when none
// does.
func replaced[T comparable](is, to *T) (was, now *T) {
	if to == nil || *to == *is {
		return nil, nil
	}
	return is, to
}

// answerSQL is whether the event $2 is a reply of the topic $1 that is there.
const answerSQL = `SELECT EXISTS (SELECT 1 FROM portal_thread_events e
	WHERE e.id = $2 AND e.thread_id = $1 AND e.deleted_at IS NULL AND e.event_type = '` + threads.EventTypeComment + `'
	  AND e.id <> (SELECT o.id FROM portal_thread_events o WHERE o.thread_id = $1 ORDER BY o.created_at, o.id LIMIT 1))`

// answerable refuses an answer to a topic that is closed and stays closed, and
// one that is no reply of it.
func answerable(ctx context.Context, tx *sql.Tx, topicID string, is, to Change) error {
	if to.Answer == nil {
		return nil
	}
	if *is.Closed && (to.Closed == nil || *to.Closed) {
		return threads.ErrTopicClosed
	}
	if *to.Answer == "" {
		return nil
	}
	var there bool
	if err := tx.QueryRowContext(ctx, answerSQL, topicID, *to.Answer).Scan(&there); err != nil {
		return fmt.Errorf("reading the answer of a topic: %w", err)
	}
	if !there {
		return refused(http.StatusBadRequest, "the answer is one of the replies to this topic, by its id")
	}
	return nil
}

const setSQL = `UPDATE portal_threads SET title = COALESCE($2, title), tags = COALESCE($3::text[], tags), pinned = COALESCE($4, pinned),
	answer_event_id = CASE WHEN $5::text IS NULL THEN answer_event_id ELSE NULLIF($5, '') END WHERE id = $1`

// set writes what a change holds, except whether the topic is closed.
func set(ctx context.Context, tx *sql.Tx, topicID string, to Change) error {
	var tags any
	if to.Tags != nil {
		tags = pq.Array(*to.Tags)
	}
	if _, err := tx.ExecContext(ctx, setSQL, topicID, to.Title, tags, to.Pinned, to.Answer); err != nil {
		return fmt.Errorf(errChanging, err)
	}
	return nil
}

// undoTopic is the step that takes back a change to a topic.
const undoTopic = "project-topic"

func (s *Service) registerUndo() {
	if s.cfg.Steps == nil {
		return
	}
	s.cfg.Steps.Register(undoTopic, undo.Route(http.MethodPatch, topicPath), s.mayTakeBack, s.takeBack)
}

// mayTakeBack lets whoever made the change take it back while they could make it
// now.
func (s *Service) mayTakeBack(ctx context.Context, _, _ string, before json.RawMessage) error {
	st, err := s.stepOf(ctx, before)
	if err != nil {
		return err
	}
	if st.by.may(st.topic, st.Now) != nil {
		return undo.ErrNotAllowed
	}
	return nil
}

// step is a kept change, with who asks and the topic it was made to.
type step struct {
	kept
	by    caller
	topic *threads.Thread
}

func (s *Service) stepOf(ctx context.Context, before json.RawMessage) (*step, error) {
	var st step
	err := json.Unmarshal(before, &st.kept)
	if err != nil {
		return nil, fmt.Errorf("reading how a topic was: %w", err)
	}
	if st.by, err = s.callerIn(ctx, st.Project); err != nil {
		return nil, notForThem(err)
	}
	if st.topic, err = s.topic(ctx, st.by, st.Topic); err != nil {
		return nil, notForThem(err)
	}
	return &st, nil
}

// notForThem is a refusal as undo says it.
func notForThem(err error) error {
	if _, ok := errors.AsType[*threads.RefusedError](err); ok {
		return undo.ErrNotAllowed
	}
	return err
}

// takeBack puts a topic back as it was, unless what was changed was changed again.
func (s *Service) takeBack(ctx context.Context, _, _ string, before json.RawMessage) error {
	k, err := s.stepOf(ctx, before)
	if err != nil {
		return err
	}
	err = s.locked(ctx, k.Project, k.Topic, func(tx *sql.Tx, now Change) error {
		if _, since := differing(now, k.Now); !since.none() {
			return undo.ErrChanged
		}
		if err := set(ctx, tx, k.Topic, k.Was); err != nil {
			return err
		}
		if k.Event == "" {
			return nil
		}
		if err := threads.UndoCloseTopic(ctx, tx, k.Topic, k.Event, *k.Was.Closed); err != nil {
			return fmt.Errorf("putting a topic back: %w", err)
		}
		return nil
	})
	if r, ok := undo.Request(ctx); ok {
		undo.Recorded(ctx)
		s.write.Audit(r, access.GetUser(ctx), "undo_change_topic", s.named(k.by, k.Topic), err)
	}
	return notForThem(err)
}

// remove deletes a topic with its replies.
//
// @Summary      Delete a topic
// @Description  Deletes a topic with its replies, for everyone in the project. A Lead of the project and an administrator may, and whoever started it. Its files stay in the project's Resources and the work items made from it stay. The answer's undo brings it back within 10 minutes, for whoever deleted it.
// @Tags         Projects
// @Produce      json
// @Param        id     path  string  true  "Project ID"
// @Param        topic  path  string  true  "Topic ID"
// @Success      200  {object}  Changed
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/topics/{topic} [delete]
func (s *Service) remove(w http.ResponseWriter, r *http.Request, c caller, t *threads.Thread) {
	if !c.changes(t) {
		httpjson.WriteError(w, http.StatusForbidden, "only a Lead of the project and whoever started the topic delete it")
		return
	}
	ticket, err := s.write.Delete(r.Context(), c.user, t)
	s.write.Audit(r, c.user, "delete_topic", s.named(c, t.ID), err)
	if err != nil {
		failed(w, r, "the topic could not be deleted"+tryAgain, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, Changed{Undo: ticket})
}
