package storedfile

import (
	"errors"
	"fmt"
)

// ErrNotFound is a reference that names no file the caller may read. A file
// they may not read and one that does not exist are the same answer in the
// same words.
var ErrNotFound = errors.New("there is no stored file you can read at that reference")

// ErrVersionGone is a version of a file the caller can read that is no longer
// kept, or never was. errors.Is finds it in a *VersionGoneError.
var ErrVersionGone = errors.New("that version of the file is no longer kept")

// VersionGoneError names the version that is gone.
type VersionGoneError struct {
	Reference string
	Version   int
}

func (e *VersionGoneError) Error() string {
	return fmt.Sprintf("version %d of %s is no longer kept", e.Version, e.Reference)
}

// Is makes a VersionGoneError an ErrVersionGone.
func (*VersionGoneError) Is(target error) bool { return target == ErrVersionGone }

// VersionWithheldError is a version of a file past the ones the caller may
// read, told the same whether or not it exists. It is an ErrNotFound.
type VersionWithheldError struct {
	Reference       string
	Version, Served int
}

func (e *VersionWithheldError) Error() string {
	return fmt.Sprintf("you are served version %d of %s, and cannot read version %d", e.Served, e.Reference, e.Version)
}

// Is makes a VersionWithheldError an ErrNotFound.
func (*VersionWithheldError) Is(target error) bool { return target == ErrNotFound }

// TooLargeError is a file larger than the caller asked for at most.
type TooLargeError struct {
	Reference   string
	Size, Limit int64
}

func (e *TooLargeError) Error() string {
	return fmt.Sprintf("%s is %d bytes, more than the %d allowed", e.Reference, e.Size, e.Limit)
}
