//go:build integration

package upgrade

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/test/toolsurface"
)

// from and candidate are what `make upgrade-test` names: the last final
// release, or the candidate a deployment runs when UPGRADE_FROM says so, and
// the Linux build of this tree.
func from(t *testing.T) (tag, candidate string) {
	t.Helper()
	tag, candidate = os.Getenv("UPGRADE_FROM"), os.Getenv("UPGRADE_BINARY")
	if !regexp.MustCompile(`^v\d+\.\d+\.\d+(-rc\d+)?$`).MatchString(tag) || candidate == "" {
		t.Fatalf("UPGRADE_FROM=%q UPGRADE_BINARY=%q: run `make upgrade-test`, in a checkout that has the tags", tag, candidate)
	}
	if _, err := os.Stat(candidate); err != nil {
		t.Fatal(err)
	}
	return tag, candidate
}

// written is what one release wrote, named so that another can be asked for it.
type written struct {
	mark                                      string
	asset, page, memory, script, conn, person string
	// project has the first page it was made with, and retitled one whose first
	// page a person gave another title.
	project, retitled string
	// item is a work item of the project, by its reference; "" when the release
	// has none (before v1.195.0).
	item string
	// named is that the release already named the first page after its project
	// (#3590, v1.200.0-rc3), so that the upgrade has nothing to rename.
	named bool
}

// write makes one of each thing a deployment keeps, through the tools and
// routes a person's client uses.
func write(c *client, mark string) written {
	t := c.p.stack.t
	t.Helper()
	w := written{mark: mark, script: "upgrade-" + mark, conn: "crm-" + mark, person: "analyst-" + mark}
	w.asset = text(c.call("save_asset", map[string]any{
		"name": "Report " + mark, "content": "# Report\n\nasset " + mark + "\n", "content_type": "text/markdown", "description": "Upgrade test.",
	}), "asset_id")
	w.page = text(c.rest(http.MethodPost, "/api/v1/portal/knowledge-pages", map[string]any{
		"slug": "upgrade-" + mark, "title": "Page " + mark, "body": "page " + mark, "force_new": true,
	}), "id")
	w.memory = text(c.call("memory_capture", map[string]any{"type": "personal_preference", "content": "memory " + mark}), "id")
	c.rest(http.MethodPost, "/api/v1/admin/personas", map[string]any{
		"name": w.person, "display_name": "Persona " + mark, "roles": []string{"role_" + mark}, "allow_tools": []string{"search"}, "allow_connections": []string{"*"},
	})
	c.rest(http.MethodPut, "/api/v1/admin/connection-instances/api/"+w.conn, map[string]any{
		"description": "connection " + mark,
		"config": map[string]any{
			"base_url": c.p.stack.upstream.url(), "auth_mode": "bearer", "credential": c.p.stack.secret, "connection_name": w.conn,
		},
	})
	w.project = text(c.call("manage_project", map[string]any{"command": "create", "name": "Harbor " + mark}), "id")
	w.retitled = text(c.call("manage_project", map[string]any{"command": "create", "name": "Pier " + mark}), "id")
	w.named = text(firstPage(c, w.project), "title") == "About Harbor "+mark
	c.rest(http.MethodPut, "/api/v1/portal/knowledge-pages/"+text(firstPage(c, w.retitled), "id"), map[string]any{
		"title": "Start here " + mark, "body": "start " + mark, "tags": []string{},
	})
	w.fillIn(c)
	w.saveScript(c)
	c.call("manage_script", map[string]any{"command": "handler_set", "name": w.script, "kind": "schedule", "cron": "* * * * *", "timezone": "UTC"})
	for what, id := range map[string]string{"asset": w.asset, "page": w.page, "memory": w.memory, "project": w.project, "second project": w.retitled} {
		if id == "" {
			t.Fatalf("%s: the %s it wrote has no id", c.p.container, what)
		}
	}
	return w
}

// fillIn puts a group of attributes on every project, gives the project a value
// of it, and adds a work item with its own fields filled in (#3711).
func (w *written) fillIn(c *client) {
	c.p.stack.t.Helper()
	const groups = "/api/v1/admin/attribute-groups"
	group := text(c.rest(http.MethodPost, groups, map[string]any{
		"label": "Client " + w.mark, "description": "Upgrade test.", "visibility": "readers", "kinds": []string{"project"}, "on_every_project": true, "new": true,
	}), "key")
	code := text(c.rest(http.MethodPost, groups+"/"+group+"/attributes", map[string]any{"label": "Code", "type": "text", "new": true}), "key")
	c.call("manage_project", map[string]any{
		"command": "update", "project": w.project, "attributes": map[string]any{group: map[string]any{code: "code " + w.mark}},
	})
	if !hasWork(c, w.project) {
		return
	}
	item, _ := c.call("manage_project", map[string]any{
		"command": "work_create", "project": w.project, "title": "Item " + w.mark, "state": "blocked", "blocked_reason": "reason " + w.mark, "due": "2030-03-01",
	})["work_item"].(map[string]any)
	if w.item = text(item, "reference"); w.item == "" {
		c.p.stack.t.Fatalf("%s: the work item it wrote has no reference", c.p.container)
	}
}

// hasWork is whether the release has work items, which came in v1.195.0.
func hasWork(c *client, project string) bool {
	t := c.p.stack.t
	t.Helper()
	_, err := c.try(t.Context(), "manage_project", map[string]any{"command": "work_list", "project": project})
	if err != nil && !strings.Contains(err.Error(), "is not one of command's values") {
		t.Fatalf("%s: %v", c.p.container, err)
	}
	return err == nil
}

// firstPage is the first page of a project.
func firstPage(c *client, project string) map[string]any {
	c.p.stack.t.Helper()
	page, _ := c.call("manage_project", map[string]any{"command": "get", "project": project})["brief"].(map[string]any)
	return page
}

// namesFirstPages checks what the upgrade made of the first pages (#3590): one
// that had its first title is named after its project, as a version made by the
// platform, and one a person retitled is as it was.
func (w written) namesFirstPages(c *client) {
	t := c.p.stack.t
	t.Helper()
	page := firstPage(c, w.project)
	if got, want := text(page, "title"), "About Harbor "+w.mark; got != want {
		t.Errorf("the first page of a project is titled %q, want %q", got, want)
	}
	if w.named {
		return
	}
	versions := c.rest(http.MethodGet, "/api/v1/portal/projects/"+w.project+"/pages/"+text(page, "id")+"/versions/list", nil)
	if said := fmt.Sprint(versions); !strings.Contains(said, "platform") || !strings.Contains(said, "Named after the project") {
		t.Errorf("the page's history does not say that the platform renamed it: %v", versions)
	}
	kept := firstPage(c, w.retitled)
	if text(kept, "title") != "Start here "+w.mark || text(kept, "body") != "start "+w.mark {
		t.Errorf("a first page that a person retitled was changed: %v", kept)
	}
}

// saveScript saves the script with the test a save needs, which replays a
// draft of it, as an author's client does.
func (w written) saveScript(c *client) {
	t := c.p.stack.t
	t.Helper()
	source := "def main():\n    \"\"\"Answers its mark.\"\"\"\n    platform.result({\"mark\": \"script " + w.mark + "\"})\n"
	recording := text(c.call("manage_script", map[string]any{"command": "run_draft", "name": w.script, "source": source}), "recording")
	source += "\ndef test_mark():\n    \"\"\"The draft replays to its mark.\"\"\"\n    testing.replay(\"" + recording + "\")\n" +
		"    main()\n    assert.eq(testing.outputs().result[\"mark\"], \"script " + w.mark + "\")\n"
	saved := c.call("manage_script", map[string]any{"command": "create", "name": w.script, "description": "Upgrade test.", "source": source})
	if text(saved, "status") != "created" {
		t.Fatalf("%s did not save the script: %v", c.p.container, saved)
	}
}

// readBack asks c for each thing another release wrote.
func (w written) readBack(c *client) {
	t := c.p.stack.t
	t.Helper()
	answers := map[string]map[string]any{
		"asset " + w.mark:      c.call("manage_asset", map[string]any{"action": "get_content", "asset_id": w.asset}),
		"page " + w.mark:       c.rest(http.MethodGet, "/api/v1/portal/knowledge-pages/"+w.page, nil),
		"memory " + w.mark:     c.call("memory_manage", map[string]any{"command": "list", "limit": 50}),
		"Persona " + w.mark:    c.rest(http.MethodGet, "/api/v1/admin/personas/"+w.person, nil),
		"connection " + w.mark: c.rest(http.MethodGet, "/api/v1/admin/connection-instances/api/"+w.conn, nil),
		"script " + w.mark:     c.call("manage_script", map[string]any{"command": "get", "name": w.script}),
		"code " + w.mark:       c.call("manage_project", map[string]any{"command": "get", "project": w.project}),
	}
	if w.item != "" && hasWork(c, w.project) {
		answers["reason "+w.mark] = c.call("manage_project", map[string]any{"command": "work_get", "project": w.project, "ref": w.item})
	}
	for what, answer := range answers {
		if !strings.Contains(fmt.Sprint(answer), what) {
			t.Errorf("%s does not read back %q", c.p.container, what)
		}
	}
	w.callConnection(c)
}

// callConnection calls the upstream through the stored connection. The
// upstream answers whether the secret arrived, which is how it is known to
// decrypt.
func (w written) callConnection(c *client) {
	t := c.p.stack.t
	t.Helper()
	before := c.p.stack.upstream.good.Load()
	c.call("api_invoke_endpoint", map[string]any{"connection": w.conn, "method": "GET", "path": "/whoami"})
	if c.p.stack.upstream.good.Load() == before {
		t.Errorf("%s: the upstream was not called with the stored secret", c.p.container)
	}
}

// awaitScheduledRun waits for the schedule to run the script after since.
func (w written) awaitScheduledRun(c *client, since time.Time) {
	c.p.stack.t.Helper()
	c.p.stack.eventually("a scheduled run of "+w.script+" on "+c.p.container, 150*time.Second, func() error {
		out, err := c.try(c.p.stack.t.Context(), "manage_script", map[string]any{"command": "runs", "name": w.script, "limit": 20})
		if err != nil {
			return err
		}
		runs, _ := out["runs"].([]any)
		for _, r := range runs {
			run, _ := r.(map[string]any)
			at, err := time.Parse(time.RFC3339Nano, text(run, "started_at"))
			if err == nil && at.After(since) && text(run, "status") == "succeeded" {
				return nil
			}
		}
		return fmt.Errorf("%d runs, none that succeeded since %s: %.600s", len(runs), since.UTC().Format(time.RFC3339), fmt.Sprint(runs))
	})
}

// surface is a release's tools, every one the platform has: a toolkit the
// configuration left off would hide what it lost.
func surface(c *client) toolsurface.Surface {
	t := c.p.stack.t
	t.Helper()
	res, err := c.session.ListTools(t.Context(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("%s: tools/list: %v", c.p.container, err)
	}
	s, err := toolsurface.OfTools(res.Tools)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// program is a stored key with a contact, and what it made on one release.
type program struct{ key, asset string }

func newProgram(c *client) program {
	t := c.p.stack.t
	t.Helper()
	made := c.rest(http.MethodPost, "/api/v1/admin/auth/keys", map[string]any{"name": "reports", "roles": []string{"admin"}, "email": "contact@example.com"})
	k := c.p.connectWith(text(made, "key"))
	out := program{key: k.key, asset: text(k.call("save_asset", map[string]any{
		"name": "Program report", "content": "# Report\n\nof a program\n", "content_type": "text/markdown", "description": "Upgrade test.",
	}), "asset_id")}
	k.call("manage_prompt", map[string]any{"command": "create", "name": "program-prompt", "content": "Of a program."})
	return out
}

// isItself asks, on a later release, as the key: it acts under its own
// address, has what it made, and its contact is still there to ask.
func (k program) isItself(p *platform) {
	t := p.stack.t
	t.Helper()
	c := p.connectWith(k.key)
	if me := c.rest(http.MethodGet, "/api/v1/portal/me", nil); text(me, "email") != "reports@apikey.local" || text(me, "user_id") != "apikey:reports" {
		t.Errorf("the key acts as %v", me)
	}
	for what, answer := range map[string]map[string]any{
		"of a program":        c.call("manage_asset", map[string]any{"action": "get_content", "asset_id": k.asset}),
		"program-prompt":      c.call("manage_prompt", map[string]any{"command": "list"}),
		"contact@example.com": c.rest(http.MethodGet, "/api/v1/admin/api-keys/reports", nil),
	} {
		if !strings.Contains(fmt.Sprint(answer), what) {
			t.Errorf("the key does not read back %q: %.600s", what, fmt.Sprint(answer))
		}
	}
}

// retiredCaller is a script saved on the release before that makes a call this
// tree no longer takes; its name is "" when that release already refused it.
type retiredCaller struct{ name, source string }

// savesRetiredCall saves one that reads a site's file through manage_asset
// (#3692), and checks that the query the v1.200.1 notes carry names it on that
// release's database.
func savesRetiredCall(c *client) retiredCaller {
	t := c.p.stack.t
	t.Helper()
	k := retiredCaller{name: "upgrade-reads-a-site", source: `def main():
    """Reads a site's first page."""
    got = platform.call("manage_asset", {"action": "get_content", "asset_id": "mcp:site:docs/dev/index.html"})
    platform.result({"content": got["content"]})

def test_the_page_is_read():
    """The page's text is the result."""
    testing.answer("manage_asset", {"action": "get_content"}, {"content": "home"})
    main()
    assert.eq(testing.outputs().result["content"], "home")
`}
	saved, err := c.try(t.Context(), "manage_script", map[string]any{"command": "create", "name": k.name, "description": "Upgrade test.", "source": k.source})
	if strings.Contains(fmt.Sprint(err, saved), "call-no-longer-taken") {
		return retiredCaller{}
	}
	if err != nil || text(saved, "status") != "created" {
		t.Fatalf("%s did not save the script that reads a site: %v %v", c.p.container, err, saved)
	}
	query, err := os.ReadFile("testdata/v1.200.1-affected.sql")
	if err != nil {
		t.Fatal(err)
	}
	named := c.p.stack.psql(string(query))
	if !strings.Contains(named, "script|"+k.name+"|") || !strings.Contains(named, "mcp:site:") {
		t.Errorf("the notes' query does not name the script that reads a site: %q", named)
	}
	return k
}

// isRefused saves the script again, which is refused with the call to use.
func (k retiredCaller) isRefused(c *client) {
	t := c.p.stack.t
	t.Helper()
	if k.name == "" {
		return
	}
	saved, err := c.try(t.Context(), "manage_script", map[string]any{
		"command": "update", "name": k.name, "source": k.source + "\n# Read again.\n", "change_summary": "A comment.", "user_agreed": true,
	})
	if said := fmt.Sprint(err, saved); !strings.Contains(said, "manage_site command=get_content") || text(saved, "status") == "updated" {
		t.Errorf("saving a script that reads a site through manage_asset answered %s", said)
	}
}

// TestUpgrade stops the last release and starts this tree's build on its
// database and configuration (#2715): everything the old one stored reads
// back, its schedule still fires, its stored secret still works and is
// nowhere to be read, and no tool lost anything the removed list does not name.
func TestUpgrade(t *testing.T) {
	t.Parallel()
	tag, candidate := from(t)
	s := newStack(t)
	old := s.start("old", tag, "")
	c := old.connect()
	w := write(c, "before")
	w.readBack(c)
	program := newProgram(c)
	caller := savesRetiredCall(c)
	was := surface(c)
	old.stop()

	restarted := time.Now()
	next := s.start("new", tag, candidate)
	c = next.connect()
	w.readBack(c)
	w.namesFirstPages(c)
	write(c, "after").readBack(c)
	program.isItself(next)
	caller.isRefused(c)

	is := surface(c)
	for name := range toolsurface.Annotations {
		if _, ok := is[name]; !ok {
			t.Errorf("the configuration of this test lists no %s, so what it lost would not be seen: turn its toolkit on in testdata/platform.yaml", name)
		}
	}
	text, err := os.ReadFile("../toolsurface/removed-surface.txt")
	if err != nil {
		t.Fatal(err)
	}
	list, err := toolsurface.ParseList(string(text))
	if err != nil {
		t.Fatal(err)
	}
	for _, wrong := range toolsurface.Unlisted(toolsurface.ToolRemovals(was, is), list, tag, toolsurface.ToolKinds, is.StillTakes) {
		t.Error(wrong)
	}
	if strings.Contains(next.logs(), "unrecognized_keys") {
		t.Errorf("a configuration %s accepted holds keys this build does not (docs/library/stability.md): %s", tag, next.lastLines())
	}
	w.awaitScheduledRun(c, restarted)
	s.searchForSecret()
	s.restoresFromADump()
}

// TestRollingUpgrade starts this tree's build beside the last release, on one
// database (#2715). Its migrations apply while the last release serves, and
// that release's calls, reads and writes, succeed throughout and after: a
// schema stays usable by the release before it, which is the rule in
// docs/library/stability.md.
func TestRollingUpgrade(t *testing.T) {
	t.Parallel()
	tag, candidate := from(t)
	s := newStack(t)
	old := s.start("old", tag, "")
	c := old.connect()
	w := write(c, "before")
	before := s.schemaVersion()

	load := startLoad(t, old, w)
	load.await(len(load.calls) * 2)
	next := s.start("new", tag, candidate)
	after := s.schemaVersion()

	// The old release goes on for as long again, over the new schema, each
	// reading what the other writes.
	n := next.connect()
	w.readBack(n)
	w.namesFirstPages(n)
	write(n, "by-new").readBack(c)
	readsTopLevel(n, c)
	w.besideATopic(n, c)
	write(c, "by-old").readBack(n)
	w.talksInTheSameChats(n, c)
	load.await(load.done() + len(load.calls)*5)
	calls, failures := load.stop()
	for _, f := range failures[:min(len(failures), 10)] {
		t.Error(f)
	}
	if len(failures) > 0 {
		t.Errorf("%d of %d calls of %s failed while the schema moved from %s to %s", len(failures), calls, tag, before, after)
	}
	t.Logf("%s answered %d calls while the schema moved from %s to %s", tag, calls, before, after)

	old.stop()
	w.readBack(n)
	s.searchForSecret()
}

// readsTopLevel stores a file at the top level of a library with one release,
// where the one before kept none (#3637), and reads it with the other.
func readsTopLevel(with, reader *client) {
	t := with.p.stack.t
	t.Helper()
	made := with.call("manage_resource", map[string]any{
		"action": "create", "scope": "global", "path": "/", "filename": "top-level.txt",
		"display_name": "Top level", "description": "Upgrade test.", "content": "at the top", "content_type": "text/plain",
	})
	if text(made, "resource_id")+text(made, "id") == "" {
		t.Fatalf("%s stored no file at the top level: %v", with.p.container, made)
	}
	if list := reader.call("manage_resource", map[string]any{"action": "list"}); !strings.Contains(fmt.Sprint(list), "top-level.txt") {
		t.Errorf("%s does not list the file at the top level: %v", reader.p.container, list)
	}
}

// talksInTheSameChats writes in the project's chat and in General with one release
// while the one before, which has no General (#3768), lists and reads chats and writes
// in the project's. Neither loses a message of the other's.
func (w written) talksInTheSameChats(with, reader *client) {
	t := with.p.stack.t
	t.Helper()
	if _, err := reader.try(t.Context(), "manage_chat", map[string]any{"command": "list"}); err != nil {
		return // a release before the first with chats
	}
	with.call("manage_chat", map[string]any{"command": "send", "chat": "general", "text": "said in General"})
	with.call("manage_chat", map[string]any{"command": "send", "project": w.project, "text": "said by the new one"})
	reader.call("manage_chat", map[string]any{"command": "send", "project": w.project, "text": "said by the old one"})
	for _, c := range []*client{with, reader} {
		got := fmt.Sprint(c.call("manage_chat", map[string]any{"command": "read", "project": w.project}))
		if !strings.Contains(got, "said by the new one") || !strings.Contains(got, "said by the old one") {
			t.Errorf("%s reads in the project's chat %s", c.p.container, got)
		}
		if got := fmt.Sprint(c.call("manage_chat", map[string]any{"command": "list"})); !strings.Contains(got, w.project) {
			t.Errorf("%s does not list the project's chat: %s", c.p.container, got)
		}
	}
	if got := fmt.Sprint(with.call("manage_chat", map[string]any{"command": "read", "chat": "general"})); !strings.Contains(got, "said in General") {
		t.Errorf("%s reads in General %s", with.p.container, got)
	}
}

// besideATopic starts a topic of the project with one release, where the one
// before had none (#3597), and has both write in what they both know: a comment
// on the asset. A release that has topics reads this one, and one that has none
// does not answer it by its id. Its search finds a person's own words alone, so
// nobody else, an administrator included, finds the topic there.
func (w written) besideATopic(with, reader *client) {
	t := with.p.stack.t
	t.Helper()
	const words = "topic of a rolling upgrade"
	topic := text(with.call("manage_feedback", map[string]any{"action": "create", "project_id": w.project, "title": "Berth " + w.mark, "body": words}), "id")
	if topic == "" {
		t.Fatalf("%s started no topic", with.p.container)
	}
	said := text(reader.call("manage_feedback", map[string]any{"action": "create", "asset_id": w.asset, "body": "comment beside a topic"}), "id")
	for _, c := range []*client{with, reader} {
		if got := c.call("manage_feedback", map[string]any{"action": "list", "asset_id": w.asset, "messages": true}); said == "" || !strings.Contains(fmt.Sprint(got), "comment beside a topic") {
			t.Errorf("%s does not read the comment %s wrote beside a topic: %v", c.p.container, reader.p.container, got)
		}
	}
	got := with.call("manage_feedback", map[string]any{"action": "get", "thread_id": topic})
	if !strings.Contains(fmt.Sprint(got), words) {
		t.Errorf("%s does not read back the topic it started: %v", with.p.container, got)
	}
	if _, err := reader.try(t.Context(), "manage_feedback", map[string]any{"action": "list", "project_id": w.project}); err == nil {
		return
	}
	if got, err := reader.try(t.Context(), "manage_feedback", map[string]any{"action": "get", "thread_id": topic}); err == nil {
		t.Errorf("%s, which has no topics, answers one: %v", reader.p.container, got)
	}
	made := with.rest(http.MethodPost, "/api/v1/admin/auth/keys", map[string]any{"name": "beside-a-topic", "roles": []string{"admin"}})
	if got := reader.p.connectWith(text(made, "key")).call("search", map[string]any{"intent": words}); strings.Contains(fmt.Sprint(got), topic) {
		t.Errorf("%s, which has no topics, finds one for somebody who did not write it: %v", reader.p.container, got)
	}
}

// load is people using a release without pause.
type load struct {
	calls    []step
	mu       sync.Mutex
	n        int
	failures []string
	cancel   context.CancelFunc
	wait     sync.WaitGroup
	t        *testing.T
}

type step struct {
	name string
	do   func(ctx context.Context, c *client, i int) error
}

// steps is the load's calls: a read and a write of every store a release
// keeps, so a migration that breaks the last release's SQL is met.
func steps(w written) []step {
	var out []step
	projects := []map[string]any{{"command": "list"}}
	if w.item != "" {
		projects = append(projects,
			map[string]any{"command": "work_get", "project": w.project, "ref": w.item}, map[string]any{"command": "work_list", "project": w.project},
			map[string]any{"command": "work_update", "project": w.project, "ref": w.item, "due": "2030-04-01"}, map[string]any{"command": "epics", "project": w.project})
	}
	for tool, args := range map[string][]map[string]any{
		"search":              {{"intent": "report"}},
		"list_connections":    {{}},
		"manage_asset":        {{"action": "list"}, {"action": "get_content", "asset_id": w.asset}, {"action": "update", "asset_id": w.asset, "description": "Under load."}},
		"manage_script":       {{"command": "list"}, {"command": "get", "name": w.script}, {"command": "runs", "name": w.script}, {"command": "handler_list", "name": w.script}},
		"memory_manage":       {{"command": "list"}},
		"manage_prompt":       {{"command": "list"}},
		"manage_resource":     {{"action": "list"}},
		"manage_project":      projects,
		"manage_site":         {{"command": "list"}},
		"manage_application":  {{"command": "list"}},
		"manage_table":        {{"action": "list", "reference": "mcp:asset:" + w.asset}},
		"manage_feedback":     {{"action": "list"}},
		"run_script":          {{"name": w.script}},
		"api_invoke_endpoint": {{"connection": w.conn, "method": "GET", "path": "/whoami"}},
	} {
		for _, a := range args {
			name := tool
			if v := text(a, "action") + text(a, "command"); v != "" {
				name += " " + v
			}
			out = append(out, step{name, func(ctx context.Context, c *client, _ int) error {
				_, err := c.try(ctx, tool, a)
				return err
			}})
		}
	}
	for name, tool := range map[string]string{"save": "save_asset", "capture": "memory_capture", "comment": "manage_feedback"} {
		out = append(out, step{tool, func(ctx context.Context, c *client, i int) error {
			args := map[string]any{"name": fmt.Sprintf("Load %d", i), "content": fmt.Sprintf("load %d", i), "content_type": "text/plain", "description": "Load."}
			switch name {
			case "capture":
				args = map[string]any{"type": "personal_preference", "content": fmt.Sprintf("a memory kept under load %d", i)}
			case "comment":
				args = map[string]any{"action": "create", "asset_id": w.asset, "body": fmt.Sprintf("a comment under load %d", i)}
			}
			_, err := c.try(ctx, tool, args)
			return err
		}})
	}
	for _, path := range []string{
		"/api/v1/portal/assets", "/api/v1/portal/knowledge-pages", "/api/v1/portal/projects", "/api/v1/portal/sites", "/api/v1/portal/knowledge-pages/" + w.page,
		"/api/v1/admin/personas", "/api/v1/admin/connection-instances", "/api/v1/admin/audit/events",
	} {
		out = append(out, step{"GET " + path, func(ctx context.Context, c *client, _ int) error {
			_, err := c.tryREST(ctx, http.MethodGet, path, nil)
			return err
		}})
	}
	slices.SortFunc(out, func(a, b step) int { return strings.Compare(a.name, b.name) })
	return out
}

// loadWorkers is how many sessions call at once.
const loadWorkers = 4

func startLoad(t *testing.T, p *platform, w written) *load {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	l := &load{calls: steps(w), cancel: cancel, t: t}
	t.Cleanup(cancel)
	for worker := range loadWorkers {
		c := p.connect()
		l.wait.Go(func() {
			for i := worker; ctx.Err() == nil; i += loadWorkers {
				s := l.calls[i%len(l.calls)]
				err := s.do(ctx, c, i)
				if errors.Is(err, context.Canceled) || ctx.Err() != nil {
					return
				}
				l.record(s.name, err)
			}
		})
	}
	return l
}

func (l *load) record(name string, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.n++
	if err != nil {
		l.failures = append(l.failures, name+": "+err.Error())
	}
}

func (l *load) done() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.n
}

// await waits until n calls have been answered.
func (l *load) await(n int) {
	l.t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for l.done() < n {
		if time.Now().After(deadline) {
			l.t.Fatalf("%d calls answered of %d", l.done(), n)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (l *load) stop() (calls int, failures []string) {
	l.cancel()
	l.wait.Wait()
	return l.n, l.failures
}
