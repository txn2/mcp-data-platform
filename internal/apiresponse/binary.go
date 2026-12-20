package apiresponse

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
)

// Binary describes a body that is not text, in place of the body itself
// (#3195): an answer carries it beside the status, the selected headers and
// body_bytes, so a caller learns what came back without its bytes.
type Binary struct {
	// ContentType is the type the body was sent as.
	ContentType string `json:"content_type" example:"image/png"`
	// SHA256 is the digest of the whole body in hexadecimal, absent when the
	// body was not read to its end.
	SHA256 string `json:"body_sha256,omitempty"`
	// AtLeast is true when reading stopped at the most one response is read,
	// so body_bytes is the least the body can hold.
	AtLeast bool `json:"body_bytes_at_least,omitempty"`
	// Note says the body was left out and how to get it.
	Note string `json:"body_note"`
}

// Count reads r to its end to learn its size and SHA-256 and holds none of
// it. Past most it stops: the size is most and the digest is "".
func Count(r io.Reader, most int64) (size int64, sum string, err error) {
	digest := sha256.New()
	size, err = io.Copy(digest, io.LimitReader(r, most))
	if err != nil {
		return size, "", fmt.Errorf("reading the response: %w", err)
	}
	if size == most {
		switch _, err := io.ReadFull(r, make([]byte, 1)); {
		case err == nil:
			return size, "", nil
		case !errors.Is(err, io.EOF):
			return size, "", fmt.Errorf("reading the response: %w", err)
		}
	}
	return size, hex.EncodeToString(digest.Sum(nil)), nil
}
