package attributehttp

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSwitchesOfAProject (#3711): a Lead turns a group on for the work items of
// a project, whoever opens it reads what is on, and nobody else is told that the
// project is there.
func TestSwitchesOfAProject(t *testing.T) {
	s := newServer(t)
	const at = portal + "projects/prj_a/attribute-groups"
	code, text := s.do(lead, http.MethodPost, admin, `{"label":"Planning","kinds":["work_item","epic"],"on_every_epic":true}`)
	require.Equal(t, http.StatusOK, code, text)
	code, text = s.do(lead, http.MethodPost, admin+"/planning/attributes", `{"label":"Effort","type":"duration"}`)
	require.Equal(t, http.StatusOK, code, text)
	var got Switches
	s.read(member, http.MethodGet, at, "", &got)
	require.Len(t, got.Groups, 2)
	assert.Equal(t, []any{"work_item", false, false}, []any{got.Groups[0].Kind, got.Groups[0].On, got.Groups[0].Everywhere})
	assert.Equal(t, []any{"epic", true, true}, []any{got.Groups[1].Kind, got.Groups[1].On, got.Groups[1].Everywhere})
	assert.Equal(t, "Effort", got.Groups[0].Attributes[0].Label)

	s.read(lead, http.MethodPut, at+"/planning", `{"kind":"work_item","on":true}`, &got)
	assert.True(t, got.Groups[0].On)
	for name, ask := range map[string]struct {
		who, path, body string
		want            int
	}{
		"a Member":                 {member, "/planning", `{"kind":"work_item","on":false}`, http.StatusForbidden},
		"one who does not open it": {"stranger@example.com", "/planning", `{"kind":"work_item","on":false}`, http.StatusNotFound},
		"on every project":         {lead, "/planning", `{"kind":"epic","on":false}`, http.StatusBadRequest},
		"no such group":            {lead, "/nothing", `{"kind":"epic","on":false}`, http.StatusBadRequest},
		"not JSON":                 {lead, "/planning", `on`, http.StatusBadRequest},
	} {
		code, text = s.do(ask.who, http.MethodPut, at+ask.path, ask.body)
		assert.Equal(t, ask.want, code, name+": "+text)
	}
	code, _ = s.do("stranger@example.com", http.MethodGet, at, "")
	assert.Equal(t, http.StatusNotFound, code)
}
