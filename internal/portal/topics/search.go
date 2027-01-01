package topics

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/mdwords"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// mostFound is the most topics one search answers.
const mostFound = 50

// Found is a topic as a search finds it.
type Found struct {
	ID, ProjectID, Project string
	Title                  string
	// Excerpt is how its first message starts.
	Excerpt   string
	StartedBy string
	Closed    bool
}

// Find is the topics that hold every word of text, of the projects whoever ctx
// is for opens now, the one with the newest message first. u is the same person:
// who does not read discussions finds none.
func (s *Service) Find(ctx context.Context, u *access.User, text string, limit int) ([]Found, error) {
	checker := s.cfg.Reach.Access()
	if text == "" || !portalperm.ReadsThreads(checker.Portal(u), checker.IsAdmin(u)) {
		return nil, nil
	}
	if limit <= 0 || limit > mostFound {
		limit = mostFound
	}
	return find(ctx, s.cfg.DB, text, limit)
}

func find(ctx context.Context, db *sql.DB, text string, limit int) ([]Found, error) {
	l := everywhere(ctx)
	rows, err := l.Rows(listquery.Request{Query: text, Page: 1, PerPage: limit})
	if err != nil {
		return nil, fmt.Errorf("asking for the topics of a search: %w", err)
	}
	var out []Found
	err = l.Read(ctx, db, rows.Columns(idColumn, "t.project_id", "j.name", "t.title", "t.author_email", closed,
		"COALESCE((SELECT LEFT(e.body, "+excerptRead+")"+firstOf+"), '')"), func(rows *sql.Rows) error {
		var f Found
		if err := rows.Scan(&f.ID, &f.ProjectID, &f.Project, &f.Title, &f.StartedBy, &f.Closed, &f.Excerpt); err != nil {
			return fmt.Errorf("reading a topic: %w", err)
		}
		f.Excerpt = mdwords.Start(f.Excerpt, excerptRunes)
		out = append(out, f)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("searching topics: %w", err)
	}
	return out, nil
}

// everywhere is the topics of every project whoever ctx is for opens.
func everywhere(ctx context.Context) listquery.SQL {
	reach := sq.And{sq.Expr("t.deleted_at IS NULL")}
	if in := knowledgepage.InOpenedProject(ctx, "t.project_id"); in != nil {
		reach = append(reach, in)
	}
	return listquery.SQL{
		From: from + " JOIN projects j ON j.id = t.project_id", Reach: reach, Search: holds,
		Default: "s.last_at DESC", Tie: idColumn, Interpreted: true,
	}
}

// PagePath is where a topic opens in the portal.
func PagePath(projectID, id string) string {
	return "/projects/" + url.PathEscape(projectID) + "/discussions/" + url.PathEscape(id)
}
