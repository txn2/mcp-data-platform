package reachapi

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// Query parameters a view's further filters are read from (#2505).
const (
	paramContentTypes     = "content_types"
	paramCollection       = "collection"
	paramCreatedFrom      = "created_from"
	paramCreatedTo        = "created_to"
	paramUpdatedFrom      = "updated_from"
	paramUpdatedTo        = "updated_to"
	paramSourceConnection = "source_connection"
	paramSourceTarget     = "source_target"
)

// dateOnly is the day form a date bound may take.
const dateOnly = "2006-01-02"

// Narrow is a request's further filters (#2505): content_types (repeated or
// comma-separated), collection, created_from/created_to and
// updated_from/updated_to (RFC 3339 or YYYY-MM-DD; a bound that parses as
// neither is ignored), source_connection and source_target.
func Narrow(r *http.Request) portaldomain.AssetNarrow {
	return NarrowFrom(r.URL.Query())
}

// NarrowFrom reads the further filters from query values.
func NarrowFrom(q url.Values) portaldomain.AssetNarrow {
	return portaldomain.AssetNarrow{
		ContentTypes:     splitList(q[paramContentTypes]),
		CollectionID:     strings.TrimSpace(q.Get(paramCollection)),
		CreatedFrom:      ParseBound(q.Get(paramCreatedFrom)),
		CreatedTo:        ParseBound(q.Get(paramCreatedTo)),
		UpdatedFrom:      ParseBound(q.Get(paramUpdatedFrom)),
		UpdatedTo:        ParseBound(q.Get(paramUpdatedTo)),
		SourceConnection: strings.TrimSpace(q.Get(paramSourceConnection)),
		SourceTarget:     strings.TrimSpace(q.Get(paramSourceTarget)),
	}
}

// ParseBound reads a date bound: RFC 3339, or a day (midnight UTC). Blank or
// unreadable is nil.
func ParseBound(raw string) *time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339, dateOnly} {
		if t, err := time.Parse(layout, raw); err == nil {
			t = t.UTC()
			return &t
		}
	}
	return nil
}

// splitList reads a repeated or comma-separated parameter, dropping blanks.
func splitList(values []string) []string {
	var out []string
	for _, v := range values {
		for part := range strings.SplitSeq(v, ",") {
			if p := strings.TrimSpace(part); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}
