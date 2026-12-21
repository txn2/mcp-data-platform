// Package storedfile is one version of a stored file, a managed resource's or
// a portal asset's, opened for a caller (#3201): what identifies the version,
// and its bytes as a stream read a block at a time.
//
// It holds the types only. internal/platform/storedread finds a file as the
// caller; a request body, a plan and a script's read hold what it found.
package storedfile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
)

// Pin identifies one version of a stored file. It is all that is ever recorded
// of a file that was sent or read: never its name, and never its bytes.
type Pin struct {
	// Reference is mcp:resource:<id> or mcp:asset:<id>, whatever form the
	// caller named the file in.
	Reference string `json:"reference" example:"mcp:resource:8c1f0b7ad1e24b6c9a53e2f7c6d4b8a1"`
	Version   int    `json:"version" example:"3"`
	Size      int64  `json:"size_bytes" example:"6100000"`
	SHA256    string `json:"sha256" example:"9f2c4187a5b0c3d2e1f4a59687b8c9d0e1f2a3b4c5d6e7f8091a2b3c4d5ee07b"`
}

// File is one version of a stored file, opened for a caller who may read it.
type File struct {
	Pin
	// Name and ContentType are the file's own.
	Name        string
	ContentType string
	// Bytes reads the version from its start, a block at a time. Every call
	// reads the same version again.
	Bytes func(ctx context.Context) io.Reader
}

// Want narrows which file is found.
type Want struct {
	// Version is an exact version, or 0 for the one the caller is served now.
	Version int
	// MaxBytes refuses a larger file with a *TooLargeError before any of it is
	// read. 0 is no limit.
	MaxBytes int64
}

// Finder finds a file by its reference or address, as the caller of ctx. The
// File it answers holds the version's hash when one is recorded; Digest
// computes one that is not.
type Finder interface {
	Find(ctx context.Context, ref string, want Want) (*File, error)
}

// Open is Find and the hash: a File whose Pin is complete.
func Open(ctx context.Context, f Finder, ref string, want Want) (*File, error) {
	file, err := f.Find(ctx, ref, want)
	if err != nil {
		return nil, err
	}
	if err := file.Digest(ctx); err != nil {
		return nil, err
	}
	return file, nil
}

// Digest completes the pin with the SHA-256 of the version's bytes, read once
// as a stream, when none was recorded for it.
func (f *File) Digest(ctx context.Context) error {
	if f.SHA256 != "" {
		return nil
	}
	h := sha256.New()
	n, err := io.Copy(h, f.Bytes(ctx))
	if err != nil {
		return fmt.Errorf("reading %s: %w", f.Reference, err)
	}
	if n != f.Size {
		return fmt.Errorf("reading %s: %w", f.Reference, sizeError(n, f.Size))
	}
	f.SHA256 = hex.EncodeToString(h.Sum(nil))
	return nil
}

// sizeError is a version whose object does not hold the bytes its record says.
func sizeError(got, want int64) error {
	return fmt.Errorf("it holds %d bytes where its record says %d", got, want)
}
