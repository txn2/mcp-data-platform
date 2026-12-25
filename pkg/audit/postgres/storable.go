package postgres

import (
	"bytes"
	"strings"
)

// replacement stands where a stored text had a character PostgreSQL does not
// take.
const replacement = "\uFFFD"

// storable replaces what a text column refuses, a NUL and a byte that is not
// UTF-8, in each string of args. A call whose caller sent one is recorded like
// any other.
func storable(args []any) []any {
	for i, arg := range args {
		if text, ok := arg.(string); ok {
			args[i] = strings.ReplaceAll(strings.ToValidUTF8(text, replacement), "\x00", replacement)
		}
	}
	return args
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
