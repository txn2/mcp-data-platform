package toolwrite

import (
	"maps"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClassify_ReadOnlyTools(t *testing.T) {
	for _, tool := range []string{
		"platform_info", "list_connections",
		"search", "fetch",
		"trino_query", "trino_browse", "trino_describe_table",
		"s3_list",
		"api_discover", "graphql_discover",
	} {
		t.Run(tool, func(t *testing.T) {
			got := classify(tool, map[string]any{})
			assert.False(t, got.Writes, "must read")
			assert.True(t, got.Declared)
			assert.Equal(t, tool, got.Call)
		})
	}
}

func TestClassify_WriteTools(t *testing.T) {
	for _, tool := range []string{
		"save_asset", "apply_knowledge", "memory_capture", "run_script",
		"trino_execute", "trino_export", "api_export", "graphql_export",
	} {
		t.Run(tool, func(t *testing.T) {
			got := classify(tool, map[string]any{})
			assert.True(t, got.Writes, "must write")
			assert.True(t, got.Declared)
			assert.Equal(t, tool, got.Call)
		})
	}
}

func TestClassify_ActionTools(t *testing.T) {
	cases := []struct {
		name  string
		tool  string
		args  map[string]any
		write bool
		call  string
	}{
		{"asset list reads", "manage_asset", map[string]any{"action": "list"}, false, "manage_asset action=list"},
		{"asset get_content reads", "manage_asset", map[string]any{"action": "get_content"}, false, "manage_asset action=get_content"},
		{"asset patch writes", "manage_asset", map[string]any{"action": "patch"}, true, "manage_asset action=patch"},
		{"asset delete writes", "manage_asset", map[string]any{"action": "delete"}, true, "manage_asset action=delete"},
		{"asset share writes", "manage_asset", map[string]any{"action": "share"}, true, "manage_asset action=share"},
		{"asset capture reads", "manage_asset", map[string]any{"action": "capture"}, false, "manage_asset action=capture"},
		{"asset capture filed writes (#3131)", "manage_asset", map[string]any{"action": "capture", "resource": map[string]any{"path": "cards"}}, true, "manage_asset action=capture resource"},
		{"site domains reads", "manage_site", map[string]any{"command": "domains"}, false, "manage_site command=domains"},
		{"site domain check writes (#3114)", "manage_site", map[string]any{"command": "domains", "hostname": "shop.example.com"}, true, "manage_site command=domains hostname"},
		{"table list reads", "manage_table", map[string]any{"action": "list"}, false, "manage_table action=list"},
		{"table register writes", "manage_table", map[string]any{"action": "register"}, true, "manage_table action=register"},
		{"table unregister writes", "manage_table", map[string]any{"action": "unregister"}, true, "manage_table action=unregister"},
		{"resource create writes", "manage_resource", map[string]any{"action": "create"}, true, "manage_resource action=create"},
		{"resource get reads", "manage_resource", map[string]any{"action": "get"}, false, "manage_resource action=get"},
		{"resource list reads", "manage_resource", map[string]any{"action": "list"}, false, "manage_resource action=list"},
		{"resource delete writes", "manage_resource", map[string]any{"action": "delete"}, true, "manage_resource action=delete"},
		{"resource replace writes", "manage_resource", map[string]any{"action": "replace_content"}, true, "manage_resource action=replace_content"},
		{"feedback get reads", "manage_feedback", map[string]any{"action": "get"}, false, "manage_feedback action=get"},
		{"feedback reply writes", "manage_feedback", map[string]any{"action": "reply"}, true, "manage_feedback action=reply"},
		{"memory list reads", "memory_manage", map[string]any{"command": "list"}, false, "memory_manage command=list"},
		{"memory review_stale reads", "memory_manage", map[string]any{"command": "review_stale"}, false, "memory_manage command=review_stale"},
		{"memory help reads", "memory_manage", map[string]any{}, false, "memory_manage"},
		{"memory forget writes", "memory_manage", map[string]any{"command": "forget"}, true, "memory_manage command=forget"},
		{"prompt use reads", "manage_prompt", map[string]any{"command": "use"}, false, "manage_prompt command=use"},
		{"prompt create writes", "manage_prompt", map[string]any{"command": "create"}, true, "manage_prompt command=create"},
		{"script versions reads", "manage_script", map[string]any{"command": "versions"}, false, "manage_script command=versions"},
		{"script handler_set writes", "manage_script", map[string]any{"command": "handler_set"}, true, "manage_script command=handler_set"},
		{"script handler_enable writes", "manage_script", map[string]any{"command": "handler_enable"}, true, "manage_script command=handler_enable"},
		{"script handler_disable writes", "manage_script", map[string]any{"command": "handler_disable"}, true, "manage_script command=handler_disable"},
		{"script handler_delete writes", "manage_script", map[string]any{"command": "handler_delete"}, true, "manage_script command=handler_delete"},
		{"script form_preview writes", "manage_script", map[string]any{"command": "form_preview"}, true, "manage_script command=form_preview"},
		{"script handler_list reads", "manage_script", map[string]any{"command": "handler_list"}, false, "manage_script command=handler_list"},
		{"script handler_get reads", "manage_script", map[string]any{"command": "handler_get"}, false, "manage_script command=handler_get"},
		{"a removed script command is unknown, so it writes", "manage_script", map[string]any{"command": "schedule_list"}, true, "manage_script command=schedule_list"},
		{"script state with no state_action reads", "manage_script", map[string]any{"command": "state"}, false, "manage_script command=state"},
		{"script state get reads", "manage_script", map[string]any{"command": "state", "state_action": "get"}, false, "manage_script command=state state_action=get"},
		{"script state set writes", "manage_script", map[string]any{"command": "state", "state_action": "set"}, true, "manage_script command=state state_action=set"},
		{"script state clear writes", "manage_script", map[string]any{"command": "state", "state_action": " clear "}, true, "manage_script command=state state_action=clear"},
		{"script state unknown action writes", "manage_script", map[string]any{"command": "state", "state_action": "reset"}, true, "manage_script command=state state_action=reset"},
		{"script state non-string action is a get", "manage_script", map[string]any{"command": "state", "state_action": 7}, false, "manage_script command=state"},
		{"state_action outside state is ignored", "manage_script", map[string]any{"command": "create", "state_action": "get"}, true, "manage_script command=create"},
		{"object get reads", "s3_object", map[string]any{"action": "get"}, false, "s3_object action=get"},
		{"object presign with no method reads", "s3_object", map[string]any{"action": "presign"}, false, "s3_object action=presign"},
		{"object presign GET reads", "s3_object", map[string]any{"action": "presign", "method": "GET"}, false, "s3_object action=presign method=GET"},
		{"object presign get reads", "s3_object", map[string]any{"action": "presign", "method": "get"}, false, "s3_object action=presign method=get"},
		{"object presign PUT writes", "s3_object", map[string]any{"action": "presign", "method": "PUT"}, true, "s3_object action=presign method=PUT"},
		{"object presign put writes", "s3_object", map[string]any{"action": "presign", "method": "put"}, true, "s3_object action=presign method=put"},
		{"object presign unknown method writes", "s3_object", map[string]any{"action": "presign", "method": "POST"}, true, "s3_object action=presign method=POST"},
		{"object put writes", "s3_object", map[string]any{"action": "put"}, true, "s3_object action=put"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classify(tc.tool, tc.args)
			assert.Equal(t, tc.write, got.Writes)
			assert.True(t, got.Declared)
			assert.Equal(t, tc.call, got.Call)
		})
	}
}

// TestClassify_UnknownActionWrites is the deny-by-default rule applied one
// level down: a verb added to an action tool writes until somebody classifies
// it, so a new manage_asset action cannot start persisting inside drafts.
func TestClassify_UnknownActionWrites(t *testing.T) {
	for _, args := range []map[string]any{
		{"action": "publish_everything"},
		{"action": 7},
		{},
	} {
		got := classify("manage_asset", args)
		assert.True(t, got.Writes, "an unrecognized action writes: %v", args)
		assert.True(t, got.Declared)
	}
}

// TestClassify_UnknownToolWrites is the package's whole safety property: a tool
// nobody classified is treated as one that persists.
func TestClassify_UnknownToolWrites(t *testing.T) {
	got := classify("vendor__create_invoice", map[string]any{})
	assert.True(t, got.Writes)
	assert.False(t, got.Declared, "and says the platform did not decide it")
	assert.Equal(t, "vendor__create_invoice", got.Call)
}

func TestClassify_InvokeEndpointByMethod(t *testing.T) {
	cases := []struct {
		method string
		write  bool
	}{
		{"GET", false},
		{"get", false},
		{"HEAD", false},
		{"PROPFIND", false},
		{"REPORT", false},
		{"POST", true},
		{"PUT", true},
		{"PATCH", true},
		{"DELETE", true},
		{"MKCOL", true},
		{"MOVE", true},
		{"COPY", true},
	}
	for _, tc := range cases {
		t.Run(tc.method, func(t *testing.T) {
			got := classify(ToolInvokeEndpoint, map[string]any{"method": tc.method, "path": "/things"})
			assert.Equal(t, tc.write, got.Writes)
			assert.True(t, got.Declared)
		})
	}
}

func TestClassify_AnOverriddenMethodWrites(t *testing.T) {
	c := Classifier{OnlyReads: func(map[string]any) bool { return true }}
	for _, method := range []string{"GET", "POST"} {
		base := func() map[string]any { return map[string]any{"method": method, "path": "/search"} }
		assert.False(t, c.Classify(ToolInvokeEndpoint, base()).Writes, method)
		for _, extra := range []map[string]any{
			{"headers": map[string]any{"x-http-method-override": "DELETE"}},
			{"headers": map[string]any{"X-HTTP-Method": "DELETE"}},
			{"headers": map[string]any{"X-Method-Override": "PUT"}},
			{"query_params": map[string]any{"_method": "delete"}},
			{"query_params": map[string]any{"X-HTTP-Method-Override": "DELETE"}},
			{"path": "/search?a=1&_method=DELETE"},
			{"path": "/search?X-HTTP-Method-Override=DELETE"},
			{"path": "/search?_%6Dethod=DELETE"},
			{"path": "/search?a=1;_method=DELETE"},
		} {
			args := base()
			maps.Copy(args, extra)
			assert.True(t, c.Classify(ToolInvokeEndpoint, args).Writes, "%s %v", method, extra)
		}
		args := base()
		args["query_params"], args["headers"] = map[string]any{"method": "card"}, map[string]any{"Accept": "text/csv"}
		assert.False(t, c.Classify(ToolInvokeEndpoint, args).Writes, "an ordinary parameter named method")
	}
}

// TestClassify_InvokeEndpointByOperationID covers the addressing api_discover
// hands an author: without a resolver nothing here can read what the operation
// sends, and the call is a write the platform says it cannot judge.
func TestClassify_InvokeEndpointByOperationID(t *testing.T) {
	args := map[string]any{"connection": "crm", "spec": "core", "operation_id": "listContacts"}

	bare := classify(ToolInvokeEndpoint, args)
	assert.True(t, bare.Writes)
	assert.False(t, bare.Declared, "an unresolved operation is not a decision about the call")

	var gotConn, gotSpec, gotID string
	resolved := Classifier{ResolveMethod: func(connection, spec, operationID string) (string, bool) {
		gotConn, gotSpec, gotID = connection, spec, operationID
		return "GET", true
	}}.Classify(ToolInvokeEndpoint, args)
	assert.False(t, resolved.Writes, "a resolved GET reads")
	assert.True(t, resolved.Declared)
	assert.Equal(t, "api_invoke_endpoint GET", resolved.Call)
	assert.Equal(t, "crm", gotConn)
	assert.Equal(t, "core", gotSpec)
	assert.Equal(t, "listContacts", gotID)

	writing := Classifier{ResolveMethod: func(string, string, string) (string, bool) {
		return "POST", true
	}}.Classify(ToolInvokeEndpoint, args)
	assert.True(t, writing.Writes, "a resolved POST writes")

	unresolvable := Classifier{ResolveMethod: func(string, string, string) (string, bool) {
		return "", false
	}}.Classify(ToolInvokeEndpoint, args)
	assert.True(t, unresolvable.Writes)
	assert.False(t, unresolvable.Declared)
}

// TestClassify_InvokeEndpointMethodWinsOverOperationID pins that an explicit
// method is never second-guessed by a lookup: the gateway resolves the id only
// when the call did not say what it sends.
func TestClassify_InvokeEndpointMethodWinsOverOperationID(t *testing.T) {
	called := false
	got := Classifier{ResolveMethod: func(string, string, string) (string, bool) {
		called = true
		return "POST", true
	}}.Classify(ToolInvokeEndpoint, map[string]any{
		"method": "GET", "path": "/things", "operation_id": "listContacts",
	})
	assert.False(t, got.Writes)
	assert.False(t, called, "the resolver is not consulted when the call carries its method")
}

func TestClassify_GraphQLByOperationKind(t *testing.T) {
	query := classify(ToolGraphQLQuery, map[string]any{
		"connection": "erp", "query": "query Contacts { contacts { id } }",
	})
	assert.False(t, query.Writes)
	assert.Equal(t, "graphql_query QUERY", query.Call)

	mutation := classify(ToolGraphQLQuery, map[string]any{
		"connection": "erp", "query": "mutation Add { addContact(name: \"x\") { id } }",
	})
	assert.True(t, mutation.Writes)
	assert.Equal(t, "graphql_query MUTATION", mutation.Call)
}

// TestClassify_GraphQLNamedOperation pins that the classifier judges the
// operation that will EXECUTE, not the first one in the document.
func TestClassify_GraphQLNamedOperation(t *testing.T) {
	doc := "query Read { a } mutation Write { b }"

	read := classify(ToolGraphQLQuery, map[string]any{"query": doc, "operation_name": "Read"})
	assert.False(t, read.Writes)

	write := classify(ToolGraphQLQuery, map[string]any{"query": doc, "operation_name": "Write"})
	assert.True(t, write.Writes)
}

// TestClassify_GraphQLUnparseableWrites pins the direction the classifier fails
// in: a document it cannot read is not a document it may call a read.
func TestClassify_GraphQLUnparseableWrites(t *testing.T) {
	for _, doc := range []string{"", "{{{", "query Read { a } mutation Write { b }"} {
		got := classify(ToolGraphQLQuery, map[string]any{"query": doc})
		assert.True(t, got.Writes, "unreadable document %q must write", doc)
		assert.True(t, got.Declared)
	}
}

func TestClassify_TrimsAndTolerates(t *testing.T) {
	assert.False(t, classify("  search  ", nil).Writes, "a padded tool name is the same tool")
	assert.False(t, classify("manage_asset", map[string]any{"action": " list "}).Writes,
		"a padded action is the same action")
	assert.True(t, classify("", nil).Writes, "an empty tool name is not a read")
}

// classify is the zero Classifier's decision, which is what a caller holding no
// live toolkits gets.
func classify(tool string, args map[string]any) Decision {
	return Classifier{}.Classify(tool, args)
}

func TestClassified(t *testing.T) {
	for _, tool := range []string{
		"search", "trino_execute", "manage_resource", ToolInvokeEndpoint, ToolGraphQLQuery,
	} {
		assert.True(t, Classified(tool), "%s has a rule", tool)
	}
	require.False(t, Classified("vendor__create_invoice"))
	require.False(t, Classified(""))
}

// TestReadOnly covers the per-tool question a registration asks before it
// advertises readOnlyHint (#1692), including the three answers that differ
// from Classify's per-call one: an action tool whose call happens to read is
// still not a read-only TOOL, a write tool is not, and a tool nobody named is
// not.
func TestReadOnly(t *testing.T) {
	for name, want := range map[string]bool{
		"platform_info":    true,
		"search":           true,
		"fetch":            true,
		"api_discover":     true,
		"graphql_discover": true,
		"s3_list":          true,
		// Action tools: some of their calls read, the tool does not.
		"manage_asset":    false,
		"manage_resource": false,
		"s3_object":       false,
		"memory_manage":   false,
		// Writes.
		"save_asset":      false,
		"apply_knowledge": false,
		"trino_export":    false,
		// Sent-dependent, and unknown.
		"api_invoke_endpoint": false,
		"graphql_query":       false,
		"no_such_tool":        false,
	} {
		if got := ReadOnly(name); got != want {
			t.Errorf("ReadOnly(%q) = %t, want %t", name, got, want)
		}
	}

	if !ReadOnly("  search  ") {
		t.Error("ReadOnly should trim its argument, as Classify does")
	}
}

func TestActionTools_SortedAndComplete(t *testing.T) {
	got := ActionTools()
	assert.IsIncreasing(t, got)
	assert.Len(t, got, len(actionTools))
	assert.Contains(t, got, "manage_script")
	assert.Contains(t, got, "notify")
}

// enums builds the enumOf a gate reads from a schema, from a literal table.
func enums(table map[string][]string) func(string) ([]string, bool) {
	return func(arg string) ([]string, bool) {
		values, ok := table[arg]
		return values, ok
	}
}

func TestUnclassifiedVerbs(t *testing.T) {
	t.Run("every verb named", func(t *testing.T) {
		got := UnclassifiedVerbs("manage_table", enums(map[string][]string{
			"action": {"register", "list", "unregister"},
		}))
		assert.Empty(t, got)
	})

	t.Run("a verb named nowhere", func(t *testing.T) {
		got := UnclassifiedVerbs("manage_table", enums(map[string][]string{
			"action": {"register", "list", "unregister", "inspect"},
		}))
		require.Len(t, got, 1)
		assert.Equal(t, `manage_table: action="inspect" is named in neither its reads nor its writes`, got[0])
	})

	t.Run("no enum on the verb argument", func(t *testing.T) {
		got := UnclassifiedVerbs("notify", enums(nil))
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "gives action no enum")
	})

	t.Run("split verb checks its second argument", func(t *testing.T) {
		got := UnclassifiedVerbs("manage_script", enums(map[string][]string{
			"command":      {"get", "state", "create"},
			"state_action": {"get", "set", "clear", "merge"},
		}))
		require.Len(t, got, 1)
		assert.Equal(t, `manage_script command=state: state_action="merge" is named in neither its reads nor its writes`, got[0])
	})

	t.Run("split verb whose argument has no enum", func(t *testing.T) {
		got := UnclassifiedVerbs("manage_script", enums(map[string][]string{"command": {"state"}}))
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "manage_script command=state: the schema gives state_action no enum")
	})

	t.Run("a tool with no action rule", func(t *testing.T) {
		got := UnclassifiedVerbs("search", enums(nil))
		assert.Equal(t, []string{"search has no action rule in internal/toolwrite"}, got)
	})
}

// TestActionRules_WritesDoNotChangeClassification pins that naming a verb as a
// write is documentation plus a gate input: a verb in neither set still writes.
func TestActionRules_WritesDoNotChangeClassification(t *testing.T) {
	for tool, rule := range actionTools {
		for verb := range rule.writes {
			got := classify(tool, map[string]any{rule.arg: verb})
			assert.True(t, got.Writes, "%s %s=%s", tool, rule.arg, verb)
		}
		for verb := range rule.reads {
			assert.False(t, rule.writes[verb], "%s names %q as both a read and a write", tool, verb)
		}
	}
	got := classify("manage_table", map[string]any{"action": "never_heard_of_it"})
	assert.True(t, got.Writes)
	assert.True(t, got.Declared)
}

// TestDecision_Refusal: a declared write asks whether the author meant to
// persist; an undeclared one says the platform cannot tell. Both name the
// call and the way to let the draft write.
func TestDecision_Refusal(t *testing.T) {
	declared := Decision{Writes: true, Call: "manage_asset action=update", Declared: true}.Refusal()
	undeclared := Decision{Writes: true, Call: "mcptest__echo"}.Refusal()
	for _, msg := range []string{declared, undeclared} {
		if !strings.Contains(msg, "allow_writes") {
			t.Errorf("refusal %q does not name allow_writes", msg)
		}
	}
	if !strings.Contains(declared, "manage_asset action=update persists outside this run") {
		t.Errorf("declared refusal = %q", declared)
	}
	if !strings.Contains(undeclared, "cannot tell whether mcptest__echo persists") {
		t.Errorf("undeclared refusal = %q", undeclared)
	}
}

// The application database's host calls and manage_schema (#2402, #2404).
func TestClassify_ApplicationDatabase(t *testing.T) {
	for _, tool := range []string{"appdb.query", "appdb.begin", "appdb.tx_query", "appdb.commit", "appdb.rollback"} {
		assert.False(t, classify(tool, map[string]any{}).Writes, tool)
	}
	for _, tool := range []string{"appdb.execute", "appdb.tx_execute", "appdb.tx_batch", "appdb.batch"} {
		assert.True(t, classify(tool, map[string]any{}).Writes, tool)
	}
	for _, command := range []string{"status", "plan", "history", "describe"} {
		assert.False(t, classify("manage_schema", map[string]any{"command": command}).Writes, command)
	}
	for _, command := range []string{"add", "apply", "down", ""} {
		assert.True(t, classify("manage_schema", map[string]any{"command": command}).Writes, command)
	}
}

// TestClassify_HelpReadsOnEveryActionTool: help, answered from a tool's schema
// and in no tool's enum, reads on every action tool, whatever its case (#2827).
func TestClassify_HelpReadsOnEveryActionTool(t *testing.T) {
	for _, tool := range ActionTools() {
		rule := actionTools[tool]
		for _, v := range []string{"help", " HELP "} {
			if d := (Classifier{}).Classify(tool, map[string]any{rule.arg: v}); d.Writes || !d.Declared {
				t.Errorf("%s %s=%q: %+v, want a declared read", tool, rule.arg, v, d)
			}
		}
	}
}

// TestClassify_UtilFetchIsARead: the built-in util connection's fetch_url is a
// read in a draft, by method and path or by operation id (#2976); a POST to
// any other connection, or to another util path, stays a write.
func TestClassify_UtilFetchIsARead(t *testing.T) {
	c := Classifier{}
	reads := []map[string]any{
		{"connection": "util", "method": "POST", "path": "/util/fetch", "body": map[string]any{"url": "https://example.com"}},
		{"connection": "util", "method": "post", "path": "/util/fetch?x=1"},
		{"connection": "util", "operation_id": "fetch_url"},
	}
	for _, args := range reads {
		assert.False(t, c.Classify(ToolInvokeEndpoint, args).Writes, "%v", args)
	}
	writes := []map[string]any{
		{"connection": "crm", "method": "POST", "path": "/util/fetch"},
		{"connection": "util", "method": "POST", "path": "/util/other"},
		{"connection": "util", "method": "DELETE", "path": "/util/fetch"},
		{"connection": "util", "operation_id": "other"},
		{"connection": "util", "method": "POST", "path": "/util/fetch", "headers": map[string]any{"X-HTTP-Method-Override": "DELETE"}},
	}
	for _, args := range writes {
		assert.True(t, c.Classify(ToolInvokeEndpoint, args).Writes, "%v", args)
	}
}

// A refusal names its tool and method for somebody other than the script's
// author, and nothing the script could have put a value in (#3070).
func TestRefused_NamesTheToolAndMethodOnly(t *testing.T) {
	c := Classifier{ResolveMethod: func(_, _, id string) (string, bool) { return "POST", id == "createItem" }}
	for _, tc := range []struct {
		tool   string
		args   map[string]any
		method string
		named  string
	}{
		{ToolInvokeEndpoint, map[string]any{"operation_id": "createItem"}, "POST", "api_invoke_endpoint POST"},
		{ToolInvokeEndpoint, map[string]any{"method": "delete", "path": "/items/s3cr3t"}, "DELETE", "api_invoke_endpoint DELETE"},
		{ToolInvokeEndpoint, map[string]any{"method": "s3cr3t", "path": "/x"}, "", "api_invoke_endpoint"},
		{ToolInvokeEndpoint, map[string]any{"operation_id": "s3cr3t"}, "", "api_invoke_endpoint"},
		{"manage_asset", map[string]any{"action": "s3cr3t"}, "", "manage_asset"},
		{"save_asset", nil, "", "save_asset"},
		{"s3cr3t", nil, "", "a tool the platform cannot classify"},
	} {
		d := c.Classify(tc.tool, tc.args)
		require.True(t, d.Writes, tc.tool)
		e := d.Refused(tc.tool)
		assert.Equal(t, tc.method, e.Method)
		assert.Equal(t, tc.named, e.Named())
		assert.NotContains(t, e.Named(), "s3cr3t")
		assert.Equal(t, d.Refusal(), e.Error(), "the author reads the whole refusal")
	}
}

// The person drafting reads which operation an administrator could mark when
// the refused call is an api POST (#3182); every other refusal, an answer that
// is kept, and the refusal as anyone else reads it are as they were.
func TestRefused_ForAuthorNamesTheOperationToMark(t *testing.T) {
	c := Classifier{ResolveMethod: func(_, _, id string) (string, bool) { return "POST", id == "searchInvoices" }}
	post := map[string]any{"connection": "billing", "method": "post", "path": "/invoices/search?page=s3cr3t"}
	for name, tc := range map[string]struct {
		tool  string
		args  map[string]any
		names string
	}{
		"by method and path": {ToolInvokeEndpoint, post, `POST /invoices/search on connection "billing".`},
		"by operation id": {
			ToolInvokeEndpoint,
			map[string]any{"connection": "billing", "operation_id": "searchInvoices"},
			`POST operation "searchInvoices" on connection "billing".`,
		},
		"put":     {ToolInvokeEndpoint, map[string]any{"connection": "billing", "method": "PUT", "path": "/invoices/1"}, ""},
		"delete":  {ToolInvokeEndpoint, map[string]any{"connection": "billing", "method": "DELETE", "path": "/invoices/1"}, ""},
		"unknown": {ToolInvokeEndpoint, map[string]any{"connection": "billing", "operation_id": "other"}, ""},
		"a mark does not cover a method override": {
			ToolInvokeEndpoint,
			map[string]any{"connection": "billing", "method": "POST", "path": "/invoices/1", "headers": map[string]any{"X-HTTP-Method-Override": "DELETE"}},
			"",
		},
		"another tool": {"manage_resource", map[string]any{"action": "create"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			e := c.Classify(tc.tool, tc.args).Refused(tc.tool)
			if tc.names == "" {
				assert.Equal(t, e.Error(), e.ForAuthor(false))
				assert.Equal(t, e.Error(), e.ForAuthor(true))
				return
			}
			assert.Equal(t, e.Error()+" "+ReadOnlyMark+" The operation to mark is "+tc.names, e.ForAuthor(false))
			assert.Equal(t, e.Error()+" "+ReadOnlyMark, e.ForAuthor(true))
			assert.Contains(t, e.Error(), "allow_writes")
			for _, text := range []string{e.Error(), e.Named()} {
				assert.NotContains(t, text, "billing")
				assert.NotContains(t, text, "nvoices")
			}
			assert.NotContains(t, e.ForAuthor(false), "s3cr3t")
		})
	}
}

// Names is every classified name once, in order.
func TestNames(t *testing.T) {
	names := Names()
	for i, name := range names {
		assert.True(t, Classified(name), name)
		if i > 0 {
			assert.Less(t, names[i-1], name)
		}
	}
	assert.Subset(t, names, []string{ToolInvokeEndpoint, ToolGraphQLQuery, "manage_asset", "trino_query", "save_asset", "appdb.execute"})
}
