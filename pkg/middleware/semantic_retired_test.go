package middleware

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/sqltables"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
)

// TestRetiredCopyReachesEveryContext: each form a table's context takes says
// that the entry was retired (#3039), the one a repeated read is cut to
// included, and none says so of a live entry.
func TestRetiredCopyReachesEveryContext(t *testing.T) {
	contexts := map[string]func(*semantic.TableContext) map[string]any{
		"full":       buildTrinoSemanticContext,
		"compact":    buildCompactSemanticContext,
		"additional": func(c *semantic.TableContext) map[string]any { return buildAdditionalTableContext(sqltables.Ref{}, c) },
	}
	retired := &semantic.RetiredCopy{RetiredAt: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC), Note: "retired"}
	for name, build := range contexts {
		t.Run(name, func(t *testing.T) {
			assert.Same(t, retired, build(&semantic.TableContext{RetiredCopy: retired})[keyRetiredCopy])
			assert.NotContains(t, build(&semantic.TableContext{}), keyRetiredCopy)
		})
	}
}
