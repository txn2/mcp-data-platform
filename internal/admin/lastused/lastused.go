// Package lastused is how the administrators' lists of keys, people, clients
// and secrets group what was used by how long ago that was (#3486).
package lastused

import "time"

// The groups, each without the ones before it.
const (
	Week    = "7d"
	Month   = "30d"
	Quarter = "90d"
	Older   = "older"
	Never   = "never"
	// Unknown is something that may have been used before uses were kept.
	Unknown = "unknown"
)

const (
	day     = 24 * time.Hour
	week    = 7 * day
	month   = 30 * day
	quarter = 90 * day
)

// Group is the group of at, which is nil for never.
func Group(at *time.Time, now time.Time) string {
	if at == nil {
		return Never
	}
	switch ago := now.Sub(*at); {
	case ago < week:
		return Week
	case ago < month:
		return Month
	case ago < quarter:
		return Quarter
	}
	return Older
}

// GroupSince is Group for something whose uses are kept from since: without a
// use, one made before that is Unknown.
func GroupSince(at *time.Time, made, since, now time.Time) string {
	if at == nil && made.Before(since) {
		return Unknown
	}
	return Group(at, now)
}

var labels = map[string]string{
	Week: "Last 7 days", Month: "Last 30 days", Quarter: "Last 90 days", Older: "More than 90 days ago", Never: "Never", Unknown: "Unknown",
}

// Label is what a person reads for a group.
func Label(group string) string { return labels[group] }

// Compare orders by the time of the last use, never first.
func Compare(a, b *time.Time) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	}
	return a.Compare(*b)
}
