package apprlist

import (
	"context"
	"database/sql"
	"fmt"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// Waiting is what waits for one reader (#3600): the requests that wait on them
// by name, and the queues whose requests they may decide.
type Waiting struct {
	Pages  []Page
	Total  int
	Queues []Queue
}

// Queue is the requests that wait on nobody in particular, newest first.
type Queue struct {
	Name  string
	Pages []Page
	Total int
}

// Read reads whole requests by id.
type Read func(ctx context.Context, ids []string) ([]approval.Request, error)

// decidableSQL is the statement of decidable.
func decidableSQL(l listquery.SQL) sq.SelectBuilder {
	return sq.Select(askedColumns...).From(l.From).Where(l.Reach).OrderBy(requestedAt+" DESC", requestID).PlaceholderFormat(sq.Dollar)
}

// decidable is every request that waits and that actor may decide, newest
// first, with no more than what says who it waits on.
func (s Lists) decidable(ctx context.Context, actor approval.Actor) ([]*approval.Request, error) {
	l := listOf(PartDecide, actor)
	out := []*approval.Request{}
	err := l.Read(ctx, s.DB, decidableSQL(l), func(rows *sql.Rows) error {
		var a asking
		if err := rows.Scan(a.into()...); err != nil {
			return fmt.Errorf("reading who a request waits on: %w", err)
		}
		out = append(out, a.request())
		return nil
	})
	return out, err
}

// group is the ids of one group of waiting requests go.
type group struct {
	name  string
	ids   []string
	total int
}

func (g *group) add(id string, most int) {
	g.total++
	if len(g.ids) < most {
		g.ids = append(g.ids, id)
	}
}

// split puts each request the reader may decide where it waits: with them, in
// its queue, also when somebody has it by hand or left it too long (#3710), or
// nowhere of theirs, when it waits on somebody else by name.
func (s Lists) split(ctx context.Context, actor approval.Actor, of []*approval.Request, most int) (mine *group, queues []*group, err error) {
	mine = &group{}
	named := map[string]*group{}
	waits, err := s.waitsOn(ctx, actor, of)
	for _, r := range of {
		on := waits[r.ID]
		switch {
		case on.Is(actor.Email):
			mine.add(r.ID, most)
		case on.Queue != "":
			q := named[on.Queue]
			if q == nil {
				q = &group{name: on.Queue}
				named[on.Queue], queues = q, append(queues, q)
			}
			q.add(r.ID, most)
		}
	}
	return mine, queues, err
}

// Waits is what waits for actor, at most most requests of each group, as their
// pages show them, and how many each group has.
func (s Lists) Waits(ctx context.Context, actor approval.Actor, most int, read Read) (Waiting, error) {
	of, err := s.decidable(ctx, actor)
	if err != nil || len(of) == 0 {
		return Waiting{}, err
	}
	mine, queues, err := s.split(ctx, actor, of, most)
	if err != nil {
		return Waiting{}, err
	}
	ids := append([]string{}, mine.ids...)
	for _, q := range queues {
		ids = append(ids, q.ids...)
	}
	pages, err := s.pages(ctx, actor, ids, read)
	if err != nil {
		return Waiting{}, err
	}
	out := Waiting{Pages: pick(pages, mine.ids), Total: mine.total}
	for _, q := range queues {
		out.Queues = append(out.Queues, Queue{Name: q.name, Pages: pick(pages, q.ids), Total: q.total})
	}
	return out, nil
}

// pick is the pages of ids in their order, without one that was decided or
// deleted between two reads.
func pick(pages map[string]Page, ids []string) []Page {
	out := make([]Page, 0, len(ids))
	for _, id := range ids {
		if p, ok := pages[id]; ok {
			out = append(out, p)
		}
	}
	return out
}

// pages is requests as their pages show them, by id.
func (s Lists) pages(ctx context.Context, actor approval.Actor, ids []string, read Read) (map[string]Page, error) {
	out := map[string]Page{}
	if len(ids) == 0 {
		return out, nil
	}
	l := listOf(PartDecide, actor)
	l.Reach = sq.And{l.Reach, sq.Eq{requestID: ids}}
	items, err := s.items(ctx, actor, l, listquery.Request{Page: 1, PerPage: len(ids)})
	if err != nil {
		return nil, err
	}
	records, err := read(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := map[string]*approval.Request{}
	of := make([]*approval.Request, len(records))
	for i := range records {
		of[i], byID[records[i].ID] = &records[i], &records[i]
	}
	stands, err := s.stands(ctx, of)
	if err != nil {
		return nil, err
	}
	names, err := s.names(ctx, of)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		r := byID[item.ID]
		if r == nil {
			continue // decided or deleted between the two reads
		}
		p := Page{Item: item, Request: r, Facts: stands[item.ID]}
		p.Words = say(speech{p: &p, asker: names[r.RequesterEmail], reader: actor})
		out[item.ID] = p
	}
	return out, nil
}

// Pending is every request that waits, newest first, with no more than what
// says who it waits on.
func (s Lists) Pending(ctx context.Context) ([]*approval.Request, error) {
	return s.decidable(ctx, approval.Actor{Admin: true})
}
