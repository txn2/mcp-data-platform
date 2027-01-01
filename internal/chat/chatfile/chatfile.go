// Package chatfile is what a file of a chat between people is called, what it is, and
// how it is stored (#3603): in pieces, each encrypted for its place in the file.
package chatfile

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	// OctetStream is a file of no type that is known.
	OctetStream = "application/octet-stream"
	// piece is how much of a file is encrypted at once.
	piece   = 1 << 20
	maxName = 200
	// control is the one character beside those before the space that is not shown.
	control = 0x7f
)

// Sealer encrypts for a binding, which opening has to name again.
type Sealer interface {
	SealBound(binding, plaintext string) (string, error)
	OpenBound(binding, sealed string) (string, error)
}

// pictures are the types a page shows in place. Every other file is downloaded: one
// that a browser would run is never opened at the portal's own address.
var pictures = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}

// IsPicture reports whether a page shows a file of the type in place.
func IsPicture(mimeType string) bool { return slices.Contains(pictures, mimeType) }

// TypeOf is what a file is, by its content where it is a picture and else by its
// name.
func TypeOf(name string, data []byte) string {
	if found := http.DetectContentType(data); IsPicture(found) {
		return found
	}
	if named, _, err := mime.ParseMediaType(mime.TypeByExtension(path.Ext(name))); err == nil && !IsPicture(named) {
		return named
	}
	return OctetStream
}

// Name is a name that a file can have on any computer.
func Name(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < ' ' || r == control || strings.ContainsRune(`\/:*?"<>|`, r) || r == utf8.RuneError {
			return '-'
		}
		return r
	}, path.Base(strings.ReplaceAll(name, `\`, "/")))
	name = strings.Trim(name, " .")
	if r := []rune(name); len(r) > maxName {
		ext := []rune(path.Ext(name))
		if len(ext) > maxName/2 {
			ext = nil
		}
		name = string(r[:maxName-len(ext)]) + string(ext)
	}
	if name == "" {
		return "file"
	}
	return name
}

func piecesOf(size int) int { return (size + piece - 1) / piece }

// bound is what one piece is encrypted for: it says which of how many it is, so that
// a file with a piece missing or moved does not open.
func bound(binding string, n, of int) string { return fmt.Sprintf("%s\x00%d/%d", binding, n, of) }

// Seal reads data as it is stored for binding: each piece encrypted, one on a line.
func Seal(s Sealer, binding string, data []byte) io.Reader {
	return &sealing{seal: s, binding: binding, rest: data, of: piecesOf(len(data))}
}

type sealing struct {
	seal    Sealer
	binding string
	rest    []byte
	n, of   int
	ready   bytes.Reader
}

// Read implements io.Reader.
func (s *sealing) Read(p []byte) (int, error) {
	if s.ready.Len() == 0 {
		if s.n == s.of {
			return 0, io.EOF
		}
		next := s.rest[:min(piece, len(s.rest))]
		out, err := s.seal.SealBound(bound(s.binding, s.n, s.of), string(next))
		if err != nil {
			return 0, fmt.Errorf("encrypting a file: %w", err)
		}
		s.ready.Reset([]byte(out + "\n"))
		s.rest = s.rest[len(next):]
		s.n++
	}
	n, _ := s.ready.Read(p) // it holds something, so it does not fail
	return n, nil
}

// ErrNotWhole answers a stored file that lacks a piece or has one too many.
var ErrNotWhole = errors.New("the stored file is not whole")

// Open is the size bytes that Seal stored for binding. Nothing is answered of a file
// of which one piece does not open, or it would look like one that is whole.
func Open(s Sealer, binding string, stored []byte, size int) ([]byte, error) {
	of, n := piecesOf(size), 0
	most := min(size, len(stored))
	out := make([]byte, 0, most)
	for line := range bytes.Lines(stored) {
		part, err := s.OpenBound(bound(binding, n, of), string(bytes.TrimSuffix(line, []byte("\n"))))
		if err != nil {
			return nil, fmt.Errorf("decrypting a file: %w", err)
		}
		out = append(out, part...)
		n++
	}
	if n != of || len(out) != size {
		return nil, ErrNotWhole
	}
	return out, nil
}
