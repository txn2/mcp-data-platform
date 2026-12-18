// Package zipout writes a list of entries as one zip archive.
package zipout

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"strings"
	"time"
)

// ErrUnsafeName is wrapped by the error for an entry name that would land
// outside the folder the zip is unpacked in, or names no file.
var ErrUnsafeName = errors.New("unsafe zip entry name")

// ErrDuplicateName is wrapped by the error for two entries whose cleaned
// names are the same.
var ErrDuplicateName = errors.New("duplicate zip entry name")

// separator divides an entry name's segments.
const separator = "/"

// Entry is one file of the zip. Open is called once, when the entry is
// written, and what it returns is closed after its bytes are copied.
type Entry struct {
	Name     string
	Modified time.Time
	Open     func() (io.ReadCloser, error)
}

// CleanName is name as a zip entry: backslashes become forward slashes,
// empty and "." segments are dropped, and a name holding "..", an absolute
// path, a drive letter or a NUL byte, or naming no file, is refused.
func CleanName(name string) (string, error) {
	if strings.ContainsRune(name, 0) {
		return "", fmt.Errorf("entry %q holds a NUL byte: %w", name, ErrUnsafeName)
	}
	clean := strings.ReplaceAll(name, `\`, separator)
	if strings.HasPrefix(clean, separator) || hasDriveLetter(clean) {
		return "", fmt.Errorf("entry %q is an absolute path: %w", name, ErrUnsafeName)
	}
	segs := make([]string, 0, strings.Count(clean, separator)+1)
	for s := range strings.SplitSeq(clean, separator) {
		switch s {
		case "", ".":
			continue
		case "..":
			return "", fmt.Errorf("entry %q climbs out of its folder with \"..\": %w", name, ErrUnsafeName)
		}
		segs = append(segs, s)
	}
	if len(segs) == 0 || strings.HasSuffix(clean, separator) {
		return "", fmt.Errorf("entry %q names no file: %w", name, ErrUnsafeName)
	}
	return strings.Join(segs, separator), nil
}

// hasDriveLetter reports whether name starts with a Windows drive ("C:").
func hasDriveLetter(name string) bool {
	return len(name) >= 2 && name[1] == ':' &&
		(('a' <= name[0] && name[0] <= 'z') || ('A' <= name[0] && name[0] <= 'Z'))
}

// Write streams entries into one zip on w, in order. Every name is checked
// before the first byte is written, so a bad list writes nothing; a failure
// while an entry is copied leaves w holding a truncated zip, which the caller
// cannot take back once bytes have gone out.
func Write(ctx context.Context, w io.Writer, entries []Entry) error {
	names, err := cleanNames(entries)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(w)
	for i, e := range entries {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("zip stopped before %s: %w", names[i], err)
		}
		if err := writeEntry(ctx, zw, names[i], e); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("finishing the zip: %w", err)
	}
	return nil
}

// WriteSeq streams entries into one zip on w as they are produced, so a zip of
// any number of files never holds them all (#3153). Each name is checked as
// its entry comes, so a bad or repeated name stops the zip part way, leaving
// w holding a truncated zip; a producer whose names are checked ahead (as a
// zip link's are when it is minted) never meets that. An error the sequence
// yields stops the zip the same way.
func WriteSeq(ctx context.Context, w io.Writer, entries iter.Seq2[Entry, error]) error {
	zw := zip.NewWriter(w)
	seen := map[string]bool{}
	for e, err := range entries {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("zip stopped before %s: %w", e.Name, err)
		}
		name, err := cleanOne(e, seen)
		if err != nil {
			return err
		}
		if err := writeEntry(ctx, zw, name, e); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("finishing the zip: %w", err)
	}
	return nil
}

// cleanOne cleans one entry's name, refusing a name already in seen or an
// entry with nothing to open, and records it.
func cleanOne(e Entry, seen map[string]bool) (string, error) {
	name, err := CleanName(e.Name)
	if err != nil {
		return "", err
	}
	if seen[name] {
		return "", fmt.Errorf("two entries are named %q: %w", name, ErrDuplicateName)
	}
	if e.Open == nil {
		return "", fmt.Errorf("entry %q has nothing to open", name)
	}
	seen[name] = true
	return name, nil
}

// cleanNames cleans every entry's name and refuses a list whose names
// collide once cleaned or that has an entry with nothing to open.
func cleanNames(entries []Entry) ([]string, error) {
	names := make([]string, len(entries))
	seen := make(map[string]bool, len(entries))
	for i, e := range entries {
		name, err := cleanOne(e, seen)
		if err != nil {
			return nil, err
		}
		names[i] = name
	}
	return names, nil
}

// writeEntry copies one entry's bytes into the zip.
func writeEntry(ctx context.Context, zw *zip.Writer, name string, e Entry) error {
	modified := e.Modified
	if modified.IsZero() {
		modified = time.Now()
	}
	dst, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: modified.UTC()})
	if err != nil {
		return fmt.Errorf("adding %s to the zip: %w", name, err)
	}
	src, err := e.Open()
	if err != nil {
		return fmt.Errorf("opening %s: %w", name, err)
	}
	defer func() { _ = src.Close() }()
	if _, err := io.Copy(dst, ctxReader{ctx: ctx, r: src}); err != nil {
		return fmt.Errorf("copying %s into the zip: %w", name, err)
	}
	return nil
}

// ctxReader stops a copy when its context ends.
type ctxReader struct {
	ctx context.Context //nolint:containedctx // bounds one io.Copy
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err //nolint:wrapcheck // the copy's caller wraps it
	}
	return c.r.Read(p) //nolint:wrapcheck // passes the source's own error through
}
