package settingfacts

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/notification/notifysend/mailfail"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyworker"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// Email is what became of the emails of the last 7 days.
type Email struct {
	Sent     int        `json:"sent" example:"38"`
	LastSent *time.Time `json:"last_sent_at,omitempty"`
	// NotSent are those given up on.
	NotSent     int        `json:"not_sent" example:"4"`
	LastNotSent *time.Time `json:"last_not_sent_at,omitempty"`
	// NotSentInARow is how many of the newest emails were not sent, none sent
	// after them.
	NotSentInARow int `json:"not_sent_in_a_row" example:"4"`
	// Failure and Reason are why the newest one was not sent.
	Failure mailfail.Kind `json:"failure,omitempty" example:"sign_in"`
	Reason  string        `json:"reason,omitempty" example:"The mail server refused the sign-in name or the password."`
	// Waiting are the emails that wait to be sent. While email is turned off
	// they are dropped after KeptDays.
	Waiting  int `json:"waiting" example:"12"`
	Attempts int `json:"attempts" example:"5"`
	KeptDays int `json:"kept_days" example:"7"`
	// PasswordChangedAt and PasswordChangedBy are the last save that set the
	// mail server's password.
	PasswordChangedAt *time.Time `json:"password_changed_at,omitempty"`
	PasswordChangedBy string     `json:"password_changed_by,omitempty"`
}

// emails is the notifications that leave as email: a person's, and those of a
// channel that is an email list.
const emails = `notifications n LEFT JOIN notification_channels c ON c.name = n.channel
	WHERE (COALESCE(n.channel, '') = '' OR c.kind = 'email')`

// Email counts the emails.
func (f Facts) Email(ctx context.Context) (Email, error) {
	out := Email{Attempts: notifyworker.DefaultMaxAttempts, KeptDays: int(notifyworker.DefaultPendingTTL.Hours() / 24)}
	var sent, failed, changed sql.NullTime
	var text, by string
	err := f.one(ctx, "the emails of 7 days", `
		WITH mail AS (SELECT n.status, n.last_error, n.sent_at, n.created_at, n.id FROM `+emails+` AND n.created_at >= $1),
		     last AS (SELECT MAX(created_at) FILTER (WHERE status = 'sent') AS sent FROM mail),
		     pw AS (SELECT changed_at, COALESCE(changed_by, '') AS changed_by FROM config_changelog
		             WHERE kind = 'setting' AND key = 'smtp' AND 'password' = ANY(fields) ORDER BY id DESC LIMIT 1)
		SELECT COUNT(*) FILTER (WHERE status = 'sent'), MAX(sent_at) FILTER (WHERE status = 'sent'),
		       COUNT(*) FILTER (WHERE status = 'failed'), MAX(created_at) FILTER (WHERE status = 'failed'),
		       COUNT(*) FILTER (WHERE status = 'failed' AND created_at > COALESCE((SELECT sent FROM last), '-infinity')),
		       COALESCE((ARRAY_AGG(last_error ORDER BY created_at DESC, id DESC) FILTER (WHERE status = 'failed'))[1], ''),
		       (SELECT COUNT(*) FROM `+emails+` AND n.status IN ('pending', 'sending')),
		       (SELECT changed_at FROM pw), COALESCE((SELECT changed_by FROM pw), '')
		  FROM mail`, []any{f.now().Add(-week)},
		&out.Sent, &sent, &out.NotSent, &failed, &out.NotSentInARow, &text, &out.Waiting, &changed, &by)
	if err != nil {
		return Email{}, err
	}
	out.LastSent, out.LastNotSent = timeOf(sent), timeOf(failed)
	out.PasswordChangedAt, out.PasswordChangedBy = timeOf(changed), by
	if out.NotSent > 0 {
		out.Failure = mailfail.Of(text)
		out.Reason = out.Failure.Sentence()
	}
	return out, nil
}

// Channel is what one channel did lately, and what posts to it.
type Channel struct {
	Name          string     `json:"name" example:"store-ops"`
	LastDelivered *time.Time `json:"last_delivered_at,omitempty"`
	// SentLastHour is counted against the channel's own hourly limit.
	SentLastHour int `json:"sent_last_hour" example:"4"`
	Waiting      int `json:"waiting" example:"0"`
	HeldBack     int `json:"held_back" example:"3"`
	// NotDelivered is set when the newest message that has an end failed.
	NotDelivered *NotDelivered `json:"not_delivered,omitempty"`
	// UsedBy is what names it: sections of Settings, and the automations that
	// posted to it in the last 30 days.
	UsedBy []Use `json:"used_by"`
}

// NotDelivered is why a channel's newest message did not arrive.
type NotDelivered struct {
	At     time.Time `json:"at"`
	Reason string    `json:"reason" example:"upstream answered HTTP 200: not_in_channel"`
}

// Use is one thing that uses another.
type Use struct {
	Kind string `json:"kind" enums:"setting,script,endpoint,site,application" example:"setting"`
	ID   string `json:"id" example:"script_run_alert"`
	Name string `json:"name,omitempty" example:"Run failures"`
}

const activity = `
	WITH n AS (SELECT channel, status, last_error, sent_at, created_at, id FROM notifications WHERE channel <> ''),
	     last AS (SELECT DISTINCT ON (channel) channel, status, last_error, created_at FROM n
	               WHERE status IN ('sent', 'failed') OR last_error <> '' ORDER BY channel, created_at DESC, id DESC),
	     held AS (SELECT channel, SUM(suppressed) AS n FROM notification_channel_keys GROUP BY channel)
	SELECT c.name, MAX(n.sent_at) FILTER (WHERE n.status = 'sent'),
	       COUNT(DISTINCT n.created_at) FILTER (WHERE n.created_at > $1),
	       COUNT(*) FILTER (WHERE n.status IN ('pending', 'sending')), COALESCE(MAX(held.n), 0),
	       MAX(last.created_at) FILTER (WHERE last.last_error <> ''), COALESCE(MAX(last.last_error), ''), c.kind
	  FROM notification_channels c LEFT JOIN n ON n.channel = c.name
	  LEFT JOIN last ON last.channel = c.name LEFT JOIN held ON held.channel = c.name
	 GROUP BY c.name, c.kind ORDER BY c.name`

// Channels reads every channel's activity and what uses it, in two reads
// however many channels there are.
func (f Facts) Channels(ctx context.Context) ([]Channel, error) {
	out, err := each(ctx, f.on("the channels' activity"), activity, func(r *sql.Rows, c *Channel) error {
		var delivered, failed sql.NullTime
		var reason, kind string
		if err := r.Scan(&c.Name, &delivered, &c.SentLastHour, &c.Waiting, &c.HeldBack, &failed, &reason, &kind); err != nil {
			return fmt.Errorf("a channel: %w", err)
		}
		c.LastDelivered, c.UsedBy = timeOf(delivered), []Use{}
		if kind == notification.ChannelKindEmail {
			reason = mailfail.Of(reason).Sentence()
		}
		if failed.Valid {
			c.NotDelivered = &NotDelivered{At: failed.Time.UTC(), Reason: reason}
		}
		return nil
	}, f.now().Add(-time.Hour))
	if err != nil {
		return nil, err
	}
	uses, err := f.channelUses(ctx)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if u := uses[out[i].Name]; u != nil {
			out[i].UsedBy = u
		}
	}
	return out, nil
}

// channelUses is the sections and automations that name each channel.
func (f Facts) channelUses(ctx context.Context) (map[string][]Use, error) {
	type named struct {
		channel string
		use     Use
	}
	found, err := each(ctx, f.on("what uses the channels"), `
		SELECT channel, 'setting', section, ''
		  FROM platform_settings, jsonb_array_elements_text(
		       CASE WHEN jsonb_typeof(value->'recipients'->'channels') = 'array' THEN value->'recipients'->'channels' ELSE '[]' END) AS channel
		UNION ALL
		SELECT DISTINCT n.channel, 'script', s.id::text, COALESCE(NULLIF(s.display_name, ''), s.name)
		  FROM notifications n JOIN scripts s ON n.payload->'document'->'source'->>'script' = 'mcp:script:' || s.id
		 WHERE n.channel <> '' AND n.created_at >= $1
		 ORDER BY 1, 2, 4, 3`, func(r *sql.Rows, n *named) error {
		return r.Scan(&n.channel, &n.use.Kind, &n.use.ID, &n.use.Name)
	}, f.now().Add(-month))
	if err != nil {
		return nil, err
	}
	out := map[string][]Use{}
	for _, n := range found {
		out[n.channel] = append(out[n.channel], n.use)
	}
	return out, nil
}

// EmailOff is the people who turned every email off.
func (f Facts) EmailOff(ctx context.Context) ([]string, error) {
	type person struct {
		email string
		off   bool
	}
	all, err := each(ctx, f.on("who turned email off"), `SELECT email, category_modes FROM user_notification_prefs ORDER BY email`,
		func(r *sql.Rows, p *person) error {
			var modes []byte
			if err := r.Scan(&p.email, &modes); err != nil {
				return fmt.Errorf("a person: %w", err)
			}
			prefs := notification.Prefs{Email: p.email}
			if err := json.Unmarshal(modes, &prefs.Categories); err != nil {
				return fmt.Errorf("the email choices of %s: %w", p.email, err)
			}
			p.off = prefs.AllOff()
			return nil
		})
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, p := range all {
		if p.off {
			out = append(out, p.email)
		}
	}
	return out, nil
}
