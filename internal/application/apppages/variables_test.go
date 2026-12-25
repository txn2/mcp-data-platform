package apppages

import (
	"net/http"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
)

// readers expects the statement for what reads the variables.
func (w *world) readers() {
	w.mock.ExpectQuery("FROM application_parts p").WillReturnRows(sqlmock.NewRows([]string{"id", "name", "source"}).AddRow("s1", "Send orders", `platform.env("KEY")`))
}

func TestVariablesAreForWhoManagesTheApplication(t *testing.T) {
	w := newWorld(t)
	w.vars.rows = []application.Variable{{Name: "KEY", Value: "a", UpdatedBy: owner}}
	w.readers()
	var got variableList
	w.ask(t, owner, "GET "+shopPath+"/variables/list", "", &got)
	require.Len(t, got.Variables, 1)
	assert.Equal(t, "Send orders", got.Variables[0].ReadBy[0].Name)

	for _, call := range []string{"GET " + shopPath + "/variables/list", "PUT " + shopPath + "/variables/KEY/values", "DELETE " + shopPath + "/variables/KEY/values"} {
		status, text := w.ask(t, stranger, call, `{"values":{"":"b"}}`, nil)
		assert.Equal(t, http.StatusForbidden, status, call)
		assert.NotContains(t, text, `"a"`)
	}
	assert.Equal(t, "a", w.vars.rows[0].Value)
}

func TestSaveVariable(t *testing.T) {
	w := newWorld(t)
	w.vars.rows = []application.Variable{{Name: "KEY", Value: "a"}, {Name: "KEY", Environment: "prod", Value: "b"}, {Name: "OTHER", Value: "c"}}
	w.readers()
	var got variableList
	w.ask(t, owner, "PUT "+shopPath+"/variables/KEY/values", `{"values":{"":"private-value","dev":""}}`, &got)
	require.Len(t, got.Variables, 2)
	held := map[string]string{}
	for _, v := range got.Variables[0].Values {
		held[v.Environment] = v.Value
	}
	assert.Equal(t, map[string]string{"": "private-value", "dev": ""}, held, "prod was left out and has no value of its own")

	require.Len(t, w.audit.events, 1)
	e := w.audit.events[0]
	assert.True(t, e.Success)
	assert.Equal(t, owner, e.UserEmail)
	assert.Equal(t, "set_variable", e.Parameters["command"])
	assert.Equal(t, []string{"prod"}, e.Parameters["removed_from"])
	assert.NotContains(t, e.Parameters, "values")
	for _, v := range e.Parameters {
		assert.NotEqual(t, "private-value", v, "a value is not written to the audit log")
	}
}

func TestSaveVariableRefusals(t *testing.T) {
	w := newWorld(t)
	w.vars.rows = []application.Variable{{Name: "KEY", Value: "a"}}
	for _, c := range []struct {
		name, body, says string
		status           int
	}{
		{"KEY", `{"values":{"":"b"},"new":true}`, "A variable called KEY exists already.", http.StatusConflict},
		{"KEY", `{"values":{"test":"b"}}`, `no environment \"test\"`, http.StatusUnprocessableEntity},
		{"key", `{"values":{"":"b"}}`, "uppercase", http.StatusUnprocessableEntity},
		{"KEY", `{}`, "give KEY a value", http.StatusUnprocessableEntity},
		{"KEY", `{"values":`, "send {", http.StatusBadRequest},
	} {
		status, text := w.ask(t, owner, "PUT "+shopPath+"/variables/"+c.name+"/values", c.body, nil)
		assert.Equal(t, c.status, status, c.body)
		assert.Contains(t, text, c.says)
	}
	assert.Equal(t, []application.Variable{{Name: "KEY", Value: "a"}}, w.vars.rows)
	require.NotEmpty(t, w.audit.events)
	assert.False(t, w.audit.events[0].Success, "a refused save is recorded as refused")
}

func TestDeleteVariable(t *testing.T) {
	w := newWorld(t)
	w.vars.rows = []application.Variable{{Name: "KEY", Value: "a"}, {Name: "KEY", Environment: "prod", Value: "b"}, {Name: "OTHER", Value: "c"}}
	w.readers()
	var got variableList
	w.ask(t, owner, "DELETE "+shopPath+"/variables/KEY/values", "", &got)
	require.Len(t, got.Variables, 1)
	assert.Equal(t, "OTHER", got.Variables[0].Name)

	status, text := w.ask(t, owner, "DELETE "+shopPath+"/variables/KEY/values", "", nil)
	assert.Equal(t, http.StatusUnprocessableEntity, status)
	assert.Contains(t, text, "no variable KEY")
}
