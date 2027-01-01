package appanswer

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/application/apprename"
	"github.com/txn2/mcp-data-platform/internal/approval"
	postgreskit "github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// A move that left a site where it was has a code, so that a page does not say
// that nothing was moved (#3584).
func TestError_ASiteThatWasLeft(t *testing.T) {
	w := httptest.NewRecorder()
	Error(w, &application.SiteLeftError{PartID: "shop-web/prod", Release: 5, Again: "promoting again does", Err: errors.New("the site is busy")})
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Body.String(), "urn:mcp-data-platform:problem:site-not-moved")
	assert.Contains(t, w.Body.String(), "site shop-web/prod was not pointed at release 5, which promoting again does: the site is busy")
}

func TestError(t *testing.T) {
	for want, errs := range map[int][]error{
		http.StatusNotFound:  {application.ErrNotFound, application.ErrNoRelease, application.ErrNoPart, appidentity.ErrNotFound},
		http.StatusForbidden: {application.ErrNotAllowed, appidentity.ErrNotAllowed},
		http.StatusConflict:  {application.ErrStale, application.ErrMoving, application.ErrMoveLost, application.ErrNameTaken, &apprename.WaitingError{}, application.Looked("dev", 7, application.Release{Number: 8})},
		http.StatusUnprocessableEntity: {
			&application.RefusedError{Msg: "no"}, &appidentity.RefusedError{}, &approval.RefusedError{},
			// An owner's migration that reaches outside its schema (#3753).
			&postgreskit.RefusedError{Code: postgreskit.CodeOutsideSchema},
		},
		http.StatusInternalServerError: {errors.New("boom")},
	} {
		for _, err := range errs {
			w := httptest.NewRecorder()
			Error(w, fmt.Errorf("saving: %w", err))
			assert.Equal(t, want, w.Code, "%T %v", err, err)
		}
	}
	w := httptest.NewRecorder()
	Error(w, application.Looked("dev", 7, application.Release{Number: 8, CreatedBy: "dana@example.com", CreatedAt: time.Now()}))
	assert.Contains(t, w.Body.String(), `"latest_version":8`)
	assert.Contains(t, w.Body.String(), "dana@example.com")
}
