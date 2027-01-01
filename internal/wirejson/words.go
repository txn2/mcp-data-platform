package wirejson

import (
	stdjson "encoding/json"
	"fmt"
	"strings"
)

// Words is a list of words as the caller of a tool sends it: an array, a string
// holding the array as JSON, or one word.
type Words []string

// UnmarshalJSON reads any of the three.
func (w *Words) UnmarshalJSON(raw []byte) error {
	var one string
	if stdjson.Unmarshal(raw, &one) != nil {
		return w.list(raw)
	}
	if s := strings.TrimSpace(one); strings.HasPrefix(s, "[") {
		return w.list([]byte(s))
	} else if s != "" {
		*w = Words{s}
	}
	return nil
}

func (w *Words) list(raw []byte) error {
	if err := stdjson.Unmarshal(raw, (*[]string)(w)); err != nil {
		return fmt.Errorf("a list of words: %w", err)
	}
	return nil
}
