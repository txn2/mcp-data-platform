package dashboardapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/admin/deliveryapi"
	"github.com/txn2/mcp-data-platform/internal/admin/indexapi"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/platform/apinumbers"
	"github.com/txn2/mcp-data-platform/internal/platform/callnumbers"
	"github.com/txn2/mcp-data-platform/internal/platform/copies"
	"github.com/txn2/mcp-data-platform/internal/platform/promread"
)

// What needs attention, by kind. Each belongs to one tab.
const (
	mailSilent     = "mail_not_answering"
	mailNone       = "mail_not_set_up"
	emailsFailed   = "emails_not_sent"
	channelsFailed = "messages_not_sent"
	notIndexed     = "not_indexed"
	copyMemory     = "copy_memory"
	copyRestarted  = "copy_restarted"
	systemDown     = "system_not_answering"
	apiFailing     = "connection_failing"
	toolFailing    = "tool_failing"
)

// Attention is one thing that needs attention. Which of the fields are there
// depends on the kind.
type Attention struct {
	Kind string `json:"kind" example:"emails_not_sent" enums:"mail_not_answering,mail_not_set_up,emails_not_sent,messages_not_sent,not_indexed,copy_memory,copy_restarted,system_not_answering,connection_failing,tool_failing"`
	// Tab is the tab of the Dashboard that shows it.
	Tab string `json:"tab" example:"deliveries" enums:"mcp,api,health,indexing,deliveries"`
	// Count is how many emails, messages, items or copies it is about.
	Count int `json:"count,omitempty" example:"52"`
	// Name is the copy, the system, or the only channel or connection.
	Name string `json:"name,omitempty" example:"object_storage"`
	// At is when the newest one happened, or since when it is so.
	At *time.Time `json:"at,omitempty"`
	// Reason is the most frequent one, as in the delivery history.
	Reason     string `json:"reason,omitempty" example:"no_answer"`
	ReasonName string `json:"reason_name,omitempty" example:"The mail server does not answer"`
	// Others is how many further copies run.
	Others int `json:"others,omitempty" example:"2"`
	// MailServer tells why no mail server is in use: off when an administrator
	// turned it off, none when it was never set up.
	MailServer string `json:"mail_server,omitempty" example:"off" enums:"off,none"`
	// MostTries is how often a waiting email is tried, and KeptDays after how
	// many days one is given up while no mail server is set up.
	MostTries  int                  `json:"most_tries,omitempty" example:"5"`
	KeptDays   int                  `json:"kept_days,omitempty" example:"7"`
	Connection *apinumbers.Failing  `json:"connection,omitempty"`
	Tool       *callnumbers.Failing `json:"tool,omitempty"`
}

// Unchecked is something that could not be checked.
type Unchecked struct {
	What string `json:"what" example:"connections" enums:"connections,copies,calls"`
	// Why is no_metrics without a metrics server, no_answer when it did not
	// answer, and not_recorded where calls are not recorded.
	Why string `json:"why" example:"no_metrics" enums:"no_metrics,no_answer,not_recorded"`
}

// Checked is what needs attention.
type Checked struct {
	CheckedAt  time.Time   `json:"checked_at"`
	Items      []Attention `json:"items"`
	NotChecked []Unchecked `json:"not_checked"`
}

// checked is the last answer, which stands for a minute.
type checked struct {
	mu  sync.Mutex
	out *Checked
}

const stands = time.Minute

// attention handles GET /api/v1/admin/dashboard/attention.
//
// @Summary      Read what needs attention
// @Description  Emails and messages that were not sent in the last seven days, items that could not be indexed, copies of the platform that restarted or are almost out of memory, systems that do not answer, and connections and tools that fail far more often than usual. not_checked names what could not be checked. An answer stands for a minute, for all administrators; fresh=true checks again.
// @Tags         System
// @Produce      json
// @Param        fresh  query  boolean  false  "Check now"
// @Success      200  {object}  Checked
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/dashboard/attention [get]
func (c *Config) attention(w http.ResponseWriter, r *http.Request) {
	c.last.mu.Lock()
	defer c.last.mu.Unlock()
	now := time.Now().UTC()
	if c.last.out == nil || now.Sub(c.last.out.CheckedAt) >= stands || r.URL.Query().Get("fresh") == "true" {
		out, err := c.check(r, now)
		if err != nil {
			listanswer.Failed(w, r, "what needs attention", err)
			return
		}
		c.last.out = out
	}
	httpjson.WriteJSON(w, http.StatusOK, c.last.out)
}

// check runs every check beside the others. The items of each are kept apart,
// so that their order does not depend on which check is done first.
func (c *Config) check(r *http.Request, now time.Time) (*Checked, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), patience)
	defer cancel()
	// missed names what an answer goes without when its check fails. Without a
	// name the failure is the answer's.
	checks := []struct {
		run    func(context.Context, time.Time) ([]Attention, error)
		missed string
	}{
		{run: c.checkTools},
		{run: c.checkAPIs, missed: "connections"},
		{run: c.checkSystems},
		{run: c.checkCopies, missed: "copies"},
		{run: c.checkIndex},
		{run: c.checkMail},
	}
	found, why := make([][]Attention, len(checks)), make([]string, len(checks))
	g, gctx := errgroup.WithContext(ctx)
	for i, check := range checks {
		g.Go(func() error {
			items, err := check.run(gctx, now)
			found[i] = items
			if err == nil || check.missed == "" {
				return err
			}
			why[i] = "no_answer"
			if errors.Is(err, promread.ErrNone) {
				why[i] = "no_metrics"
			} else {
				logged(r, check.missed, err)
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("checking what needs attention: %w", err)
	}
	out := &Checked{CheckedAt: now, Items: slices.Concat(found...), NotChecked: []Unchecked{}}
	if out.Items == nil {
		out.Items = []Attention{}
	}
	for i, check := range checks {
		if why[i] != "" {
			out.NotChecked = append(out.NotChecked, Unchecked{What: check.missed, Why: why[i]})
		}
	}
	if c.Calls == nil {
		out.NotChecked = append(out.NotChecked, Unchecked{What: "calls", Why: "not_recorded"})
	}
	return out, nil
}

const patience = 30 * time.Second

func (c *Config) checkTools(ctx context.Context, now time.Time) ([]Attention, error) {
	if c.Calls == nil {
		return nil, nil
	}
	failing, err := c.Calls.Failing(ctx, now)
	if err != nil {
		return nil, fmt.Errorf("checking the tools: %w", err)
	}
	var out []Attention
	for i := range failing {
		out = append(out, Attention{Kind: toolFailing, Tab: "mcp", Tool: &failing[i]})
	}
	return out, nil
}

func (c *Config) checkAPIs(ctx context.Context, now time.Time) ([]Attention, error) {
	failing, err := c.APIs.Failing(ctx, now)
	if err != nil {
		return nil, fmt.Errorf("checking the connections: %w", err)
	}
	var out []Attention
	for i := range failing {
		out = append(out, Attention{Kind: apiFailing, Tab: "api", Name: failing[i].Connection, At: failing[i].Since, Connection: &failing[i]})
	}
	return out, nil
}

func (c *Config) checkSystems(ctx context.Context, _ time.Time) ([]Attention, error) {
	var out []Attention
	for _, s := range c.systems(ctx) {
		if s.State == notAnswering {
			out = append(out, Attention{Kind: systemDown, Tab: "health", Name: s.Name, At: s.Since})
		}
	}
	return out, nil
}

func (c *Config) checkCopies(ctx context.Context, now time.Time) ([]Attention, error) {
	all, err := c.Copies.Now(ctx, now)
	if err != nil {
		return nil, fmt.Errorf("checking the copies: %w", err)
	}
	return ofCopies(all), nil
}

func ofCopies(all []copies.Copy) []Attention {
	var out []Attention
	for _, kind := range []struct{ state, kind string }{{copies.Full, copyMemory}, {copies.Restarted, copyRestarted}} {
		one := Attention{Kind: kind.kind, Tab: "health"}
		for _, x := range all {
			if x.State != kind.state {
				continue
			}
			one.Count++
			if one.Name == "" || kind.state == copies.Restarted && x.StartedAt.After(*one.At) {
				one.Name, one.At = x.Name, &x.StartedAt
			}
		}
		if one.Count == 0 {
			continue
		}
		if kind.state == copies.Full {
			one.At = nil // when it started says nothing about its memory
		}
		one.Others = len(all) - one.Count
		out = append(out, one)
	}
	return out
}

func (c *Config) checkIndex(ctx context.Context, _ time.Time) ([]Attention, error) {
	if c.DB == nil {
		return nil, nil
	}
	n, err := indexapi.Failed(ctx, c.DB)
	if err != nil {
		return nil, fmt.Errorf("checking the search: %w", err)
	}
	if n == 0 {
		return nil, nil
	}
	return []Attention{{Kind: notIndexed, Tab: "indexing", Count: n}}, nil
}

func (c *Config) checkMail(ctx context.Context, now time.Time) ([]Attention, error) {
	if c.Deliveries == nil {
		return nil, nil
	}
	t, err := c.Deliveries.Trouble(ctx, now)
	if err != nil {
		return nil, fmt.Errorf("checking the emails and messages: %w", err)
	}
	return ofMail(t), nil
}

func ofMail(t deliveryapi.Trouble) []Attention {
	const tab = "deliveries"
	var out []Attention
	switch {
	case t.Waiting == 0:
	case t.MailServer == "not_answering":
		out = append(out, Attention{Kind: mailSilent, Tab: tab, Count: t.Waiting, MostTries: t.MostTries})
	case t.MailServer != "ready":
		out = append(out, Attention{Kind: mailNone, Tab: tab, Count: t.Waiting, MailServer: t.MailServer, KeptDays: deliveryapi.GivenUpDays})
	}
	for _, part := range []struct {
		kind    string
		reasons []deliveryapi.ReasonCount
	}{{emailsFailed, t.Emails}, {channelsFailed, t.Channels}} {
		if len(part.reasons) == 0 {
			continue
		}
		one := Attention{Kind: part.kind, Tab: tab, Reason: part.reasons[0].Value, ReasonName: part.reasons[0].Name}
		for _, r := range part.reasons {
			one.Count += r.Count
			if one.At == nil || r.NewestAt.After(*one.At) {
				one.At = &r.NewestAt
			}
		}
		out = append(out, one)
	}
	return out
}
