// Package storable makes what callers send into text PostgreSQL stores.
package storable

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/lib/pq"
)

// replacement stands where a stored text had a character PostgreSQL does not
// take.
const replacement = "\uFFFD"

// Args replaces what PostgreSQL refuses in the text of args, a NUL and a
// byte that is not UTF-8: in a string, in each string of a []string, which it
// makes an array, and in a json.RawMessage. A record of what a caller sent is
// then stored whatever the caller sent. It changes args and returns it.
func Args(args []any) []any {
	for i, arg := range args {
		switch v := arg.(type) {
		case string:
			args[i] = storableText(v)
		case []string:
			args[i] = storableArray(v)
		case json.RawMessage:
			args[i] = storableJSON(v)
		}
	}
	return args
}

func storableText(text string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(text, replacement), "\x00", replacement)
}

func storableArray(texts []string) any {
	if texts == nil {
		return pq.Array(texts)
	}
	out := make([]string, len(texts))
	for i, text := range texts {
		out[i] = storableText(text)
	}
	return pq.Array(out)
}

// storableJSON replaces each escaped NUL in encoded JSON, which a jsonb column
// refuses in a value and in a key. An escaped backslash before "u0000" is the
// text itself and stays.
func storableJSON(doc []byte) []byte {
	const escaped, backslash = `\u0000`, `\\`
	if !bytes.Contains(doc, []byte(escaped)) {
		return doc
	}
	parts := bytes.Split(doc, []byte(backslash))
	for i, part := range parts {
		parts[i] = bytes.ReplaceAll(part, []byte(escaped), []byte(replacement))
	}
	return bytes.Join(parts, []byte(backslash))
}
