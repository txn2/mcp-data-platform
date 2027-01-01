package discussion

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/project/worksql"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// reactions are the reactions there are, in the order they are shown.
var reactions = []string{"thumbs_up", "celebrate", "heart", "smile", "eyes", "thanks"}

// reactionsOf reads the reactions to messages: for each, who gave it.
func (s *Service) reactionsOf(ctx context.Context, eventIDs []string) (map[string][]threads.Reaction, error) {
	rows, err := s.cfg.DB.QueryContext(ctx, `SELECT event_id, reaction, array_agg(email ORDER BY created_at, email)
		FROM portal_thread_reactions WHERE event_id = ANY($1) GROUP BY event_id, reaction`, pq.Array(eventIDs))
	if err != nil {
		return nil, fmt.Errorf("reading the reactions to messages: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]threads.Reaction{}
	for rows.Next() {
		var event string
		var got threads.Reaction
		if err := rows.Scan(&event, &got.Reaction, (*pq.StringArray)(&got.By)); err != nil {
			return nil, fmt.Errorf("reading a reaction to a message: %w", err)
		}
		out[event] = append(out[event], got)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the reactions to messages: %w", err)
	}
	for _, list := range out {
		slices.SortFunc(list, func(a, b threads.Reaction) int {
			return slices.Index(reactions, a.Reaction) - slices.Index(reactions, b.Reaction)
		})
	}
	return out, nil
}

// react gives or takes back the caller's reaction to a message that is still
// there, and answers every reaction to it now.
func (s *Service) react(ctx context.Context, eventID, email, reaction string, on bool) ([]threads.Reaction, error) {
	if !slices.Contains(reactions, reaction) {
		return nil, &threads.RefusedError{Status: http.StatusBadRequest, Msg: "reaction is thumbs_up, celebrate, heart, smile, eyes or thanks"}
	}
	write := `INSERT INTO portal_thread_reactions (event_id, email, reaction) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`
	if !on {
		write = `DELETE FROM portal_thread_reactions WHERE event_id = $1 AND email = $2 AND reaction = $3`
	}
	if _, err := s.cfg.DB.ExecContext(ctx, write, eventID, email, reaction); err != nil {
		return nil, fmt.Errorf("saving a reaction: %w", err)
	}
	all, err := s.reactionsOf(ctx, []string{eventID})
	if err != nil {
		return nil, err
	}
	return append([]threads.Reaction{}, all[eventID]...), nil
}

// FollowRequest is the caller's own choice about a page.
type FollowRequest struct {
	Following bool `json:"following" example:"true"`
}

// Following is who follows a page, the caller among them or not.
type Following struct {
	Following bool     `json:"following"`
	People    []string `json:"people" example:"ana@example.com"`
}

// followsSQL is everyone a page's discussion concerns, and whether they follow
// it: who made it, who is assigned to it and who wrote in it, unless they chose
// otherwise, and whoever chose to.
const followsSQL = `WITH implied AS (
	SELECT LOWER(created_email) AS email FROM portal_knowledge_pages WHERE id = $1
	UNION
	SELECT LOWER(text_value) FROM item_attribute_values
	 WHERE item_kind = 'knowledge_page' AND item_id = $1 AND attribute_id IN ('` + worksql.Assignee + `', '` + worksql.EpicOwner + `')
	UNION
	SELECT LOWER(e.author_email) FROM portal_threads t JOIN portal_thread_events e ON e.thread_id = t.id
	 WHERE t.knowledge_page_id = $1 AND t.deleted_at IS NULL AND e.deleted_at IS NULL AND e.event_type = '` + threads.EventTypeComment + `'
), chosen AS (SELECT email, following FROM portal_page_follows WHERE page_id = $1)
SELECT COALESCE(c.email, i.email) AS who, COALESCE(c.following, TRUE)
  FROM implied i FULL JOIN chosen c ON c.email = i.email
 WHERE COALESCE(c.email, i.email, '') <> '' ORDER BY who`

// follows is who follows a page and still opens it. A person who left the
// project follows nothing in it, whatever they chose. reader is the caller, who
// opens the page already.
func (s *Service) follows(ctx context.Context, pageID, reader string) ([]string, error) {
	rows, err := s.cfg.DB.QueryContext(ctx, followsSQL, pageID)
	if err != nil {
		return nil, fmt.Errorf("reading who follows a page: %w", err)
	}
	defer func() { _ = rows.Close() }()
	who := []string{}
	for rows.Next() {
		var email string
		var following bool
		if err := rows.Scan(&email, &following); err != nil {
			return nil, fmt.Errorf("reading who follows a page: %w", err)
		}
		if following && (email == reader || s.cfg.Reach.CanOpen(ctx, email, aboutPage, pageID)) {
			who = append(who, email)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading who follows a page: %w", err)
	}
	return who, nil
}

// Followers is who is told of what is written about a page of a project, and
// false for any other page, whose thread tells the people it involves. Who is
// told of a topic is decided by internal/portal/topics.
func (s *Service) Followers(ctx context.Context, pageID string) (people []string, ofProject bool, err error) {
	pg, err := s.find(ctx, pageID)
	if err != nil || pg.project == "" {
		return nil, false, err
	}
	people, err = s.follows(ctx, pageID, "")
	return people, true, err
}

// WorkAt is where the epic or the work item that a page is opens in the portal,
// "" for any other page.
func (s *Service) WorkAt(ctx context.Context, pageID string) string {
	pg, err := s.find(ctx, pageID)
	if err != nil || pg.project == "" || pg.number == 0 {
		return ""
	}
	return "/projects/" + url.PathEscape(pg.project) + "/work/" + url.PathEscape(pg.name())
}

func (s *Service) follow(ctx context.Context, pageID, email string, on bool) error {
	if _, err := s.cfg.DB.ExecContext(ctx, `INSERT INTO portal_page_follows (page_id, email, following) VALUES ($1, $2, $3)
		ON CONFLICT (page_id, email) DO UPDATE SET following = EXCLUDED.following, updated_at = NOW()`, pageID, email, on); err != nil {
		return fmt.Errorf("saving who follows a page: %w", err)
	}
	return nil
}
