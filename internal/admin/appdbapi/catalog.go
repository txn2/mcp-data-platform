package appdbapi

import (
	"net/http"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/appdbcatalog"
	"github.com/txn2/mcp-data-platform/internal/appdbhealth"
	"github.com/txn2/mcp-data-platform/internal/appdbwatch"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// daysResponse is a connection's samples, a row a day.
type daysResponse struct {
	Connection string           `json:"connection" example:"store-app"`
	Days       []appdbwatch.Day `json:"days"`
}

// maxDaily is the most days one answer holds.
const maxDaily = 90

// days handles GET .../appdb/{name}/health/days.
//
// @Summary      Read an application database's health day by day
// @Description  One row for each of the last days that has samples, oldest first, today included: the size at the end of the day, and the highest of the day of the sessions that held a transaction open, how long the longest did, the share of dead rows with its table, and the connections in use. The days are the reader's (tz).
// @Tags         Connections
// @Produce      json
// @Param        name  path   string   true   "Application database connection name"
// @Param        days  query  integer  false  "How many days, 1 to 90 (default 7)"
// @Param        tz    query  string   false  "Time zone the days are in, such as Europe/Berlin (default UTC)"
// @Success      200  {object}  daysResponse
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail  "The connection waits for a secret that has no value yet"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/appdb/{name}/health/days [get]
func (h *handler) days(w http.ResponseWriter, r *http.Request) {
	_, name, ok := h.kitFor(w, r)
	if !ok {
		return
	}
	n := defaultDays
	if raw := r.URL.Query().Get("days"); raw != "" {
		var err error
		if n, err = strconv.Atoi(raw); err != nil || n < 1 || n > maxDaily {
			httpjson.WriteError(w, http.StatusBadRequest, "days must be a whole number of days between 1 and "+strconv.Itoa(maxDaily))
			return
		}
	}
	req, err := listquery.Read(r, listquery.Fields{})
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	days, err := h.cfg.Watch.Days(r.Context(), name, n, req.Zone)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "reading the health history failed")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, daysResponse{Connection: name, Days: days})
}

// tablesResponse is one page of the tables of a database.
type tablesResponse struct {
	Items []appdbhealth.TableStats `json:"items"`
	listquery.Counts
}

// tables handles GET .../appdb/{name}/tables/list.
//
// @Summary      List the tables of an application database
// @Description  Every table with its size, rows, share of dead rows and when it was cleaned up (vacuum) and counted (analyze), a page at a time, the largest first. q looks through schema.table; f.schema; sort name, size, rows, dead, vacuumed or analyzed. A table is named as schema.name for POST .../maintenance.
// @Tags         Connections
// @Produce      json
// @Param        name      path   string   true   "Application database connection name"
// @Param        q         query  string   false  "Words to look for"
// @Param        sort      query  string   false  "name, size, rows, dead, vacuumed or analyzed; a leading minus turns it round"
// @Param        page      query  integer  false  "Page, from 1"
// @Param        per_page  query  integer  false  "Items a page, 200 at most"
// @Success      200  {object}  tablesResponse
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail  "The connection waits for a secret that has no value yet"
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/appdb/{name}/tables/list [get]
func (h *handler) tables(w http.ResponseWriter, r *http.Request) {
	kit, name, ok := h.kitFor(w, r)
	if !ok {
		return
	}
	req, err := listquery.Read(r, appdbhealth.TableList.Fields())
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	all, err := appdbhealth.Tables(r.Context(), kit, name)
	if err != nil {
		writeFailure(w, err)
		return
	}
	items, counts := appdbhealth.TableList.Of(all, req)
	httpjson.WriteJSON(w, http.StatusOK, tablesResponse{Items: items, Counts: counts})
}

// namesResponse is what a search among the tables and columns found.
type namesResponse struct {
	Items []appdbcatalog.Name `json:"items"`
	// More is whether there are more than the 200 answered.
	More bool `json:"more"`
}

// names handles GET .../appdb/{name}/names.
//
// @Summary      Find tables and columns of an application database
// @Description  The tables and views with q in schema.table, then the columns with q in table.column, 200 at most: more tells that there are others. text is what goes into a query, quoted where it has to be and with its schema where the connection would not find it without.
// @Tags         Connections
// @Produce      json
// @Param        name  path   string  true   "Application database connection name"
// @Param        q     query  string  false  "A part of the name; everything without one"
// @Success      200  {object}  namesResponse
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail  "The connection waits for a secret that has no value yet"
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/appdb/{name}/names [get]
func (h *handler) names(w http.ResponseWriter, r *http.Request) {
	kit, name, ok := h.kitFor(w, r)
	if !ok {
		return
	}
	req, err := listquery.Read(r, listquery.Fields{})
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	found, more, err := appdbcatalog.Names(r.Context(), kit, name, req.Query)
	if err != nil {
		writeFailure(w, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, namesResponse{Items: found, More: more})
}

// schemasResponse is the schemas of a database.
type schemasResponse struct {
	Items []appdbcatalog.Schema `json:"items"`
}

// schemas handles GET .../appdb/{name}/schemas.
//
// @Summary      List the schemas of an application database
// @Description  Every schema of the database by name, without PostgreSQL's own and the one with the record of the migrations: how many tables it has, how many migrations the platform keeps for it, and the application it belongs to with the environments that run in it. A schema with tables and no migrations can be taken over with POST .../adopt; one whose application is null gets one with POST /portal/applications/{app}/parts, kind schema and id connection/schema. exists is false for one that an application has and no release has created yet.
// @Tags         Connections
// @Produce      json
// @Param        name  path  string  true  "Application database connection name"
// @Success      200  {object}  schemasResponse
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail  "The connection waits for a secret that has no value yet"
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/appdb/{name}/schemas [get]
func (h *handler) schemas(w http.ResponseWriter, r *http.Request) {
	kit, name, ok := h.kitFor(w, r)
	if !ok {
		return
	}
	found, err := appdbcatalog.Schemas(r.Context(), kit, h.cfg.DB, name, kit.LedgerSchema(name))
	if err != nil {
		writeFailure(w, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, schemasResponse{Items: found})
}
