// Package desktopalerts is what Plexara Desktop alerts a person to, when it stays
// quiet, and what an alert says (#3752).
//
// The choices are a person's own, for all of their computers. Whether a
// notification is alerted to is decided here and nowhere else, twice: when the
// stream (internal/live) says that there is one, and again when the page reads it
// to show it. Both are asked as the person, by what their Inbox shows at that
// moment, so an alert never tells of something their Inbox does not.
//
// What is not alerted to is in the Inbox all the same.
package desktopalerts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// kinds is the types that can alert, in the order the settings list them, each
// with whether it does for a person who chose nothing. The rest is in the Inbox and
// in emails.
var kinds = []struct {
	name string
	on   bool
}{
	{notification.CategoryMention, true},
	{notification.CategoryChat, true},
	{notification.CategoryAssigned, true},
	{notification.CategoryComment, true},
	{notification.CategoryApproval, true},
	{notification.CategoryMessage, true},
	{notification.CategoryShare, false},
	{notification.CategoryScriptRun, false},
}

// Settings is a person's choices.
type Settings struct {
	// Kinds is the types the app alerts to.
	Kinds []string `json:"kinds" example:"mention,chat,assigned,comment,approval,message"`
	Quiet Quiet    `json:"quiet"`
	// ShowMessage is off when an alert says who wrote and not what.
	ShowMessage bool `json:"show_message" example:"true"`
}

// Quiet is the hours of every day without alerts.
type Quiet struct {
	On bool `json:"on" example:"true"`
	// From and To are times of day on the clock of Zone. From a time to an earlier
	// one is over midnight; the same time twice is no time.
	From string `json:"from" example:"19:00"`
	To   string `json:"to" example:"07:30"`
	// Zone is the time zone, as America/Chicago.
	Zone string `json:"zone" example:"America/Chicago"`
}

// Change is what a person changes: a field left out stays as it is.
type Change struct {
	Kinds       *[]string `json:"kinds"`
	Quiet       *Quiet    `json:"quiet"`
	ShowMessage *bool     `json:"show_message"`
}

const clock = "15:04"

// RefusedError is a choice that is none, in words for whoever made it.
type RefusedError struct{ Msg string }

func (e *RefusedError) Error() string { return e.Msg }

// check refuses a value the app could not go by.
func (c Change) check() error {
	if c.Kinds != nil {
		for _, k := range *c.Kinds {
			if !alertable(k) {
				return &RefusedError{fmt.Sprintf("%q is no type of notification that alerts; the types are %s", k, strings.Join(names(), ", "))}
			}
		}
	}
	if c.Quiet == nil {
		return nil
	}
	for _, at := range []string{c.Quiet.From, c.Quiet.To} {
		if t, err := time.Parse(clock, at); err != nil || t.Format(clock) != at {
			return &RefusedError{"a quiet hour is a time of day, as 19:00"}
		}
	}
	if _, err := zone(c.Quiet.Zone); err != nil {
		return err
	}
	return nil
}

// zone is the time zone called name.
func zone(name string) (*time.Location, error) {
	// The empty name and Local are the server's own to Go, which no reader is in.
	if name == "" || name == "Local" {
		return nil, &RefusedError{"name the time zone of the quiet hours, as America/Chicago"}
	}
	at, err := time.LoadLocation(name)
	if err != nil {
		return nil, &RefusedError{fmt.Sprintf("there is no time zone called %q", name)}
	}
	return at, nil
}

func names() []string {
	out := make([]string, len(kinds))
	for i, k := range kinds {
		out[i] = k.name
	}
	return out
}

func alertable(kind string) bool { return slices.Contains(names(), kind) }

// alerts reports whether s lets a notification of category alert at now.
func (s Settings) alerts(category string, now time.Time) bool {
	return slices.Contains(s.Kinds, category) && !s.Quiet.at(now)
}

// at reports whether now is in the quiet hours, by what the clock on the wall of
// their zone shows. An hour the clocks skip or repeat is so quiet or not by its
// name. A zone that this server does not know any more is quiet at no time: an
// alert too many is seen, and one that is missing is not.
func (q Quiet) at(now time.Time) bool {
	if !q.On || q.From == q.To {
		return false
	}
	at, err := zone(q.Zone)
	if err != nil {
		return false
	}
	wall := now.In(at).Format(clock)
	if q.From < q.To {
		return q.From <= wall && wall < q.To
	}
	return wall >= q.From || wall < q.To
}

// Store keeps the choices.
type Store struct{ DB *sql.DB }

const columns = `kinds, quiet_on, quiet_from, quiet_to, quiet_zone, show_message`

// Get returns the choices of a person. zoneNow is where they are now, which is the
// zone of quiet hours nobody set yet.
func (s Store) Get(ctx context.Context, person, zoneNow string) (Settings, error) {
	out, err := read(s.DB.QueryRowContext(ctx, `SELECT `+columns+` FROM notification_desktop_alerts WHERE email = $1`, person), zoneNow)
	if errors.Is(err, sql.ErrNoRows) {
		return defaults(zoneNow), nil
	}
	if err != nil {
		return Settings{}, fmt.Errorf("reading the desktop alerts of a person: %w", err)
	}
	return out, nil
}

// Set changes what c names and returns the choices as they are then.
func (s Store) Set(ctx context.Context, person, zoneNow string, c Change) (Settings, error) {
	if err := c.check(); err != nil {
		return Settings{}, err
	}
	var chosen, on, from, to, in any
	if c.Kinds != nil {
		// Each type with its answer, so that one a later release adds starts as it
		// does for everybody.
		answers := map[string]bool{}
		for _, k := range names() {
			answers[k] = slices.Contains(*c.Kinds, k)
		}
		b, err := json.Marshal(answers)
		if err != nil {
			return Settings{}, fmt.Errorf("writing the types that alert: %w", err)
		}
		chosen = string(b)
	}
	if q := c.Quiet; q != nil {
		on, from, to, in = q.On, q.From, q.To, q.Zone
	}
	// A column that is not named keeps what it holds, or its default in a new row.
	out, err := read(s.DB.QueryRowContext(ctx, `
		INSERT INTO notification_desktop_alerts AS a (email, `+columns+`)
		VALUES ($1, COALESCE($2::jsonb, '{}'), COALESCE($3, FALSE), COALESCE($4, '`+quietFrom+`'), COALESCE($5, '`+quietTo+`'), COALESCE($6, ''), COALESCE($7, TRUE))
		ON CONFLICT (email) DO UPDATE SET
			kinds = a.kinds || COALESCE($2::jsonb, '{}'), quiet_on = COALESCE($3, a.quiet_on), quiet_from = COALESCE($4, a.quiet_from),
			quiet_to = COALESCE($5, a.quiet_to), quiet_zone = COALESCE($6, a.quiet_zone), show_message = COALESCE($7, a.show_message), updated_at = NOW()
		RETURNING `+columns, person, chosen, on, from, to, in, c.ShowMessage), zoneNow)
	if err != nil {
		return Settings{}, fmt.Errorf("saving the desktop alerts of a person: %w", err)
	}
	return out, nil
}

// The quiet hours of a person who set none, which are off.
const (
	quietFrom = "19:00"
	quietTo   = "07:30"
)

func defaults(zoneNow string) Settings {
	return Settings{Kinds: chosen(nil), Quiet: Quiet{From: quietFrom, To: quietTo, Zone: usual(zoneNow)}, ShowMessage: true}
}

// usual is zoneNow, or UTC when a page did not say where it is.
func usual(zoneNow string) string {
	if _, err := zone(zoneNow); err != nil {
		return "UTC"
	}
	return zoneNow
}

// chosen is the types that alert by the answers of a person, by its default for a
// type they were not asked about.
func chosen(answers map[string]bool) []string {
	out := []string{}
	for _, k := range kinds {
		on, asked := answers[k.name]
		if !asked {
			on = k.on
		}
		if on {
			out = append(out, k.name)
		}
	}
	return out
}

func read(row *sql.Row, zoneNow string) (Settings, error) {
	var out Settings
	var raw []byte
	if err := row.Scan(&raw, &out.Quiet.On, &out.Quiet.From, &out.Quiet.To, &out.Quiet.Zone, &out.ShowMessage); err != nil {
		return Settings{}, fmt.Errorf("the choices: %w", err)
	}
	var answers map[string]bool
	if err := json.Unmarshal(raw, &answers); err != nil {
		return Settings{}, fmt.Errorf("the types that alert: %w", err)
	}
	out.Kinds = chosen(answers)
	if out.Quiet.Zone == "" {
		out.Quiet.Zone = usual(zoneNow)
	}
	return out, nil
}
