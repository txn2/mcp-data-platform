package autocreate

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
)

// addressFree answers whether an endpoint can have an address.
//
// @Summary      Check the address of an endpoint
// @Description  Whether a new endpoint of an automation can have the address /endpoints/{name}, and why not. Names the automation that has it only for its owner and administrators.
// @Tags         Endpoints
// @Produce      json
// @Param        name        query  string  true   "The last part of the address"
// @Param        automation  query  string  false  "Id of the automation it is for"
// @Success      200  {object}  Available
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/endpoints/name-available [get]
func (a *api) addressFree(w http.ResponseWriter, r *http.Request) {
	c := a.Caller(r)
	if c == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	switch {
	case name == "":
		httpjson.WriteJSON(w, http.StatusOK, Available{Reason: "Type the last part of the address."})
		return
	case !a.ValidAddress(name):
		httpjson.WriteJSON(w, http.StatusOK, Available{Reason: "Use up to 63 small letters, numbers, - and _, and begin with a letter or a number."})
		return
	}
	var has holder
	err := a.Names.DB.QueryRowContext(r.Context(), `SELECT s.id::text, s.name, s.display_name, s.owner_email
		  FROM script_endpoints e JOIN scripts s ON s.id = e.script_id WHERE e.name = $1`, name).Scan(&has.id, &has.code, &has.display, &has.owner)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		httpjson.WriteJSON(w, http.StatusOK, Available{Available: true, Name: name})
	case err != nil:
		fail(w, r, fmt.Errorf("reading who has an address: %w", err))
	default:
		httpjson.WriteJSON(w, http.StatusOK, Available{Name: name, Reason: has.told(c, r.URL.Query().Get("automation"))})
	}
}

// holder is the automation that has an address.
type holder struct{ id, code, display, owner string }

// told is why c cannot have the address for the automation asked about. It
// names the holder only for its owner and administrators.
func (h holder) told(c *Caller, automation string) string {
	switch {
	case h.id == automation && (c.Admin || h.owner == c.Email):
		return "This automation has this address already."
	case c.Admin || (h.owner != "" && h.owner == c.Email):
		return fmt.Sprintf("“%s” has this address. Choose another name.", cmp.Or(h.display, h.code))
	}
	return "Another endpoint has this address. Choose another name."
}
