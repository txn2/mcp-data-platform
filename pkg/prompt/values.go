package prompt

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

// The most characters a prompt's parts have (#3429). A tag's and the assistant
// name's limits are ValidateTags' and ValidateName's.
const (
	MaxDisplayName  = 200
	MaxDescription  = 1000
	MaxContent      = 100000
	MaxCategory     = 100
	MaxValueName    = 60
	MaxValueHelp    = 500
	MaxNote         = 300
	MaxRequestWords = 1000
	MaxRefusal      = 500
)

// ErrLimit marks a text that is longer than its field takes.
var ErrLimit = errors.New("text too long")

// limitError names the field and its limit.
type limitError struct{ msg string }

func (e *limitError) Error() string { return e.msg }

// Is makes it an ErrLimit.
func (*limitError) Is(target error) bool { return target == ErrLimit }

// Within refuses a text of more than most characters, naming its field as a
// person reads it: "The description".
func Within(field, text string, most int) error {
	if utf8.RuneCountInString(text) <= most {
		return nil
	}
	return &limitError{fmt.Sprintf("%s can have %d characters at most", field, most)}
}

// CheckLimits refuses a prompt whose texts are too long. A text before holds
// already may stay as it is: prompts older than the limits can still be edited.
// before is nil for a new prompt.
func CheckLimits(before, p *Prompt) error {
	if before == nil {
		before = &Prompt{}
	}
	for _, f := range []struct {
		field, was, is string
		most           int
	}{
		{"The name", before.DisplayName, p.DisplayName, MaxDisplayName},
		{"The description", before.Description, p.Description, MaxDescription},
		{"The text", before.Content, p.Content, MaxContent},
		{"The category", before.Category, p.Category, MaxCategory},
	} {
		if f.is == f.was {
			continue
		}
		if err := Within(f.field, f.is, f.most); err != nil {
			return err
		}
	}
	return checkValues(before.Arguments, p.Arguments)
}

func checkValues(before, values []Argument) error {
	for _, v := range values {
		if slices.Contains(before, v) {
			continue
		}
		name := Within("The name of a value", v.Name, MaxValueName)
		help := Within("What to give for “"+v.Name+"”", v.Description, MaxValueHelp)
		if name != nil && help != nil {
			return &limitError{name.Error() + "\n" + help.Error()}
		}
		if name != nil {
			return name
		}
		if help != nil {
			return help
		}
	}
	return nil
}

// Braced is content with each {name} that names one of values written {{name}}
// (#3429). Where the text has {{name}} already, {name} is text the author
// meant as it stands. A prompt sent by a tool or a page that still writes
// single braces is stored through this.
func Braced(content string, values []Argument) string {
	for _, v := range values {
		if v.Name != "" && !strings.Contains(content, "{{"+v.Name+"}}") {
			content = strings.ReplaceAll(content, "{"+v.Name+"}", "{{"+v.Name+"}}")
		}
	}
	return content
}

// Fill puts the given values into a stored prompt's text: for {{name}}, and
// for {name} where the text has no {{name}}, as an agent and a replica of the
// release before may have written it. Names are taken in order, so the answer
// is the same each time when a value holds another's name.
func Fill(content string, given map[string]string) string {
	filled := content
	for _, name := range slices.Sorted(maps.Keys(given)) {
		place := "{{" + name + "}}"
		if !strings.Contains(content, place) {
			place = "{" + name + "}"
		}
		filled = strings.ReplaceAll(filled, place, given[name])
	}
	return filled
}
