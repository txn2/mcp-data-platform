// Package connceiling holds the upper limits a connection's settings are saved
// with (#3476, #3477).
package connceiling

import (
	"math"
	"time"

	"github.com/txn2/mcp-data-platform/internal/cfgmap"
)

// Setting is one that is higher than a save takes.
type Setting struct {
	Key string `json:"key" example:"max_query_depth"`
	// Label is what the editor calls the setting.
	Label string `json:"label" example:"Most levels in a query"`
	// Most is the highest value a save takes, in words.
	Most string `json:"most" example:"1,000"`

	value int64
}

// limit is the most a save takes for one key: a number, or with isTime a time.
type limit struct {
	key, label, words string
	most              int64
	isTime            bool
}

func (l limit) of(cfg map[string]any) int64 {
	if l.beyond(cfg[l.key]) {
		return math.MaxInt64 // it does not fit, and would be read as another number
	}
	if l.isTime {
		return int64(cfgmap.Duration(cfg, l.key, 0))
	}
	return cfgmap.Int64(cfg, l.key, 0)
}

// beyond reports a number too large to be read as what the setting is: bytes, a
// count, or seconds that are kept as nanoseconds.
func (l limit) beyond(v any) bool {
	var n float64
	switch v := v.(type) {
	case float64:
		n = v
	case int:
		n = float64(v)
	case int64:
		n = float64(v)
	}
	if l.isTime {
		n *= float64(time.Second)
	}
	return n >= math.MaxInt64
}

// ofCalls are the limits of the calls to a web API, whatever it speaks.
var ofCalls = []limit{
	{key: "connect_timeout", label: "Longest wait for a connection", words: "1 hour", most: int64(time.Hour), isTime: true},
	{key: "call_timeout", label: "Longest call", words: "1 hour", most: int64(time.Hour), isTime: true},
	{key: "max_response_bytes", label: "Largest answer", words: "2 GB", most: 2 << 30},
}

// limits are those of each kind. They bind what is saved, not what is running:
// a connection saved with more, or set in the configuration file, works as
// before. max_concurrent_calls is not here, since no connection can have more
// than internal/connlimit's ceiling, nor max_file_mb, which
// internal/requestbody refuses past its own.
var limits = map[string][]limit{
	"api": ofCalls,
	"graphql": append([]limit{
		{key: "max_query_depth", label: "Most levels in a query", words: "1,000", most: 1000},
		{key: "namespace_depth", label: "Most parts in the name of an operation", words: "10", most: 10},
	}, ofCalls...),
}

// Over are the settings of cfg that are higher than a save takes.
func Over(kind string, cfg map[string]any) []Setting {
	over := []Setting{}
	for _, l := range limits[kind] {
		if v := l.of(cfg); v > l.most {
			over = append(over, Setting{Key: l.key, Label: l.label, Most: l.words, value: v})
		}
	}
	return over
}

// NewlyOver is the first setting of cfg that is over its limit and is not
// saved with the same value already.
func NewlyOver(kind string, cfg, saved map[string]any) (Setting, bool) {
	held := map[string]int64{}
	for _, o := range Over(kind, saved) {
		held[o.Key] = o.value
	}
	for _, o := range Over(kind, cfg) {
		if o.value != held[o.Key] {
			return o, true
		}
	}
	return Setting{}, false
}
