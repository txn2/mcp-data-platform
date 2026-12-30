// Package duration is a length of time as a person types and reads it (#3711):
// 1h 30m, 1.5h, 90m or 1:30, kept in whole minutes and shown as 1h 30m.
//
// The portal reads what is typed by the same rule, in
// ui/src/components/attributes/duration.ts. testdata/durations.json is what
// both are held to.
package duration

import (
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// The two ways a text is not a length of time. Neither repeats what was typed.
var (
	// ErrNoUnit is a number alone, which could be hours or minutes.
	ErrNoUnit = errors.New("write 2h for hours or 2m for minutes")
	// ErrForm is anything else.
	ErrForm = errors.New("write it as 1h 30m, 1.5h, 90m or 1:30")
)

const minutesPerHour = 60

// count is a whole number, with or without commas between its thousands.
const count = `(?:\d{1,6}|\d{1,3}(?:,\d{3}){1,2})`

var (
	clockForm = regexp.MustCompile(`^(\d{1,6}):([0-5]\d)$`)
	unitsForm = regexp.MustCompile(`^(?:(` + count + `(?:\.\d{1,9})?|\.\d{1,9}) *h)? *(?:(` + count + `) *m)?$`)
	bareForm  = regexp.MustCompile(`^(?:` + count + `(?:\.\d+)?|\.\d+)$`)
)

// maxMinutes is the longest a duration is: 999,999h and the minutes typed
// beside them.
const maxMinutes = 1_000_000 * minutesPerHour

// Parse is the whole minutes a text says.
func Parse(text string) (int, error) {
	s := strings.ToLower(strings.TrimSpace(text))
	if m := clockForm.FindStringSubmatch(s); m != nil {
		return within(number(m[1])*minutesPerHour + number(m[2]))
	}
	if m := unitsForm.FindStringSubmatch(s); len(m) > 0 && m[1]+m[2] != "" {
		return within(number(m[1])*minutesPerHour + number(m[2]))
	}
	if bareForm.MatchString(s) {
		return 0, ErrNoUnit
	}
	return 0, ErrForm
}

func within(minutes float64) (int, error) {
	n := int(math.Round(minutes))
	if n >= maxMinutes {
		return 0, ErrForm
	}
	return n, nil
}

// floatBits is the size a number is read at.
const floatBits = 64

// number is a checked number, 0 for one left out.
func number(s string) float64 {
	n, _ := strconv.ParseFloat(strings.ReplaceAll(s, ",", ""), floatBits)
	return n
}

// Text is minutes as people read them: 45m, 2h, 1h 30m.
func Text(minutes int) string {
	h, m := minutes/minutesPerHour, minutes%minutesPerHour
	switch {
	case h == 0:
		return strconv.Itoa(m) + "m"
	case m == 0:
		return thousands(h) + "h"
	}
	return thousands(h) + "h " + strconv.Itoa(m) + "m"
}

const perComma = 1000

// thousands is n with commas between its thousands.
func thousands(n int) string {
	if n < perComma {
		return strconv.Itoa(n)
	}
	rest := strconv.Itoa(perComma + n%perComma)[1:]
	return thousands(n/perComma) + "," + rest
}
