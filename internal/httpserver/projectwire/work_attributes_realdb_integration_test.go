//go:build integration

package projectwire

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/auth"
)

// admin asks an admin route, which has to answer want.
func (m mounted) admin(want int, method, path, body string) map[string]any {
	m.t.Helper()
	r := httptest.NewRequest(method, "/api/v1/admin"+path, strings.NewReader(body))
	w := httptest.NewRecorder()
	m.routes.ServeHTTP(w, r)
	require.Equal(m.t, want, w.Code, "%s %s: %s", method, path, w.Body.String())
	out := map[string]any{}
	if w.Body.Len() > 0 {
		require.NoError(m.t, json.Unmarshal(w.Body.Bytes(), &out), w.Body.String())
	}
	return out
}

// tool is manage_project as who calls it: the text of the answer, and whether
// it is an error.
func (m mounted) tool(who string, args map[string]any) (text string, failed bool) {
	m.t.Helper()
	srv := m.p.MCPServer()
	srv.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if auth.GetToken(ctx) == "" { // a call before this one left its own layer below
				ctx = auth.WithToken(ctx, "key-"+who)
			}
			return next(ctx, method, req)
		}
	})
	near, far := mcp.NewInMemoryTransports()
	at, err := srv.Connect(m.t.Context(), near, nil)
	require.NoError(m.t, err)
	defer func() { _ = at.Close() }()
	c, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(m.t.Context(), far, nil)
	require.NoError(m.t, err)
	defer func() { _ = c.Close() }()
	res, err := c.CallTool(m.t.Context(), &mcp.CallToolParams{Name: "manage_project", Arguments: args})
	require.NoError(m.t, err)
	for _, part := range res.Content {
		if tc, ok := part.(*mcp.TextContent); ok {
			text += tc.Text
		}
	}
	return text, res.IsError
}

// answered is what the tool answers when it answers.
func (m mounted) answered(who string, args map[string]any) map[string]any {
	m.t.Helper()
	text, failed := m.tool(who, args)
	require.False(m.t, failed, text)
	out := map[string]any{}
	require.NoError(m.t, json.Unmarshal([]byte(text), &out), text)
	return out
}

// within reads a path of keys and indexes.
func within(v any, path ...any) any {
	for _, p := range path {
		switch at := p.(type) {
		case string:
			o, _ := v.(map[string]any)
			v = o[at]
		case int:
			l, _ := v.([]any)
			if at >= len(l) {
				return nil
			}
			v = l[at]
		}
	}
	return v
}

func str(v any) string { s, _ := v.(string); return s }

func list(v any) []any { l, _ := v.([]any); return l }

// valuesOf is the text of each value of the groups of an epic or a work item,
// by <group>.<attribute>.
func valuesOf(groups any) map[string]string {
	out := map[string]string{}
	for _, g := range list(groups) {
		for _, a := range list(within(g, "attributes")) {
			for _, v := range list(within(a, "values")) {
				out[str(within(g, "key"))+"."+str(within(a, "key"))] = str(within(v, "text"))
			}
		}
	}
	return out
}

const planning = `{"label":"Planning","kinds":["work_item"],"on_every_work_item":true}`

// office is a mounted platform with a project of priya's that sam is a Member
// of, a sub-project of it, and another project of priya's.
type office struct {
	mounted
	web, sub, other string
}

func opened(t *testing.T) office {
	m := mount(t)
	o := office{mounted: m}
	o.web = str(m.ask(priya, http.StatusCreated, http.MethodPost, "/projects", `{"name":"Website"}`)["id"])
	m.ask(priya, http.StatusOK, http.MethodPost, "/projects/"+o.web+"/members", `{"members":[{"persona":"web-team","role":"member"}]}`)
	o.sub = str(m.ask(priya, http.StatusCreated, http.MethodPost, "/projects", `{"name":"Checkout","parent":"`+o.web+`"}`)["id"])
	o.other = str(m.ask(priya, http.StatusCreated, http.MethodPost, "/projects", `{"name":"Warehouse"}`)["id"])
	m.ask(priya, http.StatusOK, http.MethodPost, "/projects/"+o.other+"/members", `{"members":[{"persona":"web-team","role":"member"}]}`)
	return o
}

func (o office) work(who, project, body string) map[string]any {
	o.t.Helper()
	return o.ask(who, http.StatusCreated, http.MethodPost, "/projects/"+project+"/work", body)
}

// TestWorkAttributesRealDB (#3711): a group on every work item is filled in
// through the portal and through manage_project and reads the same in both, and
// each of the four ways to type a duration is one value.
func TestWorkAttributesRealDB(t *testing.T) {
	o := opened(t)
	o.admin(200, http.MethodPost, "/attribute-groups", planning)
	o.admin(200, http.MethodPost, "/attribute-groups/planning/attributes", `{"label":"Priority","type":"choice","show_in_lists":true,"options":[{"label":"High"},{"label":"Low"}]}`)
	o.admin(200, http.MethodPost, "/attribute-groups/planning/attributes", `{"label":"Estimate","type":"duration"}`)

	it := o.work(sam, o.web, `{"title":"Order the tills","attributes":{"planning":{"priority":"High","estimate":"1h 30m"}}}`)
	want := map[string]string{"planning.priority": "High", "planning.estimate": "1h 30m"}
	assert.Equal(t, want, valuesOf(it["attributes"]))
	assert.Equal(t, 1.0, it["version"], "values filled in as it is made are not a change of it")
	ref := str(it["reference"])
	at := "/projects/" + o.web + "/work/" + ref
	got := o.answered(sam, map[string]any{"command": "work_get", "ref": ref, "project": o.web})
	assert.Equal(t, want, valuesOf(within(got, "work_item", "attributes")), "the tool reads what the portal set")
	var minutes int
	require.NoError(t, o.p.DB().QueryRowContext(t.Context(), `SELECT v.number_value FROM item_attribute_values v JOIN attributes a ON a.id = v.attribute_id
		WHERE a.type = 'duration' AND v.item_kind = 'work_item' AND v.item_id = $1`, within(got, "work_item", "id")).Scan(&minutes))
	assert.Equal(t, 90, minutes, "kept in whole minutes")

	for _, typed := range []string{"2h 15m", "2.25h", "135m", "2:15"} {
		o.ask(sam, 200, http.MethodPatch, at, `{"attributes":{"planning":{"estimate":null}}}`)
		o.answered(sam, map[string]any{"command": "work_update", "ref": ref, "project": o.web, "attributes": map[string]any{"planning": map[string]any{"estimate": typed}}})
		assert.Equal(t, "2h 15m", valuesOf(within(o.get(sam, at), "work_item", "attributes"))["planning.estimate"], typed)
	}
	text, failed := o.tool(sam, map[string]any{"command": "work_update", "ref": ref, "project": o.web, "attributes": map[string]any{"planning": map[string]any{"estimate": "2"}}})
	assert.True(t, failed)
	assert.Contains(t, text, "write 2h for hours or 2m for minutes")
	assert.Contains(t, str(o.ask(sam, 400, http.MethodPatch, at, `{"attributes":{"planning":{"estimate":"2"}}}`)["detail"]), "write 2h for hours or 2m for minutes")

	// A string of JSON and work_items, as clients send them.
	many := o.answered(sam, map[string]any{"command": "work_create", "project": o.web, "work_items": `[
		{"title":"One","attributes":{"planning":{"priority":"Low"}}}, {"title":"Two","attributes":{"planning":{"priority":"Purple"}}}, {"title":"Three","attributes":"{\"planning\":{\"priority\":\"High\"}}"}]`})
	assert.Equal(t, "Low", valuesOf(within(many, "results", 0, "work_item", "attributes"))["planning.priority"])
	assert.Contains(t, str(within(many, "results", 1, "error")), "Priority")
	assert.Equal(t, "High", valuesOf(within(many, "results", 2, "work_item", "attributes"))["planning.priority"])
	assert.Len(t, list(o.answered(sam, map[string]any{"command": "work_list", "project": o.web})["work_items"]), 3, "a refused entry makes no item")

	// The history and the timeline name the attribute and never its value.
	whole := o.get(sam, at)
	history, err := json.Marshal(within(whole, "work_item", "history"))
	require.NoError(t, err)
	assert.Contains(t, string(history), `"to":"Estimate"`)
	assert.NotContains(t, string(history), "2h 15m")
	lines, err := json.Marshal(o.get(sam, "/projects/"+o.web+"/timeline/lines"))
	require.NoError(t, err)
	assert.Contains(t, string(lines), "Estimate")
	assert.NotContains(t, string(lines), "2h 15m")

	// A change of the item made against what stood before is refused.
	o.ask(sam, 409, http.MethodPatch, at, `{"base_version":1,"attributes":{"planning":{"priority":"Low"}}}`)
	// The item's own attributes card writes the same values.
	page := str(within(whole, "work_item", "id"))
	o.ask(sam, 200, http.MethodPatch, "/item-attributes?kind=work_item&id="+page, `{"attributes":{"planning":{"priority":"Low"}}}`)
	after := o.get(sam, at)
	assert.Equal(t, "Low", valuesOf(within(after, "work_item", "attributes"))["planning.priority"])
	before, _ := within(whole, "work_item", "version").(float64)
	assert.Equal(t, before+1, within(after, "work_item", "version"))
	o.ask(sam, 400, http.MethodPatch, "/item-attributes?kind=work_item&id="+page, `{"add_group":"planning"}`)

	// A credential is refused, naming the attribute.
	o.admin(200, http.MethodPost, "/attribute-groups/planning/attributes", `{"label":"Note","type":"text"}`)
	refusal := str(o.ask(sam, 400, http.MethodPatch, at, `{"title":"Renamed","attributes":{"planning":{"note":"AKIAIOSFODNN7EXAMPLQ"}}}`)["detail"])
	assert.Contains(t, refusal, "Note")
	assert.NotContains(t, refusal, "AKIA")
	assert.Equal(t, "Order the tills", within(o.get(sam, at), "work_item", "title"), "a refused value changes nothing else")
	o.ask(olga, 404, http.MethodGet, "/item-attributes?kind=work_item&id="+page, "")
}

// TestProjectTurnsAttributesOnRealDB (#3711): a Lead turns a group on for the
// work of one project; the ones below follow until they choose otherwise,
// another project's have none, and turned off the values are kept.
func TestProjectTurnsAttributesOnRealDB(t *testing.T) {
	o := opened(t)
	o.admin(200, http.MethodPost, "/attribute-groups", `{"label":"Billing","kinds":["work_item","epic"]}`)
	o.admin(200, http.MethodPost, "/attribute-groups/billing/attributes", `{"label":"Code","type":"text"}`)
	item := func(project, name string) string {
		return "/projects/" + project + "/work/" + str(o.work(sam, project, `{"title":"`+name+`"}`)["reference"])
	}
	own, below, away := item(o.web, "Own"), item(o.sub, "Below"), item(o.other, "Away")
	has := func(at string) bool { return len(list(within(o.get(sam, at), "work_item", "attributes"))) > 0 }
	assert.False(t, has(own))
	turn := func(who string, want int, project, body string) map[string]any {
		return o.ask(who, want, http.MethodPut, "/projects/"+project+"/attribute-groups/billing", body)
	}
	turn(sam, 403, o.web, `{"kind":"work_item","on":true}`)
	turn(olga, 404, o.web, `{"kind":"work_item","on":true}`)
	turn(priya, 400, o.web, `{"kind":"asset","on":true}`)
	turn(priya, 200, o.web, `{"kind":"work_item","on":true}`)
	assert.Equal(t, []bool{true, true, false}, []bool{has(own), has(below), has(away)})
	shown := list(o.get(sam, "/projects/"+o.sub+"/attribute-groups")["groups"])
	require.Len(t, shown, 2)
	assert.Equal(t, []any{"work_item", true, "epic", false}, []any{within(shown, 0, "kind"), within(shown, 0, "on"), within(shown, 1, "kind"), within(shown, 1, "on")})

	o.ask(sam, 200, http.MethodPatch, below, `{"attributes":{"billing":{"code":"B-7"}}}`)
	turn(priya, 200, o.sub, `{"kind":"work_item","on":false}`)
	assert.Equal(t, []bool{true, false}, []bool{has(own), has(below)})
	o.ask(sam, 400, http.MethodPatch, below, `{"attributes":{"billing":{"code":"B-8"}}}`)
	assert.Empty(t, list(o.get(sam, "/attribute-work/list?attr="+url.QueryEscape("billing.code:is:B-7"))["items"]), "a value turned off is found by nobody")
	turn(priya, 200, o.sub, `{"kind":"work_item","on":true}`)
	assert.Equal(t, "B-7", valuesOf(within(o.get(sam, below), "work_item", "attributes"))["billing.code"], "the value was kept")
	// Back to what the one above has, it follows it again.
	turn(priya, 200, o.web, `{"kind":"work_item","on":false}`)
	assert.Equal(t, []bool{false, false}, []bool{has(own), has(below)})
	lines, err := json.Marshal(o.get(sam, "/projects/"+o.web+"/timeline/lines"))
	require.NoError(t, err)
	assert.Contains(t, string(lines), "Billing")
	assert.Contains(t, string(lines), " to the work items")
}

// TestWorkAttributeFiltersAgreeRealDB (#3711): the list, the board, the archive,
// the tool and the numbers beside a filter keep the same items, by an
// attribute of the item or of its epic.
func TestWorkAttributeFiltersAgreeRealDB(t *testing.T) {
	o := opened(t)
	o.admin(200, http.MethodPost, "/attribute-groups", planning)
	o.admin(200, http.MethodPost, "/attribute-groups/planning/attributes", `{"label":"Priority","type":"choice","show_in_lists":true,"options":[{"label":"High"},{"label":"Low"}]}`)
	o.admin(200, http.MethodPost, "/attribute-groups/planning/attributes", `{"label":"Estimate","type":"duration"}`)
	o.admin(200, http.MethodPost, "/attribute-groups", `{"label":"Contract","kinds":["epic"],"on_every_epic":true}`)
	o.admin(200, http.MethodPost, "/attribute-groups/contract/attributes", `{"label":"Phase","type":"text"}`)
	epic := str(o.ask(sam, 201, http.MethodPost, "/projects/"+o.web+"/epics", `{"title":"Launch","attributes":{"contract":{"phase":"Signed"}}}`)["reference"])
	o.work(sam, o.web, `{"title":"A","state":"todo","epic":"`+epic+`","attributes":{"planning":{"priority":"High","estimate":"3h"}}}`)
	o.work(sam, o.web, `{"title":"B","state":"todo","attributes":{"planning":{"priority":"High","estimate":"30m"}}}`)
	o.work(sam, o.web, `{"title":"C","state":"todo","attributes":{"planning":{"priority":"Low"}}}`)
	put := str(o.work(sam, o.web, `{"title":"D","state":"closed","outcome":"done","attributes":{"planning":{"priority":"High"}}}`)["reference"])
	o.ask(priya, 200, http.MethodPost, "/projects/"+o.web+"/work-archive", `{"refs":["`+put+`"]}`)

	at := "/projects/" + o.web
	for filter, want := range map[string]struct {
		live, archived int
		tool           map[string]any
	}{
		"planning.priority:is:High":  {2, 1, map[string]any{"planning.priority": "High"}},
		"planning.priority:not_set:": {0, 0, map[string]any{"planning.priority": map[string]any{"op": "not_set"}}},
		"planning.estimate:after:1h": {1, 0, map[string]any{"planning.estimate": map[string]any{"op": "after", "value": "1h"}}},
		"planning.estimate:not_set:": {1, 1, map[string]any{"planning.estimate": map[string]any{"op": "not_set"}}},
		"contract.phase:is:signed":   {1, 0, map[string]any{"contract.phase": "signed"}},
	} {
		q := "?attr=" + url.QueryEscape(filter)
		l := o.get(sam, at+"/work/list"+q)
		assert.EqualValues(t, want.live, l["total"], filter)
		assert.EqualValues(t, want.live, l["all"], filter)
		assert.EqualValues(t, want.live, numbered(l, "state", "todo"), filter)
		assert.EqualValues(t, want.live, o.get(sam, "/work/list"+q)["total"], filter)
		assert.EqualValues(t, want.archived, o.get(sam, at+"/work/list"+q+"&archived=true")["total"], filter)
		assert.EqualValues(t, want.archived, o.get(sam, at+"/work-archive"+q)["total"], filter)
		b := o.get(sam, at+"/work"+q)
		assert.Len(t, list(b["items"]), want.live, filter)
		assert.EqualValues(t, 3-want.live, b["hidden"], filter)
		assert.Len(t, list(o.answered(sam, map[string]any{"command": "work_list", "project": o.web, "attributes": want.tool})["work_items"]), want.live, filter)
		assert.Len(t, list(o.answered(sam, map[string]any{"command": "work_list", "attributes": want.tool})["work_items"]), want.live, filter)
		assert.EqualValues(t, want.archived, o.answered(sam, map[string]any{"command": "work_list", "project": o.web, "archived": true, "attributes": want.tool})["total"], filter)
	}
	b := o.get(sam, at+"/work?attr="+url.QueryEscape("planning.priority:is:High"))
	assert.Equal(t, []any{"attr.planning.priority", "Priority", "High"}, []any{within(b, "items", 0, "shown", 0, "filter"), within(b, "items", 0, "shown", 0, "label"), within(b, "items", 0, "shown", 0, "values", 0)})
	assert.Nil(t, within(b, "items", 0, "shown", 1), "Estimate is not marked to show in lists")
	epics := o.answered(sam, map[string]any{"command": "epics", "project": o.web, "attributes": map[string]any{"contract.phase": "Signed"}})
	require.Len(t, list(epics["epics"]), 1)
	assert.Equal(t, "Signed", valuesOf(within(epics, "epics", 0, "attributes"))["contract.phase"])
	assert.Equal(t, 0.0, o.get(olga, "/work/list?attr="+url.QueryEscape("planning.priority:is:High"))["total"], "nothing of a project not opened")
	found := o.get(sam, "/attribute-work/list?attr="+url.QueryEscape("planning.priority:is:High"))
	assert.Equal(t, 2.0, found["total"])
}

// numbered is what a list counts for one value of a filter.
func numbered(l map[string]any, filter, value string) any {
	for _, v := range list(within(l, "filters", filter)) {
		if within(v, "value") == value {
			return within(v, "count")
		}
	}
	return 0
}

// TestLeadsOnlyAttributeOfWorkRealDB (#3711): a Member gets neither the value,
// the name nor a count of an attribute for Leads only, and a filter by it is
// refused in the words used for one that does not exist.
func TestLeadsOnlyAttributeOfWorkRealDB(t *testing.T) {
	o := opened(t)
	o.admin(200, http.MethodPost, "/attribute-groups", planning)
	o.admin(200, http.MethodPost, "/attribute-groups/planning/attributes", `{"label":"Margin","type":"text","visibility":"managers","show_in_lists":true}`)
	ref := str(o.work(priya, o.web, `{"title":"Order the tills","state":"todo","attributes":{"planning":{"margin":"thin kestrel"}}}`)["reference"])
	at := "/projects/" + o.web
	o.ask(priya, 200, http.MethodPatch, at+"/work/"+ref, `{"attributes":{"planning":{"margin":"wide kestrel"}}}`)
	page := str(within(o.get(priya, at+"/work/"+ref), "work_item", "id"))
	for _, path := range []string{
		at + "/work/" + ref, at + "/work", at + "/work/list", "/work/list", "/item-attributes?kind=work_item&id=" + page, at + "/timeline/lines", at + "/timeline",
		at + "/attribute-groups", "/attribute-groups?kind=work_item",
	} {
		lead, err := json.Marshal(o.get(priya, path))
		require.NoError(t, err)
		assert.Contains(t, string(lead), "Margin", "a Lead reads it at %s", path)
		member, err := json.Marshal(o.get(sam, path))
		require.NoError(t, err)
		assert.NotContains(t, string(member), "argin", path)
		assert.NotContains(t, string(member), "kestrel", path)
	}
	for _, command := range []string{"work_get", "work_list"} {
		text, failed := o.tool(sam, map[string]any{"command": command, "project": o.web, "ref": ref})
		require.False(t, failed, text)
		assert.NotContains(t, text, "argin")
	}
	for _, path := range []string{at + "/work", at + "/work/list", "/work/list", at + "/work-archive", "/attribute-work/list"} {
		ask := func(who string, want int, attr string) string {
			return str(o.ask(who, want, http.MethodGet, path+"?attr="+url.QueryEscape(attr), "")["detail"])
		}
		ask(priya, 200, "planning.margin:set:")
		for _, how := range []string{":set:", ":not_set:", ":is:wide kestrel", ":id:atv_1"} {
			hidden, missing := ask(sam, 400, "planning.margin"+how), ask(sam, 400, "planning.nothing"+how)
			assert.Equal(t, strings.ReplaceAll(missing, "nothing", "margin"), hidden, path+how)
		}
	}
	for _, args := range []map[string]any{
		{"command": "work_list", "project": o.web, "attributes": map[string]any{"planning.margin": "x"}},
		{"command": "work_list", "attributes": map[string]any{"planning.margin": "x"}},
		{"command": "work_update", "project": o.web, "ref": ref, "attributes": map[string]any{"planning": map[string]any{"margin": "x"}}},
	} {
		text, failed := o.tool(sam, args)
		assert.True(t, failed, text)
		assert.NotContains(t, text, "Margin")
	}
	assert.Equal(t, 1.0, o.get(priya, "/work/list?attr="+url.QueryEscape("planning.margin:set:"))["total"])

	// Someone who leads another project filters every project by it and gets the
	// work they lead; the project where they are a Member refuses it.
	own := str(o.ask(sam, 201, http.MethodPost, "/projects", `{"name":"Own"}`)["id"])
	o.work(sam, own, `{"title":"Mine","state":"todo","attributes":{"planning":{"margin":"own kestrel"}}}`)
	every := o.get(sam, "/work/list?attr="+url.QueryEscape("planning.margin:set:"))
	assert.Equal(t, 1.0, every["total"])
	assert.Equal(t, own, within(every, "items", 0, "project"))
	assert.Equal(t, 0.0, o.get(sam, "/work/list?attr="+url.QueryEscape("planning.margin:not_set:"))["total"], "nor does it say that an item has none")
	for _, path := range []string{at + "/work", at + "/work/list", at + "/work-archive"} {
		hidden := str(o.ask(sam, 400, http.MethodGet, path+"?attr="+url.QueryEscape("planning.margin:set:"), "")["detail"])
		missing := str(o.ask(sam, 400, http.MethodGet, path+"?attr="+url.QueryEscape("planning.nothing:set:"), "")["detail"])
		assert.Equal(t, strings.ReplaceAll(missing, "nothing", "margin"), hidden, path)
	}
}

// TestAGroupForKnowledgePagesReachesNoWorkRealDB (#3711): epics and work items
// are pages beneath, and a group for knowledge pages is offered to none, added
// to none, and read on none a release before this put it on.
func TestAGroupForKnowledgePagesReachesNoWorkRealDB(t *testing.T) {
	o := opened(t)
	o.admin(200, http.MethodPost, "/attribute-groups", `{"label":"Filing","kinds":["knowledge_page"]}`)
	o.admin(200, http.MethodPost, "/attribute-groups/filing/attributes", `{"label":"Shelf","type":"text"}`)
	it := o.work(sam, o.web, `{"title":"Order the tills"}`)
	page, ref := str(it["id"]), str(it["reference"])
	o.ask(priya, 403, http.MethodPatch, "/item-attributes?kind=knowledge_page&id="+page, `{"add_group":"filing"}`)
	o.ask(priya, 400, http.MethodPatch, "/item-attributes?kind=work_item&id="+page, `{"attributes":{"filing":{"shelf":"S-9"}}}`)

	db := o.p.DB()
	var attr string
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT a.id FROM attributes a JOIN attribute_groups g ON g.id = a.group_id WHERE g.key = 'filing'`).Scan(&attr))
	_, err := db.ExecContext(t.Context(), `INSERT INTO item_attribute_groups (item_kind, item_id, group_id) SELECT 'knowledge_page', $1, group_id FROM attributes WHERE id = $2`, page, attr)
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), `INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, position, text_value, match_text) VALUES ('atv_old', 'knowledge_page', $1, $2, 0, 'S-9', 's-9')`, page, attr)
	require.NoError(t, err)
	for _, path := range []string{"/item-attributes?kind=knowledge_page&id=" + page, "/item-attributes?kind=work_item&id=" + page, "/projects/" + o.web + "/work/" + ref} {
		body, err := json.Marshal(o.get(priya, path))
		require.NoError(t, err)
		assert.NotContains(t, string(body), "Shelf", path)
		assert.NotContains(t, string(body), "S-9", path)
	}
	assert.Equal(t, 0.0, o.get(priya, "/attribute-work/list?attr="+url.QueryEscape("filing.shelf:is:S-9"))["total"])
	for _, g := range list(o.admin(200, http.MethodGet, "/attribute-groups", "")["groups"]) {
		if within(g, "key") == "filing" {
			assert.EqualValues(t, 0, within(g, "uses", "knowledge_page"), "counted on none")
			assert.EqualValues(t, 0, within(g, "attributes", 0, "uses"))
		}
	}

	// The page the project keeps in Knowledge takes it as before.
	kept := str(o.ask(sam, 200, http.MethodPost, "/projects/"+o.web+"/pages", `{"title":"Tills","body":"How they work."}`)["id"])
	o.ask(priya, 200, http.MethodPatch, "/item-attributes?kind=knowledge_page&id="+kept, `{"add_group":"filing","attributes":{"filing":{"shelf":"S-9"}}}`)
	assert.Equal(t, 1.0, o.get(priya, "/attribute-work/list?attr="+url.QueryEscape("filing.shelf:is:S-9"))["total"])
}
