package filescan

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
)

const (
	// partBytes is how much of a file is held at once while it is sent.
	partBytes int64 = 4 << 20
	// maxStoredScans is how many stored files a Scanner scans at once. The
	// rest wait, so a run that asks for many large ones holds neither the
	// replica's memory nor the scanner.
	maxStoredScans = 2
)

// Failures of reading the file a scan sends.
var (
	// ErrChanged is a file that is no longer the one the scan began with.
	ErrChanged = errors.New("the file changed while it was being scanned")
	errRead    = errors.New("the file could not be read")
)

// File is a file to scan, read a part at a time.
type File struct {
	// Name names the file in the answer to one over the limit, and nowhere
	// else.
	Name string
	// Size is the file's size. A scan sends exactly that many bytes or ends
	// in an error.
	Size int64
	// Part reads length bytes of the file from offset. It fails with
	// ErrChanged when the file is no longer the one Size was read of.
	Part func(ctx context.Context, offset, length int64) ([]byte, error)
	// Unchanged fails with ErrChanged when the file is no longer the one that
	// was read. It is asked after the last part, before a file is called
	// clean; nil is a file that cannot change.
	Unchanged func(ctx context.Context) error
}

// held is a file already in memory.
func held(data []byte) File {
	return File{Size: int64(len(data)), Part: func(_ context.Context, offset, length int64) ([]byte, error) {
		return data[offset : offset+length], nil
	}}
}

// part is the part of the file at offset, whole.
func (f File) part(ctx context.Context, offset int64) ([]byte, error) {
	want := min(partBytes, f.Size-offset)
	body, err := f.Part(ctx, offset, want)
	if err != nil {
		return nil, fmt.Errorf("read for a scan: %w: %w", errRead, err)
	}
	if int64(len(body)) != want {
		return nil, fmt.Errorf("read %d bytes of %d at %d: %w", len(body), want, offset, ErrChanged)
	}
	return body, nil
}

// unchanged asks whether the file is still the one that was read.
func (f File) unchanged(ctx context.Context) error {
	if f.Unchanged == nil {
		return nil
	}
	if err := f.Unchanged(ctx); err != nil {
		return fmt.Errorf("read for a scan: %w: %w", errRead, err)
	}
	return nil
}

// ScanFile is Scan for a file too large to hold: it is read a part at a time
// as it is sent (#3197). A file over the limit is refused by its size, before
// any of it is read, in words that name both. A few files are scanned at once;
// the rest wait for as long as ctx lasts, and a file's own timeout starts when
// its turn does.
func (s *Scanner) ScanFile(ctx context.Context, source string, f File) Result {
	cfg, _, err := s.inForce(ctx)
	if err != nil {
		return s.settingsFailed(ctx, err)
	}
	if cfg.scanner() == "" {
		return Result{Verdict: VerdictError, Message: msgNotSet}
	}
	if f.Size > cfg.MaxBytes {
		res := scan(ctx, cfg, source, f)
		res.Message = fmt.Sprintf("%s is %s and this deployment scans files up to %s (Admin > Settings > Virus scanner)",
			cmp.Or(f.Name, "the file"), megabytes(f.Size, math.Ceil), megabytes(cfg.MaxBytes, math.Floor))
		return res
	}
	select {
	case s.stored <- struct{}{}:
		defer func() { <-s.stored }()
	case <-ctx.Done():
		return Result{Verdict: VerdictError, Message: msgBusy}
	}
	return scan(ctx, cfg, source, f)
}

// megabytes is a size as the Virus scanner settings count it, to a tenth of a
// MiB rounded by round, so a file just over the limit never reads as equal to
// it; one under 1 MiB is in bytes.
func megabytes(n int64, round func(float64) float64) string {
	const mib, tenths = 1 << 20, 10
	if n < mib {
		return fmt.Sprintf("%d bytes", n)
	}
	return fmt.Sprintf("%g MiB", round(float64(n)*tenths/mib)/tenths)
}
