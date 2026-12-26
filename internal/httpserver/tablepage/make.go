package tablepage

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/fileread"
)

// Connection is a connection a table could be made on.
type Connection struct {
	Name        string `json:"name" example:"warehouse"`
	Description string `json:"description,omitempty"`
	Catalog     string `json:"catalog,omitempty" example:"scratch"`
	Schema      string `json:"schema,omitempty" example:"uploads"`
	// Reason is why it cannot hold tables, empty when it can.
	Reason string `json:"reason,omitempty" example:"Scratch tables are not supported"`
}

// Connections is the answer of the picker.
type Connections struct {
	Connections []Connection `json:"connections"`
}

// connections handles GET /api/v1/tables/connections.
//
// @Summary      List the connections for making a table
// @Description  The query connections the caller has, those that can hold tables first (#3430); the others say why they cannot.
// @Tags         Tables
// @Produce      json
// @Success      200  {object}  Connections
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /tables/connections [get]
func (a *api) connections(w http.ResponseWriter, r *http.Request) {
	v, ok := a.viewer(w, r)
	if !ok {
		return
	}
	all := append([]Connection{}, a.Connections(r, v.Caller)...)
	slices.SortStableFunc(all, func(x, y Connection) int {
		if x.Reason == "" == (y.Reason == "") {
			return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
		}
		if x.Reason == "" {
			return -1
		}
		return 1
	})
	httpjson.WriteJSON(w, http.StatusOK, Connections{Connections: all})
}

// Name is whether a table can be made under a name.
type Name struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
	// FullName is what the table is called in a query.
	FullName string `json:"full_name,omitempty" example:"scratch.uploads.analyst_store_openings"`
	// Replaces is the id of a table the new one would replace.
	Replaces string `json:"replaces,omitempty" example:"reg_0a4f"`
}

// longestName is how many characters of a name are kept.
const longestName = 96

// nameAvailable handles GET /api/v1/tables/name-available.
//
// @Summary      Check the name of a new table
// @Description  Whether the caller can make a table under a name on a connection, by the check that making it goes through (#3430), and the full name it gets. replaces is a table of the same name the caller may replace.
// @Tags         Tables
// @Produce      json
// @Param        connection  query  string  true  "Connection"
// @Param        name        query  string  true  "Name, at most 96 characters"
// @Success      200  {object}  Name
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /tables/name-available [get]
func (a *api) nameAvailable(w http.ResponseWriter, r *http.Request) {
	v, ok := a.viewer(w, r)
	if !ok {
		return
	}
	connection, name := strings.TrimSpace(r.URL.Query().Get("connection")), strings.TrimSpace(r.URL.Query().Get("name"))
	if connection == "" || name == "" {
		httpjson.WriteError(w, http.StatusBadRequest, "Select a connection and enter a name.")
		return
	}
	if len([]rune(name)) > longestName {
		httpjson.WriteJSON(w, http.StatusOK, Name{Reason: "The name can have up to 96 characters."})
		return
	}
	target, err := a.Tables.Check(r.Context(), v.Caller, connection, name)
	switch {
	case refusal(err):
		httpjson.WriteJSON(w, http.StatusOK, Name{Reason: err.Error()})
		return
	case err != nil:
		failed(w, "checking the name of a table", err)
		return
	}
	_, held, err := a.Store.Holder(r.Context(), target)
	if err != nil {
		failed(w, "checking the name of a table", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, Name{Available: true, FullName: target.QueryTable(), Replaces: held})
}

// refusal is an error whose words are for the person.
func refusal(err error) bool {
	return slices.ContainsFunc([]error{
		tableregister.ErrRefused, tableregister.ErrNameTaken, tableregister.ErrConnectionDenied,
		tableregister.ErrNoScratchTarget, tableregister.ErrConnectionReadOnly,
	}, func(e error) bool { return errors.Is(err, e) })
}

// files handles GET /api/v1/tables/files.
//
// @Summary      Find a file to make a table from
// @Description  The newest resources and assets the caller may change whose name or folder matches, those that can be a table first (#3430); the others say why they cannot.
// @Tags         Tables
// @Produce      json
// @Param        q  query  string  false  "Words to find"
// @Success      200  {object}  tablefiles.Files
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /tables/files [get]
func (a *api) files(w http.ResponseWriter, r *http.Request) {
	v, ok := a.viewer(w, r)
	if !ok {
		return
	}
	words := strings.TrimSpace(r.URL.Query().Get("q"))
	if len([]rune(words)) > longestSearch {
		httpjson.WriteError(w, http.StatusBadRequest, "The search can have up to 500 characters.")
		return
	}
	found, err := a.Picker.Find(r.Context(), v.Caller, words)
	if err != nil {
		failed(w, "looking for a file for a table", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, found)
}

const longestSearch = 500

// Preview is the beginning of a file.
type Preview struct {
	Format string `json:"format" enums:"csv,jsonl,parquet" example:"csv"`
	// Records are the first lines of a CSV file as they are, the line with the
	// names of the columns included; empty for the other formats, which carry
	// their names and types.
	Records [][]string `json:"records"`
	// Problem is why the file could not be read further.
	Problem string `json:"problem,omitempty"`
}

// The part of a file a preview shows.
const (
	previewRecords = 6
	previewCell    = 300
)

// preview handles GET /api/v1/tables/files/{kind}/{id}/preview.
//
// @Summary      Preview a file for a table
// @Description  The first six records of a CSV file the caller may change, each value cut to 300 characters (#3430). records is empty for JSON lines and Parquet, which carry their own names and types.
// @Tags         Tables
// @Produce      json
// @Param        kind  path  string  true  "resource or asset"
// @Param        id    path  string  true  "File ID"
// @Success      200  {object}  Preview
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /tables/files/{kind}/{id}/preview [get]
func (a *api) preview(w http.ResponseWriter, r *http.Request) {
	v, ok := a.viewer(w, r)
	if !ok {
		return
	}
	kind := r.PathValue("kind")
	src, ok := a.file(r, v.Caller, kind, r.PathValue("id"))
	if !ok {
		httpjson.WriteError(w, http.StatusNotFound, "This file was not found.")
		return
	}
	out := Preview{Format: fileread.FormatOf(src.ContentType, src.HeadKey), Records: [][]string{}}
	switch out.Format {
	case "":
		httpjson.WriteError(w, http.StatusConflict, "Tables can be created from CSV, JSON lines and Parquet files only.")
		return
	case tableregister.FormatCSV:
		records, err := fileread.FirstRecords(r.Context(), a.Objects[kind], src.Bucket, src.HeadKey, previewRecords)
		var no *fileread.RefusalError
		switch {
		case errors.As(err, &no):
			out.Problem = no.Error()
		case err != nil:
			failed(w, "reading the beginning of a file", err)
			return
		}
		for _, record := range records {
			for i, cell := range record {
				if short := []rune(cell); len(short) > previewCell {
					record[i] = string(short[:previewCell]) + "…"
				}
			}
			out.Records = append(out.Records, record)
		}
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (a *api) file(r *http.Request, c tableregister.Caller, kind, id string) (tableregister.Source, bool) {
	find := a.Files[kind]
	if find == nil || a.Objects[kind] == nil {
		return tableregister.Source{}, false
	}
	return find(r.Context(), id, c)
}
