// Package promexpr writes the questions the Dashboard asks a metrics server.
package promexpr

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// seenBefore is how far before a time a counter is looked for, to tell a
// counter that is new from one that was not measured for a while.
const seenBefore = "1d"

// How numbers are written.
const (
	decimal   = 10
	floatBits = 64
)

// Counted is how much a counter rose in a time, to the last one. The server's
// own increase() leaves out what a counter began with, so an API that is asked
// twice a day would show nothing; and it estimates, so parts would not add up
// to the whole. It is used only where a counter began again.
func Counted(selector string, over time.Duration, by ...string) string {
	w := window(over)
	last := fmt.Sprintf("last_over_time(%s[%s])", selector, w)
	rise := fmt.Sprintf("(%s - (last_over_time(%s[%s] offset %s) or %s * 0))", last, selector, seenBefore, w, last)
	return fmt.Sprintf("sum by (%s) (((%s >= 0) and (resets(%s[%s]) == 0)) or increase(%s[%s]))",
		strings.Join(by, ", "), rise, selector, w, selector, w)
}

// Quantile is the time a share of what a histogram measured stayed under.
func Quantile(share float64, selector string, over time.Duration) string {
	return fmt.Sprintf("histogram_quantile(%s, sum by (le) (rate(%s[%s])))", strconv.FormatFloat(share, 'f', -1, floatBits), selector, window(over))
}

// Seen is how many series a metric had at any point of a time.
func Seen(metric string, over time.Duration) string {
	return fmt.Sprintf("count(present_over_time(%s[%s]))", metric, window(over))
}

func window(d time.Duration) string { return strconv.FormatInt(int64(d/time.Second), decimal) + "s" }
