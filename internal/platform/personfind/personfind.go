// Package personfind resolves a person named in words ("Dana Reyes") to the
// user directory's entries, for every tool that takes a person: sharing an
// asset and messaging people (#3044).
package personfind

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/user"
)

// candidateLimit caps how many people a refusal lists. A name that matches
// more than this is ambiguous many times over, and the refusal only has to
// prove that.
const candidateLimit = 25

// ErrNobody is One's answer when the whole directory was read and nobody
// matches. What to do about it is the caller's to say.
var ErrNobody = errors.New("nobody in the user directory matches")

// UnclearError is One's refusal when the name does not settle on one person. Its
// text says so to the caller, and asks for an address.
type UnclearError struct{ reason string }

// Error is the refusal.
func (u *UnclearError) Error() string { return u.reason }

// Directory lists the user directory.
type Directory interface {
	List(ctx context.Context, filter user.Filter) ([]user.User, int, error)
}

// One resolves free text to the one person it names. It answers with a person
// only when every entry that could match was read: anything less would act on
// the wrong John Smith.
//
// The store matches one substring at a time against email, first name and last
// name, so a full name ("John Smith") matches no single column. The longest
// word is queried and the results are narrowed to the entries every word
// appears in, which is how a person is usually named out loud.
func One(ctx context.Context, dir Directory, query string) (user.User, error) {
	words := strings.Fields(query)
	if len(words) == 0 {
		return user.User{}, ErrNobody
	}
	page, total, err := dir.List(ctx, user.Filter{Query: longestWord(words), Limit: user.MaxListLimit})
	if err != nil {
		return user.User{}, fmt.Errorf("looking up %q in the user directory: %w", query, err)
	}
	people, cut := matchingAllWords(page, words), total > len(page)
	switch {
	case len(people) > 1:
		return user.User{}, ambiguous(query, people, cut)
	case cut:
		return user.User{}, &UnclearError{fmt.Sprintf(
			"%q matches too many people in the user directory to be sure who is meant; name the person by email address", query)}
	case len(people) == 0:
		return user.User{}, ErrNobody
	}
	return people[0], nil
}

// ambiguous is the refusal naming the candidates, so the caller names one of
// them by address. A lookup that read part of the directory, or lists part of
// what it found, reports its count as a floor.
func ambiguous(query string, people []user.User, cut bool) error {
	listed, more := describe(people), ""
	if len(listed) > candidateLimit {
		listed, cut = listed[:candidateLimit], true
	}
	if cut {
		more = " or more"
	}
	message := fmt.Sprintf("more than one person matches %q (%d%s): %s; name one of them by email address",
		query, len(listed), more, strings.Join(listed, ", "))
	return &UnclearError{message}
}

// Name is how a person is written: their name, or their address when the
// directory holds no name.
func Name(p user.User) string {
	if name := strings.TrimSpace(p.FirstName + " " + p.LastName); name != "" {
		return name
	}
	return p.Email
}

// longestWord returns the most selective word to query the directory with. The
// longest is the best available guess: a query is a substring match, so a short
// word ("de", "van") matches half the directory.
func longestWord(words []string) string {
	longest := words[0]
	for _, w := range words[1:] {
		if len(w) > len(longest) {
			longest = w
		}
	}
	return longest
}

// matchingAllWords keeps the people whose name or address contains every word
// the caller typed, so "John Smith" resolves John Smith and not John Baker.
func matchingAllWords(people []user.User, words []string) []user.User {
	matched := make([]user.User, 0, len(people))
	for _, p := range people {
		haystack := strings.ToLower(strings.Join([]string{p.FirstName, p.LastName, p.Email}, " "))
		if containsAll(haystack, words) {
			matched = append(matched, p)
		}
	}
	return matched
}

// containsAll reports whether haystack (already lower-cased) contains every
// word.
func containsAll(haystack string, words []string) bool {
	for _, w := range words {
		if !strings.Contains(haystack, strings.ToLower(w)) {
			return false
		}
	}
	return true
}

// describe renders ambiguous candidates, sorted so the same ambiguity always
// reads the same way.
func describe(people []user.User) []string {
	described := make([]string, 0, len(people))
	for _, p := range people {
		if name := Name(p); name != p.Email {
			described = append(described, fmt.Sprintf("%s <%s>", name, p.Email))
			continue
		}
		described = append(described, p.Email)
	}
	sort.Strings(described)
	return described
}
