package notifyassigned

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/notification/notifyqueue"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyrender"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/workref"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// together is how long a notice waits for the next item of its call.
const together = 2 * time.Second

// emailsAnHour is how many notices of one person's assignments are emailed to
// another in an hour. The rest reach the Inbox only, so that no one, and no agent of
// theirs, floods a mailbox.
const emailsAnHour = 30

// work is a work item as a notice names it.
type work struct {
	id, title, reference, project, projectName string
}

const worksSQL = `
SELECT w.page_id, w.project_id, pr.name, pr.work_key, w.number, pg.title
  FROM project_work w
  JOIN projects pr ON pr.id = w.project_id
  JOIN portal_knowledge_pages pg ON pg.id = w.page_id
 WHERE w.page_id = ANY($1) AND w.kind = 'work_item'`

// worksOf reads the work items ids name, as the change leaves them.
func worksOf(ctx context.Context, tx *sql.Tx, ids []string) (map[string]work, error) {
	rows, err := tx.QueryContext(ctx, worksSQL, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("read assigned work: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]work{}
	for rows.Next() {
		var w work
		var key string
		var number int
		if err := rows.Scan(&w.id, &w.project, &w.projectName, &key, &number, &w.title); err != nil {
			return nil, fmt.Errorf("read assigned work: %w", err)
		}
		w.reference = workref.New(key, number)
		out[w.id] = w
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read assigned work: %w", err)
	}
	return out, nil
}

// takenBack reports whether an assignment gives an item back to the person that the
// same one took it from a moment ago: they had it all along.
func takenBack(ctx context.Context, tx *sql.Tx, e *projectevent.Event) (back bool, err error) {
	if e.From == "" {
		return false, nil
	}
	err = tx.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM project_events
		 WHERE subject_kind = $1 AND subject_id = $2 AND action = $3 AND actor = $4 AND from_value = $5
		   AND created_at > NOW() - INTERVAL '10 minutes')`, e.SubjectKind, e.SubjectID, e.Action, e.Actor, e.To).Scan(&back)
	if err != nil {
		return false, fmt.Errorf("read whose work was: %w", err)
	}
	return back, nil
}

// pick is the works that ids name, in their order.
func pick(works map[string]work, ids []string) []work {
	out := make([]work, 0, len(ids))
	for _, id := range ids {
		if w, ok := works[id]; ok {
			out = append(out, w)
		}
	}
	return out
}

// lock makes the changes of one call that tell the same person wait for each other,
// and is the time by the clock the Inbox goes by. Each takes it last, after the locks
// of the change itself.
func lock(ctx context.Context, tx *sql.Tx, recipient string, c call) (at time.Time, err error) {
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "assigned "+recipient+" "+c.id); err != nil {
		return at, fmt.Errorf("wait for the other assignments of a call: %w", err)
	}
	if err := tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&at); err != nil {
		return at, fmt.Errorf("read the time: %w", err)
	}
	return at, nil
}

// waiting is the notice that c queued for the same person before and that was not
// emailed yet, and whether there is one. A run of an automation can last for hours: only what the
// Inbox does not show yet is joined.
func waiting(ctx context.Context, tx *sql.Tx, n notification.Notification, c call) (before notification.Notification, found bool, err error) {
	var stored []byte
	err = tx.QueryRowContext(ctx, `
		SELECT id, payload FROM notifications
		 WHERE category = 'assigned' AND recipient = $1 AND payload #>> '{assigned,call}' = $2 AND payload ->> 'actor' = $3
		   AND status IN ('pending', 'inbox') AND (NOT $4 OR visible_at > clock_timestamp())
		 ORDER BY id DESC LIMIT 1 FOR UPDATE`, n.Recipient, c.id, n.Payload.Actor, c.run).Scan(&before.ID, &stored)
	if errors.Is(err, sql.ErrNoRows) {
		return before, false, nil
	}
	if err != nil {
		return before, false, fmt.Errorf("read the notice of a call: %w", err)
	}
	if err := json.Unmarshal(stored, &before.Payload); err != nil {
		return before, false, fmt.Errorf("read the notice of a call: %w", err)
	}
	return before, before.Payload.Assigned != nil, nil
}

// join stores what a notice says with the items that joined it, and has it wait
// again when nobody could see it yet.
func join(ctx context.Context, tx *sql.Tx, n notification.Notification) error {
	payload, err := json.Marshal(n.Payload)
	if err != nil {
		return fmt.Errorf("write the notice of a call: %w", err)
	}
	_, err = tx.ExecContext(ctx, `
		UPDATE notifications
		   SET payload = $2, subject = $3, read_at = NULL,
		       scheduled_for = CASE WHEN visible_at > clock_timestamp() AND NOT digest THEN clock_timestamp() + make_interval(secs => $4) ELSE scheduled_for END,
		       visible_at = CASE WHEN visible_at > clock_timestamp() THEN clock_timestamp() + make_interval(secs => $4) ELSE visible_at END
		 WHERE id = $1`, n.ID, payload, notifyrender.Subject(n), together.Seconds())
	if err != nil {
		return fmt.Errorf("write the notice of a call: %w", err)
	}
	return nil
}

// insert queues a notice. Past emailsAnHour it reaches the Inbox only.
func insert(ctx context.Context, tx *sql.Tx, n notification.Notification) error {
	if n.Status == notification.StatusPending {
		var emailed int
		if err := tx.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM notifications
			 WHERE category = 'assigned' AND recipient = $1 AND payload ->> 'actor' = $2 AND status <> 'inbox'
			   AND created_at > NOW() - INTERVAL '1 hour'`, n.Recipient, n.Payload.Actor).Scan(&emailed); err != nil {
			return fmt.Errorf("count the emails about assigned work: %w", err)
		}
		if emailed >= emailsAnHour {
			n.Status, n.Digest, n.ScheduledFor = notification.StatusInbox, false, time.Time{}
		}
	}
	if err := notifyqueue.EnqueueIn(ctx, tx, n); err != nil {
		return fmt.Errorf("tell of assigned work: %w", err)
	}
	return nil
}

// stillTheirs is the projects of the items among ids that the person with an address
// is still the assignee of. An item in the trash or in the archive is nobody's to do.
func (t *Teller) stillTheirs(ctx context.Context, email string, ids []string) (projects []string, err error) {
	rows, err := t.DB.QueryContext(ctx, `
		SELECT DISTINCT w.project_id
		  FROM project_work w
		  JOIN portal_knowledge_pages pg ON pg.id = w.page_id AND pg.deleted_at IS NULL
		  JOIN item_attribute_values v ON v.item_kind = 'knowledge_page' AND v.item_id = w.page_id
		       AND v.attribute_id = $3 AND v.position = 0 AND LOWER(v.text_value) = $2
		 WHERE w.page_id = ANY($1) AND w.archived_at IS NULL`, pq.Array(ids), strings.ToLower(email), worksql.Assignee)
	if err != nil {
		return nil, fmt.Errorf("read whose work is: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("read whose work is: %w", err)
		}
		projects = append(projects, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read whose work is: %w", err)
	}
	slices.Sort(projects)
	return projects, nil
}
