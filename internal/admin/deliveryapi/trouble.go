package deliveryapi

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	sq "github.com/Masterminds/squirrel"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyworker"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// troubleDays is how long a message that was not sent needs attention.
const troubleDays = 7

// GivenUpDays is after how many days an email that could not be tried is given
// up.
var GivenUpDays = days(notifyworker.DefaultPendingTTL)

// Trouble is what needs attention about emails and messages to channels.
type Trouble struct {
	// MailServer is ready, not_answering, off or none.
	MailServer string
	// Waiting is how many emails wait.
	Waiting int
	// Emails and Channels are what was not sent in the last seven days, by
	// reason, the most frequent first.
	Emails, Channels []ReasonCount
	MostTries        int
}

const mailSilent = "not_answering"

// waitingSQL counts the emails that wait, and those the mail server did not
// answer for.
var waitingSQL = `SELECT COUNT(*), COUNT(*) FILTER (WHERE n.attempts > 0 AND ` + reasonSQL + ` = 'no_answer') FROM notifications n
	WHERE n.status = '` + notification.StatusPending + `' AND NOT (` + toChannel + `)`

// notSent counts what was not sent since a time, by reason.
func notSent(since time.Time) sq.SelectBuilder {
	return sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select(toChannel, reasonSQL+" AS why", "COUNT(*) AS n", "MIN(n.created_at)", "MAX(n.created_at)").From("notifications n").
		Where("n.status = '"+notification.StatusFailed+"' AND n.created_at >= ?", since).
		GroupBy(toChannel, whyKey).OrderBy("n DESC", whyKey)
}

// Trouble finds what needs attention.
func (c *Config) Trouble(ctx context.Context, now time.Time) (Trouble, error) {
	out := Trouble{MostTries: mostTries}
	silent := 0
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { out.MailServer, err = c.mailServer(ctx); return err })
	g.Go(func() error {
		err := c.DB.QueryRowContext(ctx, waitingSQL).Scan(&out.Waiting, &silent)
		if err != nil {
			return fmt.Errorf("counting the emails that wait: %w", err)
		}
		return nil
	})
	g.Go(func() error {
		err := listquery.SQL{}.Read(ctx, c.DB, notSent(now.AddDate(0, 0, -troubleDays)), func(rows *sql.Rows) error {
			var channel bool
			var why string
			var n ReasonCount
			if err := rows.Scan(&channel, &why, &n.Count, &n.FirstAt, &n.NewestAt); err != nil {
				return fmt.Errorf("reading what was not sent: %w", err)
			}
			n.Reason, _ = reasonOf(why)
			if channel {
				out.Channels = append(out.Channels, n)
			} else {
				out.Emails = append(out.Emails, n)
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("counting what was not sent: %w", err)
		}
		return nil
	})
	if err := g.Wait(); err != nil {
		return Trouble{}, fmt.Errorf("finding what needs attention about messages: %w", err)
	}
	if out.MailServer == mailReady && silent > 0 {
		out.MailServer = mailSilent
	}
	return out, nil
}
