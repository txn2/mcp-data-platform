package logreport

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestHowMuchOfAPeriodIsClosed(t *testing.T) {
	two := []string{"a", "b"}
	for name, tc := range map[string]struct {
		from, to string
		in       []string
		upTo     map[string]string
		want     Closed
	}{
		"nothing is closed":                       {"2027-01-01", "2027-01-31", two, nil, Closed{Period: ClosedNone}},
		"only days before it are":                 {"2027-01-01", "2027-01-31", two, map[string]string{"a": "2026-12-31", "b": "2026-12-31"}, Closed{Period: ClosedNone}},
		"its last day is":                         {"2027-01-01", "2027-01-31", two, map[string]string{"a": "2027-01-31", "b": "2027-02-28"}, Closed{Period: ClosedWhole, UpTo: "2027-01-31"}},
		"all but its last day":                    {"2027-01-01", "2027-01-31", two, map[string]string{"a": "2027-01-30", "b": "2027-01-31"}, Closed{Period: ClosedPart, UpTo: "2027-01-30"}},
		"its first day alone":                     {"2027-01-01", "2027-01-31", two[:1], map[string]string{"a": "2027-01-01"}, Closed{Period: ClosedPart, UpTo: "2027-01-01"}},
		"one project's days, the other's are not": {"2027-01-01", "2027-01-31", two, map[string]string{"b": "2027-01-31"}, Closed{Period: ClosedPart}},
		"one's days before it, the other's all":   {"2027-01-01", "2027-01-31", two, map[string]string{"a": "2026-12-31", "b": "2027-01-31"}, Closed{Period: ClosedPart}},
		"it has no last day":                      {"", "", two, map[string]string{"a": "2027-01-31", "b": "2027-01-31"}, Closed{Period: ClosedPart, UpTo: "2027-01-31"}},
		"it has no first day":                     {"", "2027-01-31", two, map[string]string{"a": "2027-01-31", "b": "2027-01-31"}, Closed{Period: ClosedWhole, UpTo: "2027-01-31"}},
		"there is no project":                     {"", "2027-01-31", nil, nil, Closed{Period: ClosedNone}},
	} {
		assert.Equal(t, tc.want, closedDays(tc.from, tc.to, tc.in, tc.upTo), name)
	}
}
