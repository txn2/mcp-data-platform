package xlsxread

import (
	"strings"

	"github.com/xuri/excelize/v2"
)

// The ISO forms a date-formatted number is read in, whatever the workbook's
// own date format says: 2027-01-15 reads the same to every reader and every
// locale, where 1/15/27 does not.
const (
	isoDate     = "yyyy-mm-dd"
	isoDateTime = "yyyy-mm-dd hh:mm:ss"
	isoTime     = "hh:mm:ss"
)

// builtInDates are Excel's built-in number formats that show a date or a time
// (ECMA-376 Part 1, 18.8.30), with the ISO form each reads in.
var builtInDates = map[int]string{
	14: isoDate, 15: isoDate, 16: isoDate, 17: isoDate, 22: isoDateTime,
	18: isoTime, 19: isoTime, 20: isoTime, 21: isoTime, 45: isoTime, 47: isoTime,
	27: isoDate, 28: isoDate, 29: isoDate, 30: isoDate, 31: isoDate, 32: isoTime, 33: isoTime, 34: isoTime, 35: isoTime, 36: isoDate,
	50: isoDate, 51: isoDate, 52: isoDate, 53: isoDate, 54: isoDate, 55: isoDate, 56: isoDate, 57: isoDate, 58: isoDate,
}

// isoDates points every cell style showing a date or a time at the ISO form
// it reads in, so the formatted value excelize reads is that form. It changes
// the workbook in memory only; the file is never written.
func isoDates(f *excelize.File) {
	if f.Styles == nil || f.Styles.CellXfs == nil {
		return
	}
	// Which styles show a date, read before a style is added: adding one
	// grows the slice being read.
	forms := map[int]string{}
	for i, xf := range f.Styles.CellXfs.Xf {
		if xf.NumFmtID != nil {
			if iso := dateForm(f, *xf.NumFmtID); iso != "" {
				forms[i] = iso
			}
		}
	}
	ids := map[string]int{}
	for i, iso := range forms {
		id, ok := ids[iso]
		if !ok {
			if id, ok = numFmtFor(f, iso); !ok {
				continue
			}
			ids[iso] = id
		}
		f.Styles.CellXfs.Xf[i].NumFmtID = &id
	}
}

// dateForm is the ISO form a number format reads in, "" for one that shows
// no date or time.
func dateForm(f *excelize.File, id int) string {
	if iso, ok := builtInDates[id]; ok {
		return iso
	}
	if f.Styles.NumFmts == nil {
		return ""
	}
	for _, nf := range f.Styles.NumFmts.NumFmt {
		if nf != nil && nf.NumFmtID == id {
			return customDateForm(nf.FormatCode)
		}
	}
	return ""
}

// customDateForm reads a format code: with its quoted text, escaped
// characters and bracketed parts ([Red], [$-409]) left out, a y or d shows a
// date, and an h or s a time. An elapsed time ([h]:mm) is left as written.
func customDateForm(code string) string {
	if strings.Contains(code, "[h]") || strings.Contains(code, "[m]") || strings.Contains(code, "[s]") {
		return ""
	}
	section, _, _ := strings.Cut(code, ";")
	plain := strings.ToLower(stripLiterals(section))
	date := strings.ContainsAny(plain, "yd")
	clock := strings.ContainsAny(plain, "hs")
	switch {
	case date && clock:
		return isoDateTime
	case date:
		return isoDate
	case clock:
		return isoTime
	}
	return ""
}

// stripLiterals leaves out a format code's quoted text, escaped characters
// and bracketed parts.
func stripLiterals(code string) string {
	var b strings.Builder
	quoted, bracket, escaped := false, false, false
	for _, r := range code {
		switch {
		case escaped:
			escaped = false
		case r == '\\' && !quoted:
			escaped = true
		case r == '"':
			quoted = !quoted
		case quoted:
		case r == '[':
			bracket = true
		case r == ']':
			bracket = false
		case !bracket:
			_, _ = b.WriteRune(r)
		}
	}
	return b.String()
}

// numFmtFor adds a style with the custom format code to the workbook in
// memory and answers the number format id it was given.
func numFmtFor(f *excelize.File, code string) (int, bool) {
	style, err := f.NewStyle(&excelize.Style{CustomNumFmt: &code})
	if err != nil || style >= len(f.Styles.CellXfs.Xf) || f.Styles.CellXfs.Xf[style].NumFmtID == nil {
		return 0, false
	}
	return *f.Styles.CellXfs.Xf[style].NumFmtID, true
}
