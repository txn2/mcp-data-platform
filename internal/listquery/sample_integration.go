//go:build integration

package listquery

import sq "github.com/Masterminds/squirrel"

// Render is the text of a statement put together at run time, for a package's
// SQLSamples: one that cannot be built is rendered as its error, which the
// gate refuses.
func Render(q sq.Sqlizer) string {
	text, _, err := q.ToSql()
	if err != nil {
		return "cannot be built: " + err.Error()
	}
	return text
}

// SampleRequest asks for the first page with words and every filter.
func (l SQL) SampleRequest() Request {
	req := Request{Query: "two words", Page: 1, PerPage: 1, Filters: map[string][]string{}}
	for name, f := range l.Filters {
		switch {
		case len(f.Fixed) > 0:
			req.Filters[name] = f.Fixed
		case f.Time != "":
			req.Filters[name] = []string{"2026-12-01..2026-12-19"}
		default:
			req.Filters[name] = []string{"x"}
		}
	}
	return req
}

// Sample renders the statement of a list with words, every filter it has in
// force and the columns, for a package's SQLSamples (#1512): one that cannot
// be built is rendered as its error, which the gate refuses.
func (l SQL) Sample(columns ...string) string {
	q, err := l.Rows(l.SampleRequest(), columns...)
	if err != nil {
		return "cannot be built: " + err.Error()
	}
	return Render(q)
}
