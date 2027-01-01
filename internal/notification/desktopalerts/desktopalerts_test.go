package desktopalerts

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

const chicago = "America/Chicago"

func at(t *testing.T, zone, when string) time.Time {
	t.Helper()
	in, err := time.LoadLocation(zone)
	require.NoError(t, err)
	out, err := time.ParseInLocation("2006-01-02 15:04", when, in)
	require.NoError(t, err)
	return out
}

// TestQuietHours (#3752): over midnight, on the clock of the zone they were set in
// wherever the server is, and through the nights the clocks change.
func TestQuietHours(t *testing.T) {
	night := Quiet{On: true, From: "19:00", To: "07:30", Zone: chicago}
	noon := Quiet{On: true, From: "12:00", To: "13:00", Zone: chicago}
	early := Quiet{On: true, From: "02:15", To: "02:45", Zone: chicago}
	late := Quiet{On: true, From: "01:30", To: "01:45", Zone: chicago}
	for name, c := range map[string]struct {
		q     Quiet
		now   time.Time
		quiet bool
	}{
		"a minute before":              {night, at(t, chicago, "2026-12-09 18:59"), false},
		"as they begin":                {night, at(t, chicago, "2026-12-09 19:00"), true},
		"before midnight":              {night, at(t, chicago, "2026-12-09 23:59"), true},
		"at midnight":                  {night, at(t, chicago, "2026-12-10 00:00"), true},
		"the last minute":              {night, at(t, chicago, "2026-12-10 07:29"), true},
		"as they end":                  {night, at(t, chicago, "2026-12-10 07:30"), false},
		"evening there, noon here":     {night, at(t, "Pacific/Auckland", "2026-12-10 14:30"), true},
		"evening here, noon there":     {night, at(t, "Europe/Berlin", "2026-12-09 20:00"), false},
		"in the day":                   {noon, at(t, chicago, "2026-12-09 12:30"), true},
		"after them":                   {noon, at(t, chicago, "2026-12-09 13:00"), false},
		"summer time, the same clock":  {night, at(t, chicago, "2026-07-09 19:00"), true},
		"summer time, an hour before":  {night, at(t, chicago, "2026-07-09 18:00"), false},
		"the night an hour is skipped": {early, time.Date(2027, 3, 14, 8, 30, 0, 0, time.UTC), false}, // 03:30 there: 02:30 is on no clock
		"the first of a repeated hour": {late, time.Date(2026, 11, 1, 6, 35, 0, 0, time.UTC), true},   // 01:35, still summer time
		"the hour again":               {late, time.Date(2026, 11, 1, 7, 35, 0, 0, time.UTC), true},   // 01:35 once more
		"through a night of 23 hours":  {night, time.Date(2027, 3, 14, 12, 29, 0, 0, time.UTC), true}, // 07:29 summer time
		"its end":                      {night, time.Date(2027, 3, 14, 12, 30, 0, 0, time.UTC), false},
		"through a night of 25 hours":  {night, time.Date(2026, 11, 1, 13, 29, 0, 0, time.UTC), true}, // 07:29 winter time
		"its end too":                  {night, time.Date(2026, 11, 1, 13, 30, 0, 0, time.UTC), false},
		"turned off":                   {Quiet{From: "00:00", To: "23:59", Zone: chicago}, at(t, chicago, "2026-12-09 12:00"), false},
		"no time":                      {Quiet{On: true, From: "08:00", To: "08:00", Zone: chicago}, at(t, chicago, "2026-12-09 08:00"), false},
		"a zone that is gone":          {Quiet{On: true, From: "00:00", To: "23:59", Zone: "Mars/Olympus"}, at(t, chicago, "2026-12-09 12:00"), false},
	} {
		assert.Equal(t, c.quiet, c.q.at(c.now), name)
	}
}

// TestWhatAlerts: the types a person turned on, and none in the quiet hours.
func TestWhatAlerts(t *testing.T) {
	day, evening := at(t, chicago, "2026-12-09 12:00"), at(t, chicago, "2026-12-09 21:00")
	s := defaults(chicago)
	assert.Equal(t, []string{"mention", "chat", "assigned", "comment", "approval", "message"}, s.Kinds)
	assert.Equal(t, Quiet{From: "19:00", To: "07:30", Zone: chicago}, s.Quiet)
	assert.True(t, s.ShowMessage)
	for _, k := range kinds {
		assert.Equal(t, k.on, s.alerts(k.name, day), k.name)
		assert.Equal(t, k.on, s.alerts(k.name, evening), k.name)
	}
	assert.False(t, s.alerts(notification.CategoryAccount, day), "a type the settings do not name is in the Inbox and in an email")
	s.Quiet.On = true
	assert.True(t, s.alerts("mention", day))
	assert.False(t, s.alerts("mention", evening))
	assert.Equal(t, "UTC", defaults("").Quiet.Zone)
	assert.Equal(t, "UTC", defaults("nowhere").Quiet.Zone)
	assert.Equal(t, []string{"chat", "assigned", "comment", "approval", "message", "share"}, chosen(map[string]bool{"mention": false, "share": true, "gone": true}),
		"a type that was added since starts as it does for everybody")
	for _, k := range kinds {
		assert.True(t, notification.EmailCategory(k.name), "%s is a type of the notification settings", k.name)
	}
}

func TestAChoiceThatIsNone(t *testing.T) {
	for name, c := range map[string]Change{
		"a type":              {Kinds: &[]string{"mention", "account"}},
		"an hour":             {Quiet: &Quiet{From: "25:00", To: "07:00", Zone: chicago}},
		"an hour with one":    {Quiet: &Quiet{From: "7:00", To: "08:00", Zone: chicago}},
		"no hour":             {Quiet: &Quiet{From: "19:00", Zone: chicago}},
		"no zone":             {Quiet: &Quiet{From: "19:00", To: "07:00"}},
		"the server's zone":   {Quiet: &Quiet{From: "19:00", To: "07:00", Zone: "Local"}},
		"a zone that is none": {Quiet: &Quiet{From: "19:00", To: "07:00", Zone: "../../etc/passwd"}},
	} {
		_, refused := errors.AsType[*RefusedError](c.check())
		assert.True(t, refused, name)
	}
	require.NoError(t, Change{}.check())
	require.NoError(t, Change{Kinds: &[]string{}, Quiet: &Quiet{From: "19:00", To: "07:00", Zone: chicago}}.check())
}

const portal = "https://portal.example.com"

func alertsOf() *Alerts {
	return &Alerts{Portal: portal, Names: func(addresses []string) map[string]string {
		out := map[string]string{}
		for _, a := range addresses {
			if a == "dana@example.com" {
				out[a] = "Dana Park"
			}
		}
		return out
	}}
}

// TestAHiddenMessage (#3752): nothing of what was written, and no name of an item,
// is in the alert of a person who has the message hidden, whatever its type.
func TestAHiddenMessage(t *testing.T) {
	const secret = "swordfish"
	ref := &notification.AssignedWork{Items: []string{"kp1"}, Reference: secret, Project: secret, Projects: []string{"p1"}}
	for kind, category := range map[string]string{
		notification.KindMention: notification.CategoryMention, notification.KindComment: notification.CategoryComment, notification.KindApprovalRequest: notification.CategoryApproval,
		notification.KindMessage: notification.CategoryMessage, notification.KindAsset: notification.CategoryShare, notification.KindScriptRun: notification.CategoryScriptRun,
		notification.KindAssigned: notification.CategoryAssigned,
	} {
		n := notification.Notification{ID: 7, Category: category, Payload: notification.Payload{
			Kind: kind, Actor: "dana@example.com", ItemTitle: "The " + secret, Message: "Say " + secret, Link: portal + "/portal/assets/a1",
			Assigned: ref, Document: &notification.Document{Title: secret, Body: secret}, People: &notification.PeopleMessage{SenderName: "Dana Park"},
		}}
		shown, hidden := alertsOf().write(n, true), alertsOf().write(n, false)
		assert.Contains(t, shown.Title+shown.Body, secret, kind)
		assert.Equal(t, Alert{ID: "7", Title: "Dana Park", Path: "/portal/assets/a1"}, *hidden, kind)
	}
	nobody := alertsOf().write(notification.Notification{ID: 8, Category: notification.CategoryScriptRun, Payload: notification.Payload{Kind: notification.KindScriptRun, ItemTitle: secret}}, false)
	assert.Equal(t, "Automations", nobody.Title)
	assert.Empty(t, nobody.Body)
}

// TestAnAlertFitsTheApp (#3752): Plexara Desktop shows 100 characters of a title and
// 300 of a text, so both are cut here, between two words.
func TestAnAlertFitsTheApp(t *testing.T) {
	long := strings.Repeat("quarterly ", 60)
	for _, kind := range []string{notification.KindMention, notification.KindMessage, notification.KindAsset, notification.KindAssigned, notification.KindScriptRun} {
		n := notification.Notification{ID: 7, Category: notification.CategoryMention, Payload: notification.Payload{
			Kind: kind, Actor: "dana@example.com", ItemTitle: long, Message: long, Document: &notification.Document{Title: long, Body: long},
			People: &notification.PeopleMessage{SenderName: "Dana Park"}, Assigned: &notification.AssignedWork{Items: []string{"kp1"}, Reference: "WEB-12", Project: long, Projects: []string{"p1"}},
		}}
		a := alertsOf().write(n, true)
		assert.LessOrEqual(t, utf8.RuneCountInString(a.Title), 100, kind)
		assert.LessOrEqual(t, utf8.RuneCountInString(a.Body), 300, kind)
		for _, text := range []string{a.Title, a.Body} {
			if short, was := strings.CutSuffix(text, "…"); was {
				assert.True(t, strings.HasSuffix(short, "quarterly"), "%s: %s", kind, text)
			}
		}
	}
	named := alertsOf()
	named.Names = func([]string) map[string]string { return map[string]string{"dana@example.com": long} }
	hidden := named.write(notification.Notification{ID: 8, Payload: notification.Payload{Kind: notification.KindMention, Actor: "dana@example.com"}}, false)
	assert.LessOrEqual(t, utf8.RuneCountInString(hidden.Title), 100)
}

// TestAnAlertStaysInThePortal: what it opens is a page of this portal.
func TestAnAlertStaysInThePortal(t *testing.T) {
	a := alertsOf()
	for link, want := range map[string]string{
		portal + "/portal/projects/p1/work/WEB-12":          "/portal/projects/p1/work/WEB-12",
		portal + "/portal/assets/a1?v=2#thread-t1":          "/portal/assets/a1?v=2#thread-t1",
		portal + "/admin/settings":                          inboxPage,
		portal + "/portal/../api/v1/admin":                  inboxPage,
		portal + "/portal/%2e%2e/api":                       inboxPage,
		portal + ".evil.example.net/portal/x":               inboxPage,
		"https://marketing.pages.example.net/portal/x":      inboxPage,
		"javascript:alert(1)":                               inboxPage,
		"//evil.example.net/portal/":                        inboxPage,
		"":                                                  inboxPage,
		portal + "/portal/x?q=" + strings.Repeat("a", 2048): inboxPage,
	} {
		assert.Equal(t, want, a.path(link), link)
	}
	a.Portal = ""
	assert.Equal(t, inboxPage, a.path("/portal/assets/a1"))
	assert.True(t, strings.HasPrefix(inboxPage, "/portal/"))
}

// TestAnInboxThatDoesNotShowItAlertsNobody: the first question is what the Inbox of
// the person shows.
func TestAnInboxThatDoesNotShowItAlertsNobody(t *testing.T) {
	a := alertsOf()
	for name, inbox := range map[string]func() (*notification.Notification, bool, error){
		"not theirs": func() (*notification.Notification, bool, error) { return nil, false, nil },
		"read":       func() (*notification.Notification, bool, error) { return &notification.Notification{}, false, nil },
	} {
		a.Inbox = func(context.Context, string, int64) (*notification.Notification, bool, error) { return inbox() }
		got, shown, err := a.Of(t.Context(), "sam@example.com", 1)
		require.NoError(t, err)
		assert.Nil(t, got, name)
		assert.False(t, shown, name)
	}
	a.Inbox = func(context.Context, string, int64) (*notification.Notification, bool, error) {
		return nil, false, errors.New("away")
	}
	_, _, err := a.Of(t.Context(), "sam@example.com", 1)
	require.Error(t, err)
}
