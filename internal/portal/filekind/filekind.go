// Package filekind names what an asset or a file is, in the words the portal
// shows and filters by (#3349, #3354): "Table (CSV)" for text/csv. A list
// filters by the kind in its statement and a page shows the label, so both
// come from the one table here.
package filekind

import (
	"strings"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
)

// Kind is one kind of content.
type Kind struct {
	// Name is the value a filter takes.
	Name string
	// Label is what a person reads.
	Label string
	// Group is the wider kind the file manager filters by.
	Group string
	// types are the media types of the kind; one that ends in a slash is every
	// type below it.
	types []string
}

// The wider kinds of the file manager.
const (
	Pictures  = "pictures"
	Documents = "documents"
	Tables    = "tables"
	Media     = "media"
	Else      = "other"
)

var groupLabels = map[string]string{
	Pictures: "Images", Documents: "Documents", Tables: "Tables", Media: "Video and audio", Else: "Other",
}

// other is the kind of a type no kind names.
const other = "other"

// kinds are tried in order: a type of its own stands before the family it is in.
var kinds = []Kind{
	{"web", "Web page", Documents, []string{contenttype.HTML, contenttype.XHTML}},
	{"app", "Interactive page", Documents, []string{contenttype.JSX}},
	{"csv", "Table (CSV)", Tables, []string{contenttype.CSV, contenttype.TSV}},
	{"book", "Excel workbook", Tables, []string{contenttype.XLSX, contenttype.XLSM, contenttype.ODS, "application/vnd.ms-excel"}},
	{"parquet", "Data file (Parquet)", Tables, []string{contenttype.Parquet}},
	{"ndjson", "Records (NDJSON)", Tables, []string{contenttype.NDJSON}},
	{"doc", "Markdown", Documents, []string{contenttype.Markdown}},
	{"pdf", "PDF", Documents, []string{contenttype.PDF}},
	{"word", "Word document", Documents, []string{contenttype.DOCX, contenttype.ODT, "application/msword"}},
	{"slides", "Presentation", Documents, []string{contenttype.PPTX, contenttype.ODP, "application/vnd.ms-powerpoint"}},
	{"svg", "Image (SVG)", Pictures, []string{contenttype.SVG}},
	{"picture", "Image", Pictures, []string{"image/"}},
	{"chart", "Chart", Pictures, []string{contenttype.VegaLite}},
	{"diagram", "Diagram", Pictures, []string{contenttype.D2, contenttype.Graphviz}},
	{"board", "Whiteboard (Excalidraw)", Pictures, []string{contenttype.Excalidraw}},
	{"motion", "Animation (Lottie)", Media, []string{contenttype.LottieJSON, contenttype.DotLottie}},
	{"video", "Video", Media, []string{"video/"}},
	{"audio", "Audio", Media, []string{"audio/"}},
	{"json", "JSON", Else, []string{contenttype.JSON}},
	{"text", "Plain text", Documents, []string{contenttype.PlainText}},
	{"code", "Code", Else, []string{contenttype.JavaScript, contenttype.XML, contenttype.YAML, "text/"}},
}

// SQL is the expression naming the kind of the content type in column.
func SQL(column string) string { return sqlOf(column, func(k Kind) string { return k.Name }) }

// GroupSQL is the expression naming the wider kind of the type in column.
func GroupSQL(column string) string { return sqlOf(column, func(k Kind) string { return k.Group }) }

// sqlOf compares the types of their own first and the families after them,
// which is the order of kinds: a list works it out for each of its rows.
func sqlOf(column string, name func(Kind) string) string {
	var types, families strings.Builder
	for _, k := range kinds {
		for _, t := range k.types {
			if strings.HasSuffix(t, "/") {
				_, _ = families.WriteString(" WHEN starts_with(lower(" + column + "), '" + t + "') THEN '" + name(k) + "'")
			} else {
				_, _ = types.WriteString(" WHEN '" + t + "' THEN '" + name(k) + "'")
			}
		}
	}
	return "(CASE split_part(lower(" + column + "), ';', 1)" + types.String() + " ELSE CASE" + families.String() + " ELSE '" + other + "' END END)"
}

// Of is the kind of a content type, as SQL names it.
func Of(contentType string) string {
	t, _, _ := strings.Cut(strings.ToLower(contentType), ";")
	for _, k := range kinds {
		for _, given := range k.types {
			if t == given || strings.HasSuffix(given, "/") && strings.HasPrefix(t, given) {
				return k.Name
			}
		}
	}
	return other
}

// GroupOf is the wider kind of a kind's name, as GroupSQL names it.
func GroupOf(name string) string {
	for _, k := range kinds {
		if k.Name == name {
			return k.Group
		}
	}
	return Else
}

// Label is what a person reads for a kind's name.
func Label(name string) string {
	for _, k := range kinds {
		if k.Name == name {
			return k.Label
		}
	}
	return "Other file"
}

// Labels fills in what a person reads for the values of a filter by kind.
func Labels(values []listquery.Value) { relabel(values, Label) }

// GroupLabels does so for a filter by the wider kind.
func GroupLabels(values []listquery.Value) {
	relabel(values, func(name string) string { return groupLabels[name] })
}

func relabel(values []listquery.Value, of func(string) string) {
	for i := range values {
		values[i].Label = of(values[i].Value)
	}
}
