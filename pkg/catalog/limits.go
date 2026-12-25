package catalog

import (
	"encoding/json"
	"fmt"
	"unicode/utf8"
)

// The longest texts a person or an agent can write, in characters.
const (
	MaxTag       = 50
	MaxFactValue = 500
	MaxNoteTitle = 200
	MaxName      = 120
)

// CheckLimits refuses a value whose text is longer than its limit (#3343). A
// text that is stored already and only stays as it is passes, so an entry
// from before the limits, or from another catalog, can still be edited around.
func CheckLimits(name AspectName, previous, next json.RawMessage) error {
	texts := limitedTexts[name]
	if texts == nil || len(next) == 0 {
		return nil
	}
	var was, now Aspects
	if err := now.Set(name, next); err != nil {
		return err
	}
	if len(previous) > 0 {
		if err := was.Set(name, previous); err != nil {
			return err
		}
	}
	old := map[string]bool{}
	for _, t := range texts(was) {
		old[t.text] = true
	}
	for _, t := range texts(now) {
		if n := utf8.RuneCountInString(t.text); n > t.max && !old[t.text] {
			return &tooLongError{what: t.what, has: n, most: t.max}
		}
	}
	return nil
}

// tooLongError is an ErrInvalidAspect in words for the person who wrote the text.
type tooLongError struct {
	what      string
	has, most int
}

func (e *tooLongError) Error() string {
	return fmt.Sprintf("%s has %d characters. It can have at most %d: %s", e.what, e.has, e.most, ErrInvalidAspect)
}

func (*tooLongError) Unwrap() error { return ErrInvalidAspect }

type limitedText struct {
	what, text string
	max        int
}

var limitedTexts = map[AspectName]func(Aspects) []limitedText{
	AspectTags: func(a Aspects) []limitedText {
		out := make([]limitedText, 0, len(a.Tags))
		for _, t := range a.Tags {
			out = append(out, limitedText{"A tag", t, MaxTag})
		}
		return out
	},
	AspectCustomProperties: func(a Aspects) []limitedText {
		out := make([]limitedText, 0, len(a.CustomProperties))
		for k, v := range a.CustomProperties {
			out = append(out, limitedText{fmt.Sprintf("The fact %q", k), v, MaxFactValue})
		}
		return out
	},
	AspectContextDocuments: func(a Aspects) []limitedText {
		out := make([]limitedText, 0, len(a.ContextDocuments))
		for _, d := range a.ContextDocuments {
			out = append(out, limitedText{"The title of a note", d.Title, MaxNoteTitle})
		}
		return out
	},
}
