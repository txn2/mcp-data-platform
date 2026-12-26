package submissionshttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const sentPath = "/api/v1/portal/scripts/scr_1/submissions/"

// Every route of the page is the owner's alone, for a form that was published.
func TestSent_OnlyTheOwnersPublishedForm(t *testing.T) {
	mux, sql := fixture(nil)
	for _, path := range []string{"form", "list", "one/e1", "file?format=csv"} {
		assert.Equal(t, http.StatusNotFound, get(mux, sentPath+path, false).Code, path)
		rec := get(mux, strings.Replace(sentPath, "scr_1", "scr_2", 1)+path, true)
		assert.Equal(t, http.StatusNotFound, rec.Code, path)
		assert.Contains(t, rec.Body.String(), "has not been published yet")
	}
	assert.Empty(t, *sql, "nothing was read for them")
}

func TestSent_WhatIsAsked(t *testing.T) {
	mux, _ := fixture(nil)
	rec := get(mux, sentPath+"list?q=ann&f.received=2026-10-01..2026-10-31&tz=UTC&sort=received&per_page=5", true)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	var out struct {
		Items []struct {
			ID      string
			Answers map[string]any
		}
		Page    int
		PerPage int `json:"per_page"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	require.Len(t, out.Items, 1)
	assert.Equal(t, "ann@example.com", out.Items[0].Answers["email"])
	assert.Equal(t, []int{1, 5}, []int{out.Page, out.PerPage})

	for _, wrong := range []string{"list?f.received=soon", "list?sort=answers", "list?f.sender=x", "file?format=pdf"} {
		assert.Equal(t, http.StatusBadRequest, get(mux, sentPath+wrong, true).Code, wrong)
	}
	assert.Equal(t, http.StatusOK, get(mux, sentPath+"one/e1", true).Code)
}

func TestSent_TheStorageIsAway(t *testing.T) {
	mux, _ := fixture(errors.New("password=hunter2 refused"))
	for _, path := range []string{"list", "one/e1", "file"} {
		rec := get(mux, sentPath+path, true)
		assert.Equal(t, http.StatusServiceUnavailable, rec.Code, path)
		assert.Contains(t, rec.Body.String(), "“scratch” is not responding")
		assert.NotContains(t, rec.Body.String(), "hunter2")
	}
}

func TestSent_FileAndShow(t *testing.T) {
	mux, _ := fixture(nil)
	rec := get(mux, sentPath+"file?format=csv", true)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Header().Get("Content-Disposition"), "attachment")
	assert.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
	assert.Contains(t, rec.Body.String(), "Received (UTC)")

	show := func(body string, owner bool) int {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, sentPath+"one/e1/show", strings.NewReader(body))
		if owner {
			req.Header.Set("X-Owner", "1")
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}
	assert.Equal(t, http.StatusOK, show(`{"names":["email"]}`, true))
	assert.Equal(t, http.StatusOK, show("", true), "all of them")
	assert.Equal(t, http.StatusBadRequest, show("{", true))
	assert.Equal(t, http.StatusNotFound, show("", false))
}
