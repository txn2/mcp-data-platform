// Package workref is how an epic or a work item is named: the project's key and
// a number, as in WEB-42 (#3259), or its page's id.
package workref

import (
	"strconv"
	"strings"
)

// New is a project's key and a number, as in WEB-42.
func New(key string, n int) string {
	if key == "" {
		key = "WORK"
	}
	return key + "-" + strconv.Itoa(n)
}

// Split reads WEB-42 as the key and the number; ok is false for anything
// else.
func Split(ref string) (key string, n int, ok bool) {
	ref = strings.TrimSpace(ref)
	i := strings.LastIndexByte(ref, '-')
	if i <= 0 || i == len(ref)-1 {
		return "", 0, false
	}
	for _, r := range ref[i+1:] {
		if r < '0' || r > '9' {
			return "", 0, false
		}
		n = n*decimal + int(r-'0')
		if n > maxNumber {
			return "", 0, false
		}
	}
	return strings.ToUpper(ref[:i]), n, true
}

// decimal is the base a reference's number is written in.
const decimal = 10

// MaxKeyLen is the longest project key.
const MaxKeyLen = 10

// ValidKey reports whether k is a project key: 1 to 10 capital letters and
// digits, starting with a letter.
func ValidKey(k string) bool {
	if k == "" || len(k) > MaxKeyLen || k[0] < 'A' || k[0] > 'Z' {
		return false
	}
	return strings.IndexFunc(k, notKeyRune) < 0
}

// notKeyRune reports whether r is neither a capital letter nor a digit.
func notKeyRune(r rune) bool {
	return (r < 'A' || r > 'Z') && (r < '0' || r > '9')
}

// maxNumber is the largest number a reference is read with.
const maxNumber = 1 << 30

// Quoted is a reference as an answer repeats it: one that is not in a
// reference's form is not repeated, as it may be anything.
func Quoted(ref string) string {
	if refForm(ref) {
		return `"` + ref + `"`
	}
	return "(not a reference)"
}

// maxRefLen is the longest text read as a reference or a page id.
const maxRefLen = 80

// refForm reports whether s looks like a reference or a page id.
func refForm(s string) bool {
	if s == "" || len(s) > maxRefLen {
		return false
	}
	return strings.IndexFunc(s, func(r rune) bool { return !refRune(r) }) < 0
}

// refRune reports whether r may be in a reference or a page id.
func refRune(r rune) bool {
	return r == '-' || r == '_' || ('a' <= r && r <= 'z') || ('A' <= r && r <= 'Z') || ('0' <= r && r <= '9')
}
