package graphqlapi

import "testing"

func TestReadFailure(t *testing.T) {
	for message, want := range map[string]string{
		"": "",
		"graphql: introspecting crm: GraphQL introspection is not allowed":                       readNotGiven,
		"graphql: introspecting crm: Post \"https://x\": context deadline exceeded":              readNoAnswer,
		"the answer exceeded this connection's max_response_bytes":                               readTooLarge,
		"answered HTTP 403 with a page: a web application firewall may have refused the request": readFirewall,
		"answered HTTP 401: Unauthorized":                                                        readSignIn,
		"graphql: catalog crm-1 has no schema":                                                   readNoCatalog,
		"something else":                                                                         readOther,
	} {
		if got := readFailure(message); got != want {
			t.Errorf("readFailure(%q) = %q, want %q", message, got, want)
		}
	}
}
