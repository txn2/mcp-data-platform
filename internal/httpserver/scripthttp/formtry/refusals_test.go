package formtry

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

// unsaved is a request that tries source instead of the saved version.
func unsaved(t *testing.T, source string, values map[string]any) string {
	t.Helper()
	body, err := json.Marshal(tryRequest{Source: source, Values: values})
	require.NoError(t, err)
	return string(body)
}

func TestQuestions_OfUnsavedCode(t *testing.T) {
	var written atomic.Int32
	h := serve(t, true, false, &written)
	source := strings.Replace(hours, `{"name": "pin", "label": "PIN", "type": "text"}`,
		`{"name": "pin", "label": "PIN", "type": "text", "sensitive": True}, {"name": "photo", "type": "file"}, {"name": "week", "type": "text"}`, 1)
	source = strings.Replace(source, `"confirmation"`, `"prefill": {"store": "7", "week": "52"}, "confirmation"`, 1)
	var q struct {
		Questions
		Detail string
	}
	require.Equal(t, http.StatusOK, post(t, h, "form-try/questions", unsaved(t, source, nil), &q), q.Detail)
	assert.Equal(t, []string{"pin"}, q.Enter, "a private value is never filled in")
	assert.Equal(t, map[string]any{"store": "101", "week": "52"}, q.Values, "the last submission goes before what the form fills in")
	assert.Empty(t, q.Refusal, "a file that is not needed stops nothing")

	needed := strings.Replace(source, `"name": "photo", "type": "file"`, `"name": "photo", "type": "file", "required": True`, 1)
	require.Equal(t, http.StatusOK, post(t, h, "form-try/questions", unsaved(t, needed, nil), &q))
	assert.Contains(t, q.Refusal, "This form asks for a file")
	var problem struct{ Detail string }
	assert.Equal(t, http.StatusBadRequest, post(t, h, "form-try", unsaved(t, needed, map[string]any{"store": "7"}), &problem))
	assert.Equal(t, q.Refusal, problem.Detail)
}

// A form whose own code fails shows what the code did, and one that answers no
// questions says so.
func TestTry_QuestionsThatFail(t *testing.T) {
	var written atomic.Int32
	h := serve(t, true, false, &written)
	broken := strings.Replace(hours, "    return {\n        \"fields\"", "    fail(\"no stores today\")\n    return {\n        \"fields\"", 1)
	require.NotEqual(t, hours, broken)
	var out Tried
	require.Equal(t, http.StatusOK, post(t, h, "form-try", unsaved(t, broken, nil), &out))
	assert.False(t, out.Accepted)
	require.NotNil(t, out.Run)
	assert.Equal(t, script.RunStatusFailed, out.Run.Status)
	assert.Contains(t, out.Run.Error, "no stores today")

	var problem struct{ Detail string }
	assert.Equal(t, http.StatusBadRequest, post(t, h, "form-try/questions", unsaved(t, broken, nil), &problem))
	assert.Contains(t, problem.Detail, "The questions of the form could not be read")
	noForm := strings.Replace(hours, `"type": "text"`, `"type": "swatch"`, 1)
	assert.Equal(t, http.StatusBadRequest, post(t, h, "form-try", unsaved(t, noForm, nil), &problem))
	assert.NotEmpty(t, problem.Detail)
	assert.Zero(t, written.Load())
}

func TestTry_WhatIsNoRequest(t *testing.T) {
	var written atomic.Int32
	h := serve(t, true, false, &written)
	var problem struct{ Detail string }
	assert.Equal(t, http.StatusBadRequest, post(t, h, "form-try", `{"values":`, &problem))
	assert.Equal(t, "invalid request body", problem.Detail)
	assert.Equal(t, http.StatusBadRequest, post(t, h, "form-try", unsaved(t, "def form_submit(:\n", nil), &problem))
	assert.Contains(t, problem.Detail, "not a form, or it has a mistake")
}
