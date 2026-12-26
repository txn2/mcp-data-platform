package apprlist

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// Now is how the thing a request is about stands at present.
type Now struct {
	// Version is the release or the version in use, 0 for none.
	Version int        `json:"version,omitempty" example:"14"`
	Since   *time.Time `json:"since,omitempty"`
	By      string     `json:"by,omitempty" example:"dana@example.com"`
	// Value is what else there is to say: the name now, or the address of the
	// provider that signs people in now, empty for this portal.
	Value string `json:"value,omitempty" example:"shift-planner"`
	// Hosts are the addresses of the site's environment.
	Hosts []string `json:"hosts,omitempty" example:"www.example.com"`
}

// Run is the run a plan came from.
type Run struct {
	ID string `json:"id" example:"sr_7d02c1"`
	// At is when it started, and Status how it is.
	At     time.Time `json:"at"`
	Status string    `json:"status" example:"waiting"`
}

// Facts is what stands around a request.
type Facts struct {
	Now Now `json:"now"`
	// To is what it would become: the name, the website visitors are sent to,
	// or the provider's address.
	To string `json:"to,omitempty" example:"https://shop.example.com"`
	// KeepsPath is whether a redirect keeps the path of each page.
	KeepsPath bool `json:"keeps_path,omitempty"`
	// Folders are the changes of a folder request.
	Folders []Folder `json:"folders,omitempty"`
	// Owner owns the application or the script that would be renamed.
	Owner string `json:"owner,omitempty" example:"priya@example.com"`
	Run   *Run   `json:"run,omitempty"`
	// Done is whether what was approved has been carried out, and DoneAt when.
	// An approved change of a site or an application waits for somebody to
	// make it; everything else takes effect with the approval.
	Done   bool       `json:"done"`
	DoneAt *time.Time `json:"done_at,omitempty"`

	disconnected bool
}

// Folder is one address of a site whose folder would change.
type Folder struct {
	Path string `json:"path" example:"/photos"`
	Now  string `json:"now" example:"global:photos-2026"`
	To   string `json:"to" example:"global:photos-2027"`
}

// Page is one request as its page shows it.
type Page struct {
	Item
	// Request is the whole record: the call and its arguments, the plan, the
	// file and who needs it, or what changed in a script.
	Request *approval.Request `json:"request"`
	Facts   Facts             `json:"facts"`
	Words   Words             `json:"words"`
	// Queue is where it stands among the requests that wait for the reader,
	// what ends soonest first. For one that does not wait, or not for the
	// reader, next is the first that does.
	Queue listquery.Place `json:"queue"`
	// CanOpen is whether the reader may open the file version a request is
	// about. They can decide without it.
	CanOpen bool `json:"can_open,omitempty"`
}

// The parts of the statements below.
const (
	hostsOf = `ARRAY(SELECT d.hostname FROM site_domains d WHERE d.site_id = e.site_id AND d.environment = e.name ORDER BY d.hostname)`
	served  = `COALESCE(e.release_number, 0), (SELECT max(d.created_at) FROM site_deployments d
		WHERE d.site_id = e.site_id AND d.environment = e.name AND d.to_release = e.release_number AND d.removed_at IS NULL)`
	fromSite  = ` FROM approval_requests r LEFT JOIN site_environments e ON e.site_id = r.site_id AND e.name = r.target WHERE r.id = ANY($1)`
	noMore    = `NULL::timestamptz`
	noHosts   = `'{}'::text[]`
	nobody    = `''`
	nothing   = `''`
	approvedV = `SELECT r.id, COALESCE(a.version, 0), a.decided_at, COALESCE(a.decided_by, ''), '', ` + noHosts + `, '', r.status = 'approved', ` + noMore + `
		FROM approval_requests r LEFT JOIN LATERAL (SELECT p.version, p.decided_at, p.decided_by FROM approval_requests p
			WHERE p.script_id = r.script_id AND p.purpose = r.purpose AND p.status = 'approved' ORDER BY p.version DESC, p.decided_at DESC LIMIT 1) a ON TRUE
		WHERE r.id = ANY($1)`
)

// around reads, for each purpose that has one, how the subjects of requests
// stand now: the request, version, since, by, value, hosts, owner, whether the change was made, when.
var around = map[string]string{
	approval.PurposeFormPublic:  approvedV,
	approval.PurposeCallHandler: approvedV,
	approval.PurposeSitePromote: `SELECT r.id, ` + served + `, ` + nobody + `, ` + nothing + `, ` + hostsOf + `, ` + nobody + `,
		COALESCE(e.release_number = r.version, FALSE) OR moved.at IS NOT NULL, moved.at
		FROM approval_requests r JOIN site_releases sr ON sr.id = r.site_release_id
		LEFT JOIN site_environments e ON e.site_id = sr.site_id AND e.name = r.target
		LEFT JOIN LATERAL (SELECT min(m.created_at) AS at FROM site_deployments m WHERE m.site_id = sr.site_id AND m.environment = r.target
			AND m.to_release = r.version AND m.created_at >= r.decided_at) moved ON TRUE
		WHERE r.id = ANY($1)`,
	approval.PurposeSitePublic: `SELECT r.id, ` + served + `, ` + nobody + `, ` + nothing + `, ARRAY[r.target], ` + nobody + `,
		COALESCE(h.public, FALSE), CASE WHEN h.public THEN h.access_changed_at END
		FROM approval_requests r LEFT JOIN site_domains h ON h.hostname = r.target AND h.site_id = r.site_id
		LEFT JOIN site_environments e ON e.site_id = r.site_id AND e.name = h.environment WHERE r.id = ANY($1)`,
	approval.PurposeSiteRedirect: `SELECT r.id, ` + served + `, ` + nobody + `, ` + nothing + `, ` + hostsOf + `, ` + nobody + `,
		moved.at IS NOT NULL, moved.at
		FROM approval_requests r LEFT JOIN site_environments e ON e.site_id = r.site_id AND e.name = r.target
		LEFT JOIN LATERAL (SELECT min(m.created_at) AS at FROM site_deployments m WHERE m.site_id = r.site_id AND m.environment = r.target
			AND m.action = 'redirect' AND m.created_at >= r.decided_at) moved ON TRUE
		WHERE r.id = ANY($1)`,
	approval.PurposeSiteFolder: `SELECT r.id, ` + served + `, ` + nobody + `, ` + nothing + `, ` + hostsOf + `, ` + nobody + `,
		COALESCE(e.folders_changed_at >= r.decided_at, FALSE), CASE WHEN e.folders_changed_at >= r.decided_at THEN e.folders_changed_at END` + fromSite,
	approval.PurposeSiteApplication: `SELECT r.id, ` + served + `, ` + nobody + `, ` + nothing + `, ` + hostsOf + `, ` + nobody + `,
		COALESCE(e.access = 'application', FALSE), ` + noMore + fromSite,
	approval.PurposeApplicationIdentity: `SELECT r.id, 0, i.updated_at, COALESCE(i.updated_by, ''), COALESCE(i.issuer, ''), ` + noHosts + `, ` + nobody + `,
		COALESCE(i.issuer || ' as client ' || i.client_id = r.call_rendering, FALSE),
		CASE WHEN i.issuer || ' as client ' || i.client_id = r.call_rendering THEN i.updated_at END
		FROM approval_requests r LEFT JOIN application_identity_providers i ON i.application_id = r.application_id AND i.environment = r.target
		WHERE r.id = ANY($1)`,
	approval.PurposeApplicationRelease: `SELECT r.id, COALESCE(e.release, 0), e.updated_at, COALESCE(e.updated_by, ''), ` + nothing + `, ` + noHosts + `, ` + nobody + `,
		moved.at IS NOT NULL, moved.at
		FROM approval_requests r LEFT JOIN application_environments e ON e.application_id = r.application_id AND e.name = r.target
		LEFT JOIN LATERAL (SELECT min(m.created_at) AS at FROM application_moves m WHERE m.application_id = r.application_id
			AND m.environment = r.target AND m.created_at >= r.decided_at) moved ON TRUE
		WHERE r.id = ANY($1)`,
	approval.PurposeApplicationRename: `SELECT r.id, 0, ` + noMore + `, ` + nobody + `, a.name, ` + noHosts + `, a.owner_email, a.name = r.target, ` + noMore + `
		FROM approval_requests r JOIN applications a ON a.id = r.application_id WHERE r.id = ANY($1)`,
	approval.PurposeScriptRename: `SELECT r.id, 0, ` + noMore + `, ` + nobody + `, s.name, ` + noHosts + `, s.owner_email, s.name = r.target, ` + noMore + `
		FROM approval_requests r JOIN scripts s ON s.id = r.script_id WHERE r.id = ANY($1)`,
}

// Page reads one request for actor, who may read it.
func (s Lists) Page(ctx context.Context, actor approval.Actor, r *approval.Request) (*Page, error) {
	var (
		item  *Item
		queue listquery.Place
		facts []Facts
		names map[string]string
	)
	of := []*approval.Request{r}
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		item, err = s.one(ctx, actor, r.ID)
		return err
	})
	g.Go(func() (err error) {
		queue, err = s.place(ctx, actor, r.ID)
		return err
	})
	g.Go(func() (err error) {
		facts, err = s.facts(ctx, of)
		return err
	})
	g.Go(func() (err error) {
		names, err = s.names(ctx, of)
		return err
	})
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading a request: %w", err)
	}
	item.CanDecide = item.Status == approval.StatusPending && approval.MayDecide(actor, r)
	out := &Page{Item: *item, Request: r, Facts: facts[0], Queue: queue}
	out.Words = say(speech{p: out, asker: names[r.RequesterEmail], by: names[r.DecidedBy], reader: actor})
	return out, nil
}

// Waits is the newest requests that wait for actor's decision, at most most of
// them, as their pages show them, and how many wait in all.
func (s Lists) Waits(ctx context.Context, actor approval.Actor, most int, read func(context.Context, []string) ([]approval.Request, error)) ([]Page, int, error) {
	items, total, err := s.Waiting(ctx, actor, most)
	if err != nil || len(items) == 0 {
		return nil, 0, err
	}
	ids := make([]string, len(items))
	for i := range items {
		ids[i] = items[i].ID
	}
	records, err := read(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	byID := map[string]*approval.Request{}
	of := make([]*approval.Request, len(records))
	for i := range records {
		of[i], byID[records[i].ID] = &records[i], &records[i]
	}
	stands, err := s.stands(ctx, of)
	if err != nil {
		return nil, 0, err
	}
	names, err := s.names(ctx, of)
	if err != nil {
		return nil, 0, err
	}
	out := make([]Page, 0, len(items))
	for _, item := range items {
		r := byID[item.ID]
		if r == nil {
			continue // decided or deleted between the two reads
		}
		p := Page{Item: item, Request: r, Facts: stands[item.ID]}
		p.Words = say(speech{p: &p, asker: names[r.RequesterEmail], reader: actor})
		out = append(out, p)
	}
	return out, total, nil
}

// stands is what stands around each request, by its id.
func (s Lists) stands(ctx context.Context, of []*approval.Request) (map[string]Facts, error) {
	facts, err := s.facts(ctx, of)
	if err != nil {
		return nil, err
	}
	out := make(map[string]Facts, len(of))
	for i, r := range of {
		out[r.ID] = facts[i]
	}
	return out, nil
}

var namesSQL = "SELECT p.email, " + listquery.NameOf("p.email") + " FROM unnest($1::text[]) p(email)"

// names is what the pages call the people on requests, by address.
func (s Lists) names(ctx context.Context, of []*approval.Request) (map[string]string, error) {
	emails := make([]string, 0, len(of))
	for _, r := range of {
		emails = append(emails, r.RequesterEmail, r.DecidedBy)
	}
	out := map[string]string{}
	err := s.each(ctx, namesSQL, emails, func(rows *sql.Rows) error {
		var email, name string
		if err := rows.Scan(&email, &name); err != nil {
			return fmt.Errorf("reading a name: %w", err)
		}
		out[email] = name
		return nil
	})
	return out, err
}

// facts reads what stands around each request, a statement for each purpose
// among them.
func (s Lists) facts(ctx context.Context, of []*approval.Request) ([]Facts, error) {
	at, out := map[string]*Facts{}, make([]Facts, len(of))
	ids, runs := map[string][]string{}, map[string][]*Facts{}
	for i, r := range of {
		out[i] = wanted(r)
		at[r.ID] = &out[i]
		if _, ok := around[r.Purpose]; ok {
			ids[r.Purpose] = append(ids[r.Purpose], r.ID)
		}
		if r.RunID != "" {
			runs[r.RunID] = append(runs[r.RunID], &out[i])
		}
	}
	for purpose, some := range ids {
		if err := s.each(ctx, around[purpose], some, func(rows *sql.Rows) error { return standsNow(rows, at) }); err != nil {
			return nil, err
		}
	}
	gone := s.Disconnected(ctx, of)
	for i, r := range of {
		out[i].disconnected = gone[r.ID]
		if r.Status != approval.StatusApproved {
			out[i].Done, out[i].DoneAt = false, nil
		}
	}
	return out, s.runs(ctx, runs)
}

func standsNow(rows *sql.Rows, at map[string]*Facts) error {
	var id string
	var f Facts
	if err := rows.Scan(&id, &f.Now.Version, &f.Now.Since, &f.Now.By, &f.Now.Value, pq.Array(&f.Now.Hosts), &f.Owner, &f.Done, &f.DoneAt); err != nil {
		return fmt.Errorf("reading what stands around a request: %w", err)
	}
	if to := at[id]; to != nil {
		to.Now, to.Owner, to.Done, to.DoneAt = f.Now, f.Owner, f.Done, f.DoneAt
	}
	return nil
}

func (s Lists) runs(ctx context.Context, of map[string][]*Facts) error {
	if len(of) == 0 {
		return nil
	}
	ids := slices.Collect(maps.Keys(of))
	return s.each(ctx, `SELECT id, COALESCE(started_at, created_at), status FROM script_runs WHERE id = ANY($1)`, ids, func(rows *sql.Rows) error {
		var run Run
		if err := rows.Scan(&run.ID, &run.At, &run.Status); err != nil {
			return fmt.Errorf("reading the run of a request: %w", err)
		}
		for _, f := range of[run.ID] {
			f.Run = &run
		}
		return nil
	})
}

func (s Lists) each(ctx context.Context, q string, of []string, row func(*sql.Rows) error) error {
	rows, err := s.DB.QueryContext(ctx, q, pq.Array(of))
	if err != nil {
		return fmt.Errorf("reading what stands around requests: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := row(rows); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading what stands around requests: %w", err)
	}
	return nil
}
