package listquery

import (
	"cmp"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type thing struct {
	name, owner string
	tags        []string
	size        int
}

var things = []thing{
	{"Weekly sales", "dana", []string{"finance", "weekly"}, 3},
	{"Returns by region", "sam", []string{"finance"}, 9},
	{"Store list", "dana", nil, 1},
	{"100% cotton", "sam", []string{"stock"}, 5},
}

var thingList = Memory[thing]{
	Text: func(t thing) []string { return append([]string{t.name}, t.tags...) },
	Filters: map[string]func(thing) []string{
		"owner": func(t thing) []string { return []string{t.owner} },
		"tag":   func(t thing) []string { return t.tags },
	},
	Sorts:   map[string]func(a, b thing) int{"size": func(a, b thing) int { return cmp.Compare(a.size, b.size) }},
	Default: func(a, b thing) int { return strings.Compare(a.name, b.name) },
	Labels:  map[string]func(string) string{"owner": strings.ToUpper},
}

func ask(t *testing.T, query string, has Fields) (Request, error) {
	t.Helper()
	return Read(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/list?"+query, http.NoBody), has)
}

func names(in []thing) []string {
	out := make([]string, 0, len(in))
	for _, t := range in {
		out = append(out, t.name)
	}
	return out
}

func TestReadIsTheAddressOfAListPage(t *testing.T) {
	got, err := ask(t, "q=+sales+&f.tag=finance&f.tag=weekly&f.tag=finance&sort=-size&page=3&per_page=20&other=1", thingList.Fields())
	require.NoError(t, err)
	assert.Equal(t, Request{Query: "sales", Filters: map[string][]string{"tag": {"finance", "weekly"}}, Sort: "size", Desc: true, Page: 3, PerPage: 20, Zone: time.UTC}, got)

	plain, err := ask(t, "", thingList.Fields())
	require.NoError(t, err)
	assert.Equal(t, Request{Filters: map[string][]string{}, Page: 1, PerPage: DefaultPerPage, Zone: time.UTC}, plain)
	assert.False(t, plain.Narrowed())
}

func TestReadRefusesWhatTheListDoesNotHave(t *testing.T) {
	for query, says := range map[string]string{
		"f.shade=red":                           `no filter "shade"`,
		"sort=shade":                            `no order "shade"`,
		"page=0":                                "page is a number",
		"per_page=201":                          "per_page is a number from 1 to 200",
		"page=x":                                "page is a number",
		"q=" + strings.Repeat("a", maxSearch+1): "more than 200 characters",
		strings.Repeat("f.tag=a&", maxValues+1): "at most 100 values",
	} {
		_, err := ask(t, query, thingList.Fields())
		var refusal *RefusedError
		require.ErrorAs(t, err, &refusal, query)
		assert.Contains(t, refusal.Msg, says)
	}
}

func TestMemoryNarrowsCountsAndPages(t *testing.T) {
	req := Request{Filters: map[string][]string{"tag": {"finance"}}, Page: 1, PerPage: 50}
	rows, counts := thingList.Of(things, req)
	assert.Equal(t, []string{"Returns by region", "Weekly sales"}, names(rows))
	assert.Equal(t, 2, counts.Total)
	assert.Equal(t, 4, counts.All)
	// The chosen filter's numbers are what choosing another value would show;
	// the other filter's are within the choice.
	assert.Equal(t, []Value{{Value: "finance", Count: 2}, {Value: "stock", Count: 1}, {Value: "weekly", Count: 1}}, counts.Filters["tag"])
	assert.Equal(t, []Value{{Value: "dana", Label: "DANA", Count: 1}, {Value: "sam", Label: "SAM", Count: 1}}, counts.Filters["owner"])

	rows, _ = thingList.Of(things, Request{Sort: "size", Desc: true, Page: 2, PerPage: 3})
	assert.Equal(t, []string{"Store list"}, names(rows))
	rows, counts = thingList.Of(things, Request{Page: 9, PerPage: 3})
	assert.Empty(t, rows, "a page past the end is empty, not a failure")
	assert.Equal(t, 4, counts.Total)
}

func TestMemorySearchTakesEveryWordAndNoPattern(t *testing.T) {
	for query, want := range map[string][]string{
		"SALES weekly": {"Weekly sales"},
		"sales region": {},
		"100%":         {"100% cotton"},
		"%":            {"100% cotton"},
	} {
		rows, _ := thingList.Of(things, Request{Query: query, Page: 1, PerPage: 50})
		assert.Equal(t, want, names(rows), query)
	}
}

func TestAChosenValueWithNothingStaysListed(t *testing.T) {
	_, counts := thingList.Of(things, Request{Filters: map[string][]string{"owner": {"gone"}}, Page: 1, PerPage: 50})
	assert.Contains(t, counts.Filters["owner"], Value{Value: "gone", Label: "GONE", Count: 0})
	assert.Zero(t, counts.Total)
}

func TestAListThatDoesNotSayWhoSeesItIsRefused(t *testing.T) {
	_, err := SQL{From: "things"}.Rows(Request{Page: 1, PerPage: 1}, "name")
	require.ErrorContains(t, err, "does not say who may see it")
}

// The clocks of Berlin go back on October 25, 2026, so that week has an hour
// more than seven times 24, and near midnight the caller's day is not UTC's.
func TestAWeekIsSevenDaysAcrossAClockChange(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	got, err := Within("7d", berlin, time.Date(2026, 10, 27, 23, 30, 0, 0, time.UTC))
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 10, 22, 0, 0, 0, 0, berlin), got.From)
}

func TestDaysAreThoseOfTheCaller(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	for value, want := range map[string]Period{
		"24h":                    {From: now.Add(-24 * time.Hour)},
		"1d":                     {From: time.Date(2026, 12, 24, 0, 0, 0, 0, berlin)},
		"7d":                     {From: time.Date(2026, 12, 18, 0, 0, 0, 0, berlin)},
		"2026-12-01..2026-12-02": {From: time.Date(2026, 12, 1, 0, 0, 0, 0, berlin), To: time.Date(2026, 12, 3, 0, 0, 0, 0, berlin)},
		"2026-12-02..2026-12-01": {From: time.Date(2026, 12, 1, 0, 0, 0, 0, berlin), To: time.Date(2026, 12, 3, 0, 0, 0, 0, berlin)},
		"2026-12-01..":           {From: time.Date(2026, 12, 1, 0, 0, 0, 0, berlin)},
		"..2026-12-01":           {To: time.Date(2026, 12, 2, 0, 0, 0, 0, berlin)},
	} {
		got, err := Within(value, berlin, now)
		require.NoError(t, err, value)
		assert.Equal(t, want, got, value)
	}
	hour, err := Within("2026-12-24T14:00:00+01:00..2026-12-24T14:00:00.000Z", berlin, now)
	require.NoError(t, err)
	assert.True(t, hour.Holds(time.Date(2026, 12, 24, 13, 0, 0, 0, time.UTC)))
	assert.False(t, hour.Holds(time.Date(2026, 12, 24, 12, 59, 59, 0, time.UTC)))
	assert.False(t, hour.Holds(time.Date(2026, 12, 24, 14, 0, 0, 0, time.UTC)), "the end is not included")
	timed := Memory[time.Time]{Times: map[string]func(time.Time) time.Time{"when": func(x time.Time) time.Time { return x }}, Default: time.Time.Compare}
	for _, bad := range []string{
		"f.when=soon", "f.when=07d", "f.when=0d", "f.when=..", "f.when=2026-13-01..",
		"f.when=2026-12-24T14:00:00Z..", "f.when=2026-12-24T14:00..2026-12-24T15:00", "f.when=2026-12-24..2026-12-24T15:00:00Z", "f.when=2026-12-24T14:00:00Z",
		"f.when=2026-12-24T14:00:00Z..2026-12-24T14:00:00Z", "f.when=2026-12-24T15:00:00Z..2026-12-24T14:00:00Z", "f.when=2026-12-24T14:00:00+01:00..2026-12-24T15:00:00+01:00", "tz=Mars/Base", "tz=Local",
	} {
		_, err := ask(t, bad, timed.Fields())
		var refusal *RefusedError
		require.ErrorAs(t, err, &refusal, bad)
	}
	items := []time.Time{time.Now().Add(-time.Minute), time.Now().Add(-5 * time.Hour), time.Now().Add(-900 * time.Hour), {}}
	req, err := ask(t, "f.when=24h", timed.Fields())
	require.NoError(t, err)
	found, counts := timed.Of(items, req)
	assert.Len(t, found, 2)
	assert.ElementsMatch(t, []Value{{Value: "1h", Count: 1}, {Value: "24h", Count: 2}, {Value: "7d", Count: 2}}, counts.Filters["when"])
}

// TestJSONList: a column that holds no list opens as an empty one (#3763).
func TestJSONList(t *testing.T) {
	assert.Equal(t, "CASE WHEN jsonb_typeof(a.tags) = 'array' THEN a.tags ELSE '[]'::jsonb END", JSONList("a.tags"))
}
