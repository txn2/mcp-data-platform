package graphqlapi

import (
	"slices"
	"strings"
)

// Why a schema could not be read, for a page that says what to do about it.
const (
	readNotGiven  = "not_given"  // the API does not give out its schema
	readNoAnswer  = "no_answer"  // it did not answer, or not in time
	readFirewall  = "firewall"   // something in front of it refused the request
	readTooLarge  = "too_large"  // the answer is over the connection's limit
	readSignIn    = "sign_in"    // it did not accept the connection's sign-in
	readNoCatalog = "no_catalog" // the catalog has no schema to give
	readOther     = "other"
)

// readWords are the words that tell a failure, the first that is found
// deciding. They are the graphql toolkit's own, or the ones a server and the network
// use for it.
var readWords = []struct {
	is    string
	words []string
}{
	{readTooLarge, []string{"exceeded this connection's max_response_bytes"}},
	{readFirewall, []string{"web application firewall"}},
	{readNoAnswer, []string{"deadline exceeded", "timeout", "timed out", "connection refused", "no such host", "connection reset", "eof"}},
	{readNotGiven, []string{
		"introspection is not allowed", "introspection is disabled", "introspection has been disabled", "introspection disabled",
		"introspection queries are not allowed", "introspection query is not allowed", "__schema",
	}},
	{readSignIn, []string{"http 401", "http 403", "sign in", "signed in", "invalid_grant", "unauthorized", "unauthenticated"}},
	{readNotGiven, []string{"refused the introspection query"}},
	{readNoCatalog, []string{"catalog"}},
}

// readFailure is which of them a recorded failure is, "" for none.
func readFailure(message string) string {
	if message == "" {
		return ""
	}
	text := strings.ToLower(message)
	for _, w := range readWords {
		if slices.ContainsFunc(w.words, func(word string) bool { return strings.Contains(text, word) }) {
			return w.is
		}
	}
	return readOther
}
