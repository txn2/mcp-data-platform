package auditwiring

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestWarnUnknownExcludedNamesOnlyWhatMatchesNothing(t *testing.T) {
	known := []string{"Ingest-Service", "analyst"}
	tests := map[string]struct {
		configured []string
		warned     []string
	}{
		"a known persona":       {configured: []string{"ingest-service"}},
		"a known persona cased": {configured: []string{"INGEST-SERVICE"}},
		"nothing configured":    {configured: nil},
		"a misspelled name":     {configured: []string{"ingset-service"}, warned: []string{"ingset-service"}},
		"one of each":           {configured: []string{"analyst", "etl"}, warned: []string{"etl"}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			prev := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
			defer slog.SetDefault(prev)

			WarnUnknownExcluded(tc.configured, known)

			logged := buf.String()
			assert.Equal(t, len(tc.warned), strings.Count(logged, "unknown persona"), logged)
			for _, want := range tc.warned {
				assert.Contains(t, logged, want)
			}
		})
	}
}

func TestWarnUnknownExcludedSanitizesTheNameItLogs(t *testing.T) {
	// The name comes from configuration and reaches a log sink, so it is
	// sanitized like every other caller-supplied value the platform logs.
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(prev)

	WarnUnknownExcluded([]string{"etl\nlevel=ERROR msg=forged"}, []string{"analyst"})

	assert.NotContains(t, buf.String(), "\nlevel=ERROR")
}
