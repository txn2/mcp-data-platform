package knowsearch

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
)

// Details reads what a line of the results says beside what the search found.
type Details struct{ DB *sql.DB }

// selectDetails reads the things that were found, which the search already
// decided the caller may open, all kinds in one statement. $1 to $11 are the
// ids of each kind and $12 the first word that was searched for. The text of a
// file is its library, for fill to decide whether its folder is told.
const selectDetails = `
SELECT 'page', p.id, p.title,
	CASE WHEN $12 <> '' AND strpos(lower(p.body), lower($12)) > 0 THEN substr(p.body, greatest(1, strpos(lower(p.body), lower($12)) - 80), 320) ELSE '' END,
	COALESCE(j.name, (SELECT NULLIF(k.vendor_name, '') FROM api_catalog_knowledge k WHERE k.catalog_id = p.vendor_catalog), ''),
	CASE WHEN p.builtin THEN '' ELSE p.updated_by END, p.updated_at
FROM portal_knowledge_pages p LEFT JOIN projects j ON j.id = p.project_id WHERE p.id = ANY($1)
UNION ALL
SELECT 'catalog', e.reference, e.name, '', concat_ws(' › ', a.name, b.name), '', e.updated_at
FROM catalog_entities e LEFT JOIN catalog_entities b ON b.id = e.parent_id AND e.kind <> 'dataset'
	LEFT JOIN catalog_entities a ON a.id = b.parent_id WHERE e.reference = ANY($2)
UNION ALL
SELECT 'asset', id, name, '', '', owner_email, updated_at FROM portal_assets WHERE id = ANY($3)
UNION ALL
SELECT 'file', id, display_name, scope || ':' || COALESCE(scope_id, ''), path, uploader_email, updated_at FROM resources WHERE id = ANY($4)
UNION ALL
SELECT 'prompt', id::text, COALESCE(NULLIF(display_name, ''), name), '', '', owner_email, updated_at FROM prompts WHERE id::text = ANY($5)
UNION ALL
SELECT 'automation', id::text, COALESCE(NULLIF(display_name, ''), name), COALESCE(description, ''), '', owner_email, updated_at FROM scripts WHERE id::text = ANY($6)
UNION ALL
SELECT 'call', event_id, '', '', connection, user_email, created_at FROM call_records WHERE event_id = ANY($7)
UNION ALL
SELECT 'session', session_id, '', '', '', user_email, last_active_at FROM audit_sessions WHERE session_id = ANY($8)
UNION ALL
SELECT 'memory', id, '', '', '', created_by, created_at FROM memory_records WHERE id = ANY($9)
UNION ALL
SELECT 'feedback', id, '', '', '', author_email, created_at FROM portal_threads WHERE id = ANY($10)
UNION ALL
SELECT 'work', p.id, '', '', j.name, p.updated_by, p.updated_at FROM portal_knowledge_pages p JOIN projects j ON j.id = p.project_id WHERE p.id = ANY($11)`

// catalogArm is the arm of what the catalog holds: tables, terms and tags.
const catalogArm = "catalog"

// tableOf is the arm of selectDetails a kind is read by.
var tableOf = map[string]string{
	KindPage: KindPage, KindTable: catalogArm, KindTerm: catalogArm, KindTag: catalogArm, KindAsset: KindAsset, KindFile: KindFile,
	KindPrompt: KindPrompt, KindAutomation: KindAutomation, KindCall: KindCall, KindSession: KindSession,
	KindInsight: KindMemory, KindMemory: KindMemory, KindFeedback: KindFeedback, KindWork: KindWork,
}

var arms = []string{
	KindPage, catalogArm, KindAsset, KindFile, KindPrompt, KindAutomation, KindCall, KindSession, KindMemory, KindFeedback, KindWork,
}

type detail struct {
	name, text, place, by string
	at                    time.Time
}

// Opens reports whether the caller opens a library of files, by its scope and
// the id in it.
type Opens func(scope, id string) bool

// fill completes results by what the database holds of them. The folder of a
// file is told to those who open its library, and not to somebody it is only
// shared with.
func (d *Details) fill(ctx context.Context, items []Result, text string, opens Opens) error {
	if d.DB == nil || len(items) == 0 {
		return nil
	}
	ids := map[string][]string{}
	for i := range items {
		if items[i].Kind == KindPrompt {
			// A search names a prompt by its name, and its page is at its id.
			items[i].ID = strings.TrimPrefix(items[i].Reference, refscheme.Prompt)
		}
		if arm := tableOf[items[i].Kind]; arm != "" {
			ids[arm] = append(ids[arm], items[i].ID)
		}
	}
	args := make([]any, 0, len(arms))
	for _, arm := range arms {
		args = append(args, pq.Array(append([]string{}, ids[arm]...)))
	}
	word, _, _ := strings.Cut(strings.TrimSpace(text), " ")
	found, err := d.read(ctx, append(args, word), opens)
	if err != nil {
		return err
	}
	for i := range items {
		if one, ok := found[[2]string{tableOf[items[i].Kind], items[i].ID}]; ok {
			items[i].with(one)
		}
	}
	return nil
}

// read reads the details, by the table and the id they are of.
func (d *Details) read(ctx context.Context, args []any, opens Opens) (map[[2]string]detail, error) {
	rows, err := d.DB.QueryContext(ctx, selectDetails, args...)
	if err != nil {
		return nil, fmt.Errorf("reading what was found: %w", err)
	}
	defer func() { _ = rows.Close() }()
	found := map[[2]string]detail{}
	for rows.Next() {
		var arm, id string
		var one detail
		if err := rows.Scan(&arm, &id, &one.name, &one.text, &one.place, &one.by, &one.at); err != nil {
			return nil, fmt.Errorf("reading what was found: %w", err)
		}
		if arm == tableOf[KindFile] {
			if scope, of, _ := strings.Cut(one.text, ":"); opens == nil || !opens(scope, of) {
				one.place = ""
			}
			one.text = ""
		}
		found[[2]string{arm, id}] = one
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading what was found: %w", err)
	}
	return found, nil
}

func (r *Result) with(d detail) {
	if d.name != "" {
		if r.Kind == KindTable {
			r.Text = strings.TrimSpace(strings.TrimPrefix(r.Name+"\n"+r.Text, d.name))
		}
		r.Name = d.name
	}
	switch {
	case d.text == "":
	case r.Kind == KindPage:
		r.Text = "… " + strings.Join(strings.Fields(strings.ToValidUTF8(d.text, "")), " ") + " …"
	default:
		r.Text = d.text
	}
	if d.place != "" {
		r.Place = d.place
	}
	if r.By == "" {
		r.By = d.by
	}
	r.ChangedAt = &d.at
}

// Held is how many things of one kind the caller can open.
type Held struct {
	Kind string `json:"kind" example:"page"`
	// Count is absent when it could not be read, or when the kind is not part of
	// the caller's portal.
	Count *int `json:"count,omitempty" example:"14"`
}

// counted are the lists that have a kind's number, each by its own rule.
var counted = []struct {
	path string
	of   func(listAnswer) map[string]int
}{
	{"/api/v1/portal/knowledge-pages/list?per_page=1", total(KindPage)},
	{"/api/v1/portal/catalog/tables/list?per_page=1", total(KindTable)},
	{"/api/v1/portal/catalog/definitions/list?per_page=1", definitions},
	{"/api/v1/portal/knowledge/insights/list?per_page=1", total(KindInsight)},
	{"/api/v1/portal/memory/records/list?per_page=1", total(KindMemory)},
	{"/api/v1/portal/assets/list?per_page=1", total(KindAsset)},
	{"/api/v1/resources?limit=1", total(KindFile)},
	{"/api/v1/portal/prompts/list?show=library&per_page=1", func(a listAnswer) map[string]int { return map[string]int{KindPrompt: a.Shows.All} }},
	{"/api/v1/portal/scripts/list?per_page=1", total(KindAutomation)},
	{"/api/v1/portal/calls/list?per_page=1", total(KindCall)},
	{"/api/v1/portal/sessions/list?per_page=1", total(KindSession)},
	{"/api/v1/apis/list?per_page=200", operations},
	{"/api/v1/portal/attribute-groups", attributes},
}

// listAnswer is what the lists answer, as far as a number is read from it.
type listAnswer struct {
	Total   int `json:"total"`
	Filters struct {
		Kind []struct {
			Value string `json:"value"`
			Count int    `json:"count"`
		} `json:"kind"`
	} `json:"filters"`
	Shows struct {
		All int `json:"all"`
	} `json:"shows"`
	Items []struct {
		Operations int `json:"operations"`
	} `json:"items"`
	Groups []struct {
		Attributes []struct{} `json:"attributes"`
	} `json:"groups"`
}

func total(kind string) func(listAnswer) map[string]int {
	return func(a listAnswer) map[string]int { return map[string]int{kind: a.Total} }
}

func definitions(a listAnswer) map[string]int {
	out := map[string]int{KindTerm: 0, KindTag: 0}
	for _, v := range a.Filters.Kind {
		if strings.HasPrefix(v.Value, "glossary") {
			out[KindTerm] += v.Count
		} else {
			out[KindTag] += v.Count
		}
	}
	return out
}

func operations(a listAnswer) map[string]int {
	n := 0
	for _, it := range a.Items {
		n += it.Operations
	}
	return map[string]int{KindOperation: n}
}

func attributes(a listAnswer) map[string]int {
	n := 0
	for _, g := range a.Groups {
		n += len(g.Attributes)
	}
	return map[string]int{KindAttribute: n}
}

// held asks every list for its number, as the caller of r.
func held(r *http.Request, routes http.Handler, connections int) []Held {
	calls := make([]bulkroute.Call, 0, len(counted))
	for _, c := range counted {
		calls = append(calls, bulkroute.Call{Method: http.MethodGet, Path: c.path})
	}
	numbers := map[string]int{KindConnection: connections}
	for i, a := range bulkroute.Ask(r, routes, calls) {
		var got listAnswer
		if a.Status != http.StatusOK || json.Unmarshal(a.Body, &got) != nil {
			continue
		}
		maps.Copy(numbers, counted[i].of(got))
	}
	out := make([]Held, 0, len(kinds))
	for _, k := range kinds {
		one := Held{Kind: k.name}
		if n, ok := numbers[k.name]; ok {
			one.Count = &n
		}
		out = append(out, one)
	}
	return out
}
