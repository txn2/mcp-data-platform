package insights_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/portal/insights"
	knowledge "github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

func TestWhoIsToldOfAReviewWithTheTool(t *testing.T) {
	t.Parallel()
	decided := knowledge.DecidedInsight{
		Insight: knowledge.Insight{ID: "i1", CapturedBy: "priya@example.com", InsightText: "The amount is before tax. Add tax."},
		Status:  knowledge.StatusRejected, By: "lena@example.com", Notes: "Not since May.",
	}
	assert.Equal(t, &insights.Notice{
		To: "priya@example.com", By: "lena@example.com", ID: "i1", Name: "The amount is before tax", Status: insights.Declined, Note: "Not since May.",
	}, insights.NoticeOf(decided))
	decided.By = "Priya@Example.com"
	assert.Nil(t, insights.NoticeOf(decided), "nobody is told of their own decision")
	decided.Insight.CapturedBy = ""
	assert.Nil(t, insights.NoticeOf(decided), "nobody is known to have found it")
}
