package filehttp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/site/siteupload"
)

// Upload is a set of files somebody chose.
type Upload struct {
	Files []siteupload.File `json:"files"`
	// Note is what changed, for a publish.
	Note string `json:"note,omitempty"`
	// Source is the name of the folder or the .zip file, for a publish.
	Source string `json:"source,omitempty" example:"website"`
}

// digestLen is the least an entry of the list takes: the digits of its digest.
const digestLen = 64

var (
	errNoList  = errors.New("the files are no list")
	errEntries = errors.New("the list has entries that name no file")
)

// UnmarshalJSON reads an upload. A list of more entries than its length has
// room for digests is refused while it is read, so that a small request does
// not become a large one here.
func (u *Upload) UnmarshalJSON(raw []byte) error {
	type rest Upload
	in := struct {
		*rest

		Files entries `json:"files"`
	}{rest: (*rest)(u)}
	if err := json.Unmarshal(raw, &in); err != nil {
		return fmt.Errorf("reading an upload: %w", err)
	}
	u.Files = in.Files
	return nil
}

type entries []siteupload.File

// UnmarshalJSON reads the files one by one, and stops at more than the request
// has room for.
func (e *entries) UnmarshalJSON(raw []byte) error {
	*e = nil // a list named twice is the last one
	dec := json.NewDecoder(bytes.NewReader(raw))
	switch start, err := dec.Token(); {
	case err == nil && start == nil:
		return nil
	case start != json.Delim('['):
		return errNoList
	}
	for most := len(raw) / digestLen; dec.More(); {
		var f siteupload.File
		if len(*e) >= most {
			return errEntries
		}
		if err := dec.Decode(&f); err != nil {
			return fmt.Errorf("reading a file of the list: %w", err)
		}
		*e = append(*e, f)
	}
	return nil
}
