package threads

import (
	"regexp"
	"slices"
	"strings"
)

// The pictures that stand in the text of a message (#3731): a picture is a file
// of the message, and the text names it by its reference,
// ![front desk](mcp:resource:3f0c).

// picture is one that names a resource. A picture at another address is part
// of the text and no file.
var picture = regexp.MustCompile(`!\[([^\]\n]*)\]\(mcp:resource:([\w-]+)\)`)

// PlacedFiles is the resources a text shows, each once and in its order.
func PlacedFiles(body string) []string {
	out := []string{}
	for _, m := range picture.FindAllStringSubmatch(body, -1) {
		if !slices.Contains(out, m[2]) {
			out = append(out, m[2])
		}
	}
	return out
}

// Placed is the resources the message's text shows.
func (m Attaching) Placed() []string { return PlacedFiles(m.Body) }

// WithFilesMoved is a text whose pictures name the resources that took the place of
// the ones in to.
func WithFilesMoved(body string, to map[string]string) string {
	return picture.ReplaceAllStringFunc(body, func(token string) string {
		id := picture.FindStringSubmatch(token)[2]
		if now := to[id]; now != "" {
			return strings.TrimSuffix(token, id+")") + now + ")"
		}
		return token
	})
}

// WithFileNames is a text with each picture said by its name, for a line that shows how
// a message begins.
func WithFileNames(body string) string { return picture.ReplaceAllString(body, "$1") }

// apart is the empty lines a picture leaves behind.
var apart = regexp.MustCompile(`\n(?:[ \t]*\n){2,}`)

// WithoutFiles is a text without its pictures, for a notice, which names them with
// the message's other files.
func WithoutFiles(body string) string {
	if !picture.MatchString(body) {
		return body
	}
	return strings.TrimSpace(apart.ReplaceAllString(picture.ReplaceAllString(body, ""), "\n\n"))
}
