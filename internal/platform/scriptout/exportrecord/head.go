package exportrecord

import (
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/pkg/contenttype"
)

// Head is the start of a text output's body (#3169), which a draft shows its
// caller beside the output's shape.
type Head struct {
	Body string
	// Truncated is true when the output holds more than Body.
	Truncated bool
}

// HeadOf is the first limit bytes of data, or nil for a binary type and for
// text that does not decode. The cut falls between characters.
func HeadOf(data []byte, contentType string, limit int) *Head {
	if limit <= 0 || !contenttype.IsTextual(contentType) {
		return nil
	}
	head := Head{Body: string(data[:min(limit+utf8.UTFMax, len(data))])}.Cut(limit)
	if !utf8.ValidString(head.Body) {
		return nil
	}
	return &head
}

// Cut is h held to limit bytes, ending between characters.
func (h Head) Cut(limit int) Head {
	if len(h.Body) <= limit {
		return h
	}
	cut := max(limit, 0)
	for cut > 0 && !utf8.RuneStart(h.Body[cut]) {
		cut--
	}
	return Head{Body: h.Body[:cut], Truncated: true}
}
