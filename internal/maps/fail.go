package maps

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/pmtiles"
)

// FailKind is why a region has no map (#3516). People are shown the kind and
// its sentence; what the source or the file storage answered stays in the log.
type FailKind string

// The kinds a failure is one of.
const (
	FailSourceSilent  FailKind = "source_silent"
	FailSourceRefused FailKind = "source_refused"
	FailSourceMissing FailKind = "source_missing"
	FailSourceChanged FailKind = "source_changed"
	FailSourceWhole   FailKind = "source_whole"
	FailNotAMap       FailKind = "not_a_map"
	FailOutside       FailKind = "outside"
	FailStorage       FailKind = "storage"
	FailFileUnread    FailKind = "file_unread"
	FailFileNotAMap   FailKind = "file_not_a_map"
	// FailOther is a failure that is none of those, and one an earlier version
	// kept in other words.
	FailOther FailKind = "other"
)

var failSentences = map[FailKind]string{
	FailSourceSilent:  "The map source did not respond. Try again later.",
	FailSourceRefused: "The map source returned an error. Try again later.",
	FailSourceMissing: "There is no map file at this URL.",
	FailSourceChanged: "The map file changed during the download. Try again.",
	FailSourceWhole:   "The map source does not support downloading part of a file, which is required for a region.",
	FailNotAMap:       "The file from the map source is not a map file (PMTiles version 3).",
	FailOutside:       "The map source has no data for this region at this level of detail.",
	FailStorage:       "The map could not be saved to the file storage. Check the connection and the bucket.",
	FailFileUnread:    "The file could not be loaded from the file storage.",
	FailFileNotAMap:   "The file is not a map file (PMTiles version 3).",
	FailOther:         "The map could not be created.",
}

// Sentence is the kind in words for a person.
func (k FailKind) Sentence() string {
	if s, ok := failSentences[k]; ok {
		return s
	}
	return failSentences[FailOther]
}

// failKindOf is the kind of a failure whose text was kept, FailOther for one
// kept by an earlier version.
func failKindOf(text string) FailKind {
	for k, s := range failSentences {
		if text == s {
			return k
		}
	}
	return FailOther
}

// logKeyError is the log attribute of a cause.
const logKeyError = "error"

// storageError is a failure of the file storage.
type storageError struct{ cause error }

func (e *storageError) Error() string { return "writing the archive to the bucket: " + e.cause.Error() }

func (e *storageError) Unwrap() error { return e.cause }

// unwritten is why an archive did not reach the bucket: the source, when
// reading it ended first and took the upload with it, else the file storage.
func unwritten(put, read error) error {
	if read != nil && !errors.Is(read, put) && !errors.Is(read, context.Canceled) {
		return read
	}
	return &storageError{put}
}

// answerError is an HTTP answer of the source that is not the file.
type answerError struct {
	what   string
	status int
}

func (e *answerError) Error() string { return e.what + ": HTTP " + strconv.Itoa(e.status) }

// FailOf is why err happened.
func FailOf(err error) FailKind {
	answer, answered := errors.AsType[*answerError](err)
	_, stored := errors.AsType[*storageError](err)
	_, unread := errors.AsType[*url.Error](err)
	_, network := errors.AsType[net.Error](err)
	switch {
	case errors.Is(err, pmtiles.ErrNoOverlap):
		return FailOutside
	case errors.Is(err, errSourceChanged):
		return FailSourceChanged
	case errors.Is(err, errNoRanges):
		return FailSourceWhole
	case stored:
		return FailStorage
	case answered:
		return failOfStatus(answer.status)
	case unread, network, errors.Is(err, context.DeadlineExceeded):
		return FailSourceSilent
	case errors.Is(err, pmtiles.ErrNotPMTiles):
		return FailNotAMap
	default:
		return FailOther
	}
}

func failOfStatus(status int) FailKind {
	if status == http.StatusNotFound || status == http.StatusGone {
		return FailSourceMissing
	}
	return FailSourceRefused
}
