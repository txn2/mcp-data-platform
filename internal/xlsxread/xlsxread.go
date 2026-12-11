// Package xlsxread reads an Excel workbook (.xlsx, .xlsm) a person uploaded
// into the values a reader sees (#2952): its sheets in workbook order under
// their names, hidden ones marked, each cell as Excel displays it, and the
// comments on cells.
//
// It is the one workbook reader: fetch and the content index render its
// result as text (Render), and the portal reads a sheet's rows from it through
// the file's own content route, so the same file reads the same everywhere.
//
// A workbook is untrusted input, a zip of XML any signed-in person can upload.
// Read refuses one whose zip directory declares more parts, more unzipped
// bytes or a higher compression ratio than Limits allows before anything is
// unzipped, opens it with every part held in memory (no temporary files), and
// stops at Limits.MaxCells. It never evaluates a formula (a formula reads as
// the value last saved with it), runs a macro or follows an external link:
// reading a workbook makes no request of any kind.
package xlsxread

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/xuri/excelize/v2"
)

// Limits bound what one workbook may cost to read.
type Limits struct {
	// MaxFileBytes is the largest file read at all.
	MaxFileBytes int64
	// MaxUnzipBytes is the most the parts may unzip to, all together.
	MaxUnzipBytes int64
	// MaxParts is the most parts the zip may hold.
	MaxParts int
	// MaxRatio is the most any part, or the whole, may expand by.
	MaxRatio int64
	// MaxCells is the most non-empty cells read across every sheet.
	MaxCells int
}

// DefaultLimits are the bounds the platform reads a workbook under.
var DefaultLimits = Limits{
	MaxFileBytes:  64 << 20,
	MaxUnzipBytes: 256 << 20,
	MaxParts:      10_000,
	MaxRatio:      200,
	MaxCells:      2_000_000,
}

// The reasons a workbook is not read. Each reads as the sentence a person is
// shown, and none of them carries a cell's value.
var (
	// ErrProtected is a workbook encrypted with a password.
	ErrProtected = errors.New("this workbook is protected with a password, so it cannot be shown here")
	// ErrDamaged is a file that is not a workbook Excel could open.
	ErrDamaged = errors.New("this file is damaged or is not an Excel workbook, so it cannot be shown here")
	// ErrTooLarge is a workbook past one of the limits.
	ErrTooLarge = errors.New("this workbook is larger than the viewer reads, so it cannot be shown here")
)

// tooLarge is ErrTooLarge naming the limit it passed.
func tooLarge(what string) error { return fmt.Errorf("past the %s limit: %w", what, ErrTooLarge) }

// oleMagic opens an OLE compound file: an encrypted workbook, or an old
// binary .xls.
var oleMagic = []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}

// workbookPart is the part every workbook holds.
const workbookPart = "xl/workbook.xml"

// IsWorkbook reports whether body is a zip holding a workbook part: what a
// .xlsx and a .xlsm are, whatever type they were stored under.
func IsWorkbook(body []byte) bool {
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return false
	}
	for _, f := range zr.File {
		if strings.EqualFold(f.Name, workbookPart) {
			return true
		}
	}
	return false
}

// IsProtected reports whether body is an OLE compound file: what Excel saves
// a workbook encrypted with a password as. An old binary .xls is one too, so
// a caller asks this only of a file named or typed as a workbook.
func IsProtected(body []byte) bool { return bytes.HasPrefix(body, oleMagic) }

// sem bounds how many workbooks this process reads at once: a refused file
// must not exhaust memory, and neither may several accepted ones together.
var sem = make(chan struct{}, 2)

// Read reads body under lim.
func Read(ctx context.Context, body []byte, lim Limits) (*Workbook, error) {
	if err := precheck(body, lim); err != nil {
		return nil, err
	}
	select {
	case sem <- struct{}{}:
		defer func() { <-sem }()
	case <-ctx.Done():
		return nil, fmt.Errorf("waiting to read a workbook: %w", ctx.Err())
	}
	f, err := excelize.OpenReader(bytes.NewReader(body), excelize.Options{
		// Every part in memory: a part over UnzipXMLSizeLimit would be
		// written to a temporary file, and the whole is already bounded.
		UnzipSizeLimit: lim.MaxUnzipBytes, UnzipXMLSizeLimit: lim.MaxUnzipBytes,
	})
	if err != nil {
		return nil, openFailure(err)
	}
	defer func() { _ = f.Close() }()
	isoDates(f)
	return readSheets(ctx, f, lim)
}

// openFailure reads excelize's refusal as one of the reasons above.
func openFailure(err error) error {
	switch {
	case errors.Is(err, excelize.ErrWorkbookPassword), errors.Is(err, excelize.ErrWorkbookFileFormat):
		return ErrProtected
	case strings.Contains(err.Error(), "unzip size"):
		return tooLarge("unzipped size")
	}
	return ErrDamaged
}

// precheck refuses a file the zip directory alone shows is not readable, or
// is past a limit, before a byte is unzipped.
func precheck(body []byte, lim Limits) error {
	switch {
	case int64(len(body)) > lim.MaxFileBytes:
		return tooLarge("file size")
	case IsProtected(body):
		return ErrProtected
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return ErrDamaged
	}
	if len(zr.File) > lim.MaxParts {
		return tooLarge("parts")
	}
	return partsWithin(zr.File, lim)
}

// partsWithin refuses a workbook whose parts pass a size limit, or that has
// no workbook part.
func partsWithin(files []*zip.File, lim Limits) error {
	var total uint64
	found := false
	for _, f := range files {
		found = found || strings.EqualFold(f.Name, workbookPart)
		if over(f.UncompressedSize64, lim.MaxUnzipBytes) || ratio(f) > lim.MaxRatio {
			return tooLarge("a part's size")
		}
		total += f.UncompressedSize64
	}
	if over(total, lim.MaxUnzipBytes) {
		return tooLarge("unzipped size")
	}
	if !found {
		return ErrDamaged
	}
	return nil
}

// ratio is how many times a part expands, 0 for one too small to matter: a
// tiny part's ratio says nothing about a bomb.
func ratio(f *zip.File) int64 {
	const small = 64 << 10
	if f.UncompressedSize64 < small || f.CompressedSize64 == 0 {
		return 0
	}
	q := f.UncompressedSize64 / f.CompressedSize64
	if q > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(q)
}

// over reports whether n passes limit; a negative limit admits nothing.
func over(n uint64, limit int64) bool {
	if limit < 0 {
		return true
	}
	return n > uint64(limit)
}
