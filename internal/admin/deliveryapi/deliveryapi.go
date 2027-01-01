// Package deliveryapi serves the Dashboard's Delivery history (#3440): what
// became of every email and channel message, and sending the failed ones again.
package deliveryapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

	sq "github.com/Masterminds/squirrel"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyrender"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/notification/smtp"
)

// Bound is how far a list is counted.
const Bound = 10_000

// what names the list where reading it fails.
const what = "the delivery history"

// The filters and sorts whose values have a name of their own.
const (
	kindKey = "kind"
	whyKey  = "why"
)

// What is read of a message in more than one place.
const (
	createdColumn  = "n.created_at"
	statusColumn   = "n.status"
	toColumn       = "n.recipient"
	categoryColumn = "n.category"
	channelColumn  = "COALESCE(n.channel, '')"
)

// Config is what the routes read.
type Config struct {
	DB *sql.DB
	// Mail reads whether a mail server is set up.
	Mail  smtp.SettingsStore
	Trail adminchange.Trail
	Admin func(*http.Request) string
	// People and Channels are how long a message to each is kept.
	People, Channels time.Duration
}

// Item is a message.
type Item struct {
	ID      string `json:"id" example:"4211"`
	Subject string `json:"subject" example:"sam@example.com shared “Returns by reason” with you"`
	// Kind is why it was sent, and KindName that in words.
	Kind     string `json:"kind" example:"share"`
	KindName string `json:"kind_name" example:"Share"`
	// Status is pending, sending, sent or failed.
	Status string `json:"status" example:"failed" enums:"pending,sending,sent,failed"`
	// To is the person's address, empty for a message to a channel's service.
	To string `json:"to,omitempty" example:"priya@example.com"`
	// HasAccount says that the person has an Inbox here.
	HasAccount bool `json:"has_account"`
	// SentTo is the address the email went to, where the person chose another
	// one than To for their email.
	SentTo  string `json:"sent_to,omitempty" example:"priya.mobile@example.com"`
	Channel string `json:"channel,omitempty" example:"ops-alerts"`
	// From is who caused it.
	From string `json:"from,omitempty" example:"sam@example.com"`
	// Digest says that it goes out in a daily summary.
	Digest bool `json:"digest,omitempty"`
	Tries  int  `json:"tries" example:"5"`
	// Reason is the kind of the last failure, ReasonName that in words, and
	// Error what was kept of it. A message that waits has them after a try
	// that failed.
	Reason     string `json:"reason,omitempty" example:"no_answer"`
	ReasonName string `json:"reason_name,omitempty" example:"The mail server did not respond"`
	Error      string `json:"error,omitempty" example:"No mail server answers at this address and port."`
	// CanResend says that it can be sent again, and WhyNot why a failed one
	// cannot.
	CanResend bool   `json:"can_resend"`
	WhyNot    string `json:"why_not,omitempty" example:"Its channel is turned off."`
	// Repeats is how many of the same alert were left out before this one.
	Repeats   int       `json:"repeats,omitempty" example:"3"`
	CreatedAt time.Time `json:"created_at"`
	// NextAt is when a waiting message is tried, or goes out.
	NextAt   *time.Time `json:"next_at,omitempty"`
	SentAt   *time.Time `json:"sent_at,omitempty"`
	ResentAt *time.Time `json:"resent_at,omitempty"`

	about about
}

// ReasonCount is how many messages failed for one reason.
type ReasonCount struct {
	Reason
	Count    int       `json:"count" example:"52"`
	FirstAt  time.Time `json:"first_at"`
	NewestAt time.Time `json:"newest_at"`
}

// List is a page of messages.
type List struct {
	Items []Item `json:"items"`
	listquery.Counts
	// Reasons are the failures of the whole history by reason, the most first.
	Reasons []ReasonCount `json:"reasons"`
	// MailServer is ready, off when it is turned off, or none.
	MailServer string `json:"mail_server" example:"ready" enums:"ready,off,none"`
	// The days that messages to people and to channels are kept.
	KeptDaysPeople   int `json:"kept_days_people" example:"90"`
	KeptDaysChannels int `json:"kept_days_channels" example:"30"`
	// MostTries is how often a message is tried.
	MostTries int `json:"most_tries" example:"5"`
}

var kindNames = map[string]string{
	notification.CategoryShare: "Share", notification.CategoryComment: "Feedback", notification.CategoryMention: "Mention",
	notification.CategoryAssigned: "Assigned to you", notification.CategoryBudget: "Budget or goal", notification.CategoryChat: "Chat",
	notification.CategoryApproval: "Approval", notification.CategoryAlert: "Alert", notification.CategoryScriptRun: "Automation",
	notification.CategoryConnectionAuth: "Connection", notification.CategoryVerification: "Verification", notification.CategoryChannel: "Channel",
	notification.CategoryMessage: "Message", notification.CategoryReviewQueue: "Knowledge review", notification.CategoryAccount: "Account",
}

func label(names map[string]string) func(string) string {
	return func(value string) string {
		if name, ok := names[value]; ok {
			return name
		}
		return value
	}
}

var statusNames = map[string]string{
	notification.StatusFailed: "Failed", notification.StatusPending: "Waiting", notification.StatusSending: "Sending", notification.StatusSent: "Sent",
}

// labels names the values of the filters.
func labels(counts *listquery.Counts) {
	for name, of := range map[string]func(string) string{
		"st": label(statusNames), kindKey: label(kindNames),
		whyKey: func(v string) string { r, _ := reasonOf(v); return r.Name },
		"to":   func(v string) string { channel, _ := notification.ChannelName(v); return channel },
	} {
		for i, v := range counts.Filters[name] {
			counts.Filters[name][i].Label = of(v.Value)
		}
	}
	// Only a message that was not sent has a reason.
	counts.Filters[whyKey] = slices.DeleteFunc(counts.Filters[whyKey], func(v listquery.Value) bool { return v.Value == "" })
}

const from = `notifications n LEFT JOIN users u ON u.email = n.recipient
	LEFT JOIN notification_channels c ON c.name = n.channel`

func deliveries() listquery.SQL {
	return listquery.SQL{
		From: from,
		// One its recipient chose not to have emailed is only in their Inbox.
		Reach: sq.Expr("n.status <> '" + notification.StatusInbox + "'"),
		Search: func(text string) sq.Sqlizer {
			// The three from the payload find a message of before its subject was kept.
			return listquery.Contains(text, unlessDirect("n.subject"), toColumn, "u.first_name", "u.last_name", "n.channel", "n.last_error",
				"n.payload->>'item_title'", unlessDirect("n.payload->>'actor'"), "n.payload#>>'{document,title}'")
		},
		Filters: map[string]listquery.Filter{
			"at": {Time: createdColumn}, "st": {Column: statusColumn}, "to": {Column: toColumn}, kindKey: {Column: categoryColumn},
			whyKey: {Column: failedFor}, "ch": {Column: channelColumn},
			"batch": {Match: func(values []string) (sq.Sqlizer, error) { return sq.Eq{"n.resent_batch": values}, nil }},
		},
		Sorts: map[string]string{
			"at": createdColumn, "st": statusColumn, "to": listquery.ByName(toColumn), kindKey: categoryColumn, whyKey: reasonSQL,
			"ch": channelColumn, "tries": "n.attempts", "sent": "n.sent_at",
		},
		Default: createdColumn + " DESC", Tie: "n.id DESC", Bound: Bound,
	}
}

// unlessDirect is a column, and nothing for a message about a chat between people
// (#3603): who writes to whom is not the administrators' to read, and not to find
// out by a search either.
func unlessDirect(column string) string {
	return "CASE WHEN n.payload->>'kind' = '" + notification.KindChat + "' AND COALESCE(n.payload->>'item_title', '') = '' THEN '' ELSE " + column + " END"
}

var columns = []string{
	"n.id", categoryColumn, "n.payload", statusColumn, toColumn, "u.email IS NOT NULL", "n.sent_to", channelColumn,
	"n.digest", "n.attempts", "n.last_error", reasonSQL, refusalSQL, createdColumn, "n.scheduled_for", "n.sent_at", "n.resent_at",
}

func scan(rows *sql.Rows) (Item, error) {
	var it Item
	var n notification.Notification
	var payload []byte
	var refusal string
	var next time.Time
	if err := rows.Scan(&it.ID, &n.Category, &payload, &it.Status, &n.Recipient, &it.HasAccount, &it.SentTo, &it.Channel,
		&it.Digest, &it.Tries, &it.Error, &it.Reason, &refusal, &it.CreatedAt, &next, &it.SentAt, &it.ResentAt); err != nil {
		return it, fmt.Errorf("reading a message: %w", err)
	}
	if err := json.Unmarshal(payload, &n.Payload); err != nil {
		return it, fmt.Errorf("reading what a message is about: %w", err)
	}
	n.Payload = notifyrender.ForAdministrators(n.Payload)
	n.Channel = it.Channel
	it.Subject, it.From, it.about = notifyrender.Subject(n), n.Payload.Actor, aboutOf(n.Payload)
	it.Kind, it.KindName = n.Category, label(kindNames)(n.Category)
	if _, service := notification.ChannelName(n.Recipient); !service {
		it.To = n.Recipient
	}
	if r, ok := reasonOf(it.Reason); ok {
		it.ReasonName = r.Name
	}
	if d := n.Payload.Document; d != nil {
		it.Repeats = d.Suppressed
	}
	if it.CanResend = refusal == ""; !it.CanResend && it.Status == notification.StatusFailed {
		it.WhyNot = refusals[refusal]
	}
	if it.Status == notification.StatusPending {
		it.NextAt = &next
	}
	return it, nil
}

// Register adds the routes to mux behind auth, the administrators' sign-in.
func Register(mux *http.ServeMux, auth func(http.Handler) http.Handler, c *Config) {
	if c.DB == nil {
		return
	}
	mux.Handle("GET /api/v1/admin/notifications/list", auth(http.HandlerFunc(c.list)))
	mux.Handle("GET /api/v1/admin/notifications/{id}/page", auth(http.HandlerFunc(c.page)))
	mux.Handle("POST /api/v1/admin/notifications/resend", auth(http.HandlerFunc(c.resend)))
	mux.Handle("GET /api/v1/admin/notification-batches/{batch}", auth(http.HandlerFunc(c.batch)))
}

// list handles GET /api/v1/admin/notifications/list.
//
// @Summary      List what became of emails and channel messages
// @Description  A page of the messages the platform sent, or tried to. q searches the subject, the person's name and address, the channel and the error. A message about a chat between people does not say who wrote, and is not found by that name. reasons are the failures of the whole history by reason, whatever the filters. The total stops at 10,000, and capped says that more match.
// @Tags         Notifications
// @Produce      json
// @Param        q         query  string    false  "Words"
// @Param        f.at      query  []string  false  "When it was created: 1h, 24h, 7d, 30d or two days"
// @Param        f.st      query  []string  false  "failed, pending, sending or sent"
// @Param        f.to      query  []string  false  "Address of the person, or channel:name"
// @Param        f.kind    query  []string  false  "Kind"
// @Param        f.why     query  []string  false  "Why it was not sent"
// @Param        f.ch      query  []string  false  "Channel"
// @Param        f.batch   query  []string  false  "The messages sent again together"
// @Param        sort      query  string    false  "at, st, to, kind, why, ch, tries or sent, with - for the other way (default -at)"
// @Param        page      query  integer   false  "Page, from 1"
// @Param        per_page  query  integer   false  "Messages on a page (default 50, at most 200)"
// @Success      200  {object}  List
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/notifications/list [get]
func (c *Config) list(w http.ResponseWriter, r *http.Request) {
	l := deliveries()
	req, err := listquery.Read(r, l.Fields())
	if err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	out := List{Items: []Item{}, Reasons: []ReasonCount{}, KeptDaysPeople: days(c.People), KeptDaysChannels: days(c.Channels), MostTries: mostTries}
	g, ctx := errgroup.WithContext(r.Context())
	g.Go(func() (err error) {
		out.Counts, err = l.Count(ctx, c.DB, req)
		return err
	})
	g.Go(func() error {
		q, err := l.Rows(req, columns...)
		if err != nil {
			return fmt.Errorf("asking for messages: %w", err)
		}
		return l.Read(ctx, c.DB, q, func(rows *sql.Rows) error {
			it, err := scan(rows)
			out.Items = append(out.Items, it)
			return err
		})
	})
	g.Go(func() (err error) {
		out.Reasons, err = ReasonCounts(ctx, c.DB)
		return err
	})
	g.Go(func() (err error) {
		out.MailServer, err = c.mailServer(ctx)
		return err
	})
	if err := g.Wait(); err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	labels(&out.Counts)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func days(d time.Duration) int { return int(d / (24 * time.Hour)) }

func failedByReason() sq.SelectBuilder {
	return sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select(reasonSQL+" AS why", "COUNT(*)", "MIN(n.created_at)", "MAX(n.created_at)").
		From("notifications n").Where("n.status = 'failed'").GroupBy(whyKey).OrderBy("COUNT(*) DESC", whyKey)
}

// ReasonCounts are the messages that were not sent, by reason, the most first.
func ReasonCounts(ctx context.Context, db *sql.DB) ([]ReasonCount, error) {
	out := []ReasonCount{}
	err := listquery.SQL{}.Read(ctx, db, failedByReason(), func(rows *sql.Rows) error {
		var value string
		var n ReasonCount
		if err := rows.Scan(&value, &n.Count, &n.FirstAt, &n.NewestAt); err != nil {
			return fmt.Errorf("reading why messages were not sent: %w", err)
		}
		n.Reason, _ = reasonOf(value)
		out = append(out, n)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("counting why messages were not sent: %w", err)
	}
	return out, nil
}
