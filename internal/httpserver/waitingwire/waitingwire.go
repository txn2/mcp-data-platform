// Package waitingwire assembles the Inbox's Waiting on you (#2907) for a
// platform: the list every source is added to as the feature that owns it is
// mounted, and the insights awaiting review, whose store only the platform
// holds.
package waitingwire

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	knowledgekit "github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

// InsightLister lists insights; knowledgekit.InsightStore implements it.
type InsightLister interface {
	List(ctx context.Context, filter knowledgekit.InsightFilter) ([]knowledgekit.Insight, int, error)
}

// New returns the list with the insight source when insights is not nil.
func New(insights InsightLister, isAdmin func([]string) bool) *waiting.Service {
	svc := waiting.New()
	if insights != nil && isAdmin != nil {
		svc.Add(InsightSource(insights, isAdmin))
	}
	return svc
}

// reviewLink is the knowledge review queue (the review alert's link).
const reviewLink = "/portal/knowledge#review"

// maxInsightTitle bounds an insight's line in the list.
const maxInsightTitle = 140

// InsightSource is the insights awaiting review, for the people who review
// them: administrators, the only people the review queue's records are
// served to today.
func InsightSource(store InsightLister, isAdmin func([]string) bool) waiting.Source {
	return waiting.From(waiting.KindInsight, func(r *http.Request, user *access.User, most int) (waiting.Found, error) {
		if !isAdmin(user.Roles) {
			return waiting.Found{}, nil
		}
		total := 0
		found, err := waiting.Newest(most, knowledgekit.MaxLimit, func(limit, offset int) (page []knowledgekit.Insight, err error) {
			page, total, err = store.List(r.Context(), knowledgekit.InsightFilter{Status: knowledgekit.StatusPending, Limit: limit, Offset: offset})
			return page, err
		})
		if err != nil {
			return waiting.Found{}, fmt.Errorf("listing insights awaiting review: %w", err)
		}
		out := make([]waiting.Entry, 0, len(found))
		for _, in := range found {
			out = append(out, waiting.Entry{
				Kind: waiting.KindInsight, ID: in.ID, Title: firstLine(in.InsightText, maxInsightTitle),
				AskedBy: in.CapturedBy, Since: in.CreatedAt, Link: reviewLink, Record: in,
			})
		}
		return waiting.Found{Entries: out, Total: total}, nil
	})
}

// firstLine is the text's first line, cut to at most n runes.
func firstLine(s string, n int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}
