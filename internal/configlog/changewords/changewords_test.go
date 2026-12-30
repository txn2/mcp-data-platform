package changewords

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/connkeys"
)

func title(tool string) string { return "Title of " + tool }

func TestEveryFieldOfAConnectionHasWords(t *testing.T) {
	for _, kind := range []string{"trino", "s3", "mcp", "api", "graphql", "appdb"} {
		known := connkeys.Known(kind)
		assert.NotEmpty(t, known, kind)
		for _, key := range known {
			assert.NotContains(t, Fields(Connection, kind+"/x", []string{key}), OtherFields, "%s %s", kind, key)
		}
	}
}

func TestFieldsNameNothingSomebodyTyped(t *testing.T) {
	assert.Equal(t, []string{OtherFields}, Fields(Connection, "api/crm", []string{"hunter2", "sk-live-9", configlog.OtherFields}))
	assert.Equal(t, []string{OtherFields}, Fields(Setting, "smtp", []string{"Bearer abc.def"}))
	assert.Equal(t, []string{"Max API calls"}, Fields(Setting, "not_known_here", []string{"max_api_calls"}))
	assert.Equal(t, []string{"Compared with", "Fields", "Recorded on"}, Fields(Setting, "attribute_group/log/time", []string{"attributes", "budget", "on"}))
	assert.Equal(t, []string{"Order of the groups"}, Fields(Setting, "attribute_group/*", []string{"position"}))
	assert.Equal(t, []string{}, Fields(Persona, "analyst", nil))
}

func TestNamesAndPages(t *testing.T) {
	for _, c := range []struct{ kind, key, name, page string }{
		{Setting, "smtp", "Email", "/admin/settings/email"},
		{Setting, "integration/github", "Integration Github", "/admin/settings/integrations"},
		{Setting, "attribute_group/customer", "Attribute group customer", "/admin/settings/attributes"},
		{Setting, "attribute_group/*", "Attribute groups", "/admin/settings/attributes"},
		{Setting, "attribute_group/log/time", "Log time", "/admin/settings/logs"},
		{Setting, "unknown_part", "Unknown part", ""},
		{Connection, "trino/warehouse a", "warehouse a", "/admin/connections?kind=trino&name=warehouse+a"},
		{Persona, "analyst", "analyst", "/admin/personas?persona=analyst"},
		{ToolText, ToolKey("trino_query"), "Description of Title of trino_query", "/admin/tools?selected=trino_query"},
		{HiddenTools, KeyHiddenTools, "Hidden tools", "/admin/tools?f.st=hidden"},
		{Instructions, KeyInstructions, "Agent instructions", "/admin/agent-instructions"},
		{Description, KeyDescription, "Description", "/admin/description"},
		{Other, "old.key", "old.key", ""},
	} {
		assert.Equal(t, c.name, Name(c.kind, c.key, title), c.key)
		assert.Equal(t, c.page, Page(c.kind, c.key), c.key)
	}
}

func TestKindOfAnEntry(t *testing.T) {
	assert.Equal(t, Connection, Kind(configlog.KindConnection, "trino/a"))
	assert.Equal(t, ToolText, Kind(configlog.KindPlatform, "tool.search.description"))
	assert.Equal(t, Other, Kind(configlog.KindPlatform, "tool.search"))
	assert.Equal(t, Other, Kind(configlog.KindPlatform, "smtp.password"))
	assert.False(t, HoldsText(Other), "a text of an old release is not shown")
	assert.True(t, HoldsText(HiddenTools))
}

func TestFind(t *testing.T) {
	got := Find("email")
	assert.Contains(t, got.Keys, "smtp")
	assert.Contains(t, Find("other fields").Fields, configlog.OtherFields)
	assert.Contains(t, Find("channel").Starts, "channel/")
	assert.Contains(t, Find("persona").Kinds, Persona)
	assert.Empty(t, Find("no such words").Keys)
}
