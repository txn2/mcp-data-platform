package webhookwire

import (
	"bytes"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// TestWarnShortDeleteDelay: a delete delay shorter than the longest query the
// platform runs is warned of at startup, and the default is not (#3037).
func TestWarnShortDeleteDelay(t *testing.T) {
	for name, c := range map[string]struct {
		delay  time.Duration
		export string
		warned bool
	}{
		"default":                        {},
		"shorter than an export":         {delay: 9 * time.Minute, warned: true},
		"as long as an export":           {delay: 10 * time.Minute},
		"exports allowed less":           {delay: 6 * time.Minute, export: "1m"},
		"shorter than a tool's query":    {delay: 4 * time.Minute, export: "1m", warned: true},
		"default, exports allowed hours": {export: "3h", warned: true},
	} {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			prev := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
			t.Cleanup(func() { slog.SetDefault(prev) })

			cfg := &platform.Config{}
			cfg.Webhooks.Compactor.DeleteDelay = c.delay
			cfg.Portal.Export.MaxTimeout = c.export
			warnShortDeleteDelay(cfg)
			if c.warned {
				assert.Contains(t, buf.String(), "webhook_delete_delay_short")
			} else {
				assert.Empty(t, buf.String())
			}
		})
	}
}
