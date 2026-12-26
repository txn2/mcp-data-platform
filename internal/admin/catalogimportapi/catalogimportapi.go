// Package catalogimportapi is the admin REST surface for the import of a
// deployment's DataHub into the platform catalog (#1923): start an import from
// the DataHub the configuration names (#2124) or one an administrator names,
// and read what each run did.
package catalogimportapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/apiknowledge"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogimport"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogimport/skipped"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

// importsPath is the route an import is started at and its runs are read from.
const importsPath = "/api/v1/admin/catalog/imports"

// maxBodyBytes bounds a start request.
const maxBodyBytes = 16 << 10

// maxAddress is the longest address of a DataHub, in characters.
const maxAddress = 2000

// listedRuns is how many runs a read returns.
const listedRuns = 10

// Runner starts imports and lists their runs. *catalogimport.Runner
// satisfies it.
type Runner interface {
	Start(ctx context.Context, address, token, by string) (catalogimport.Run, error)
	StartConfigured(ctx context.Context, by string) (catalogimport.Run, error)
	Runs(ctx context.Context, limit int) ([]catalogimport.Run, error)
	Configured() string
	// Check asks a DataHub whether it answers and takes the token; an empty
	// address is the configured one.
	Check(ctx context.Context, address, token string) error
	List(ctx context.Context, id string) ([]catalogimport.Run, error)
	StopRun(ctx context.Context, id, by string) error
	Imported(ctx context.Context) (bool, error)
}

// Skipped reads what an import did not carry over. *skipped.Store satisfies
// it.
type Skipped interface {
	List(ctx context.Context, importID string, req listquery.Request) ([]*skipped.Item, listquery.Counts, error)
	Each(ctx context.Context, importID string, fn func(*skipped.Item) error) error
}

// Config carries the runner and the parent-owned helpers.
type Config struct {
	// Runner runs imports. nil mounts nothing.
	Runner Runner
	// Skipped reads what each run skipped.
	Skipped Skipped
	// Audit records the checks of a DataHub an administrator asked for.
	Audit audit.Logger
	// Author resolves the acting admin.
	Author func(*http.Request) string
}

// StartRequest names the DataHub an import reads. An empty request, or no
// body, reads the DataHub the configuration names.
type StartRequest struct {
	// URL is DataHub's GMS address, such as https://datahub.example.com:8080.
	URL string `json:"url,omitempty" example:"https://datahub.example.com:8080"`
	// Token is a DataHub personal access token. It is used for this run and
	// not kept.
	Token string `json:"token,omitempty"`
}

// RunList is the latest runs, newest first, and the DataHub the
// configuration names.
type RunList struct {
	Imports []catalogimport.Run `json:"imports"`
	// Configured is the address of the DataHub the configuration names in
	// toolkits.datahub, which the platform imports from after its first
	// catalog scan; empty when it names none.
	Configured string `json:"configured,omitempty" example:"https://datahub.example.com:8080"`
}

type handler struct{ cfg Config }

// Register mounts the routes, each behind wrap, the admin API's
// authentication.
func Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler, cfg Config) {
	if cfg.Runner == nil {
		return
	}
	h := &handler{cfg: cfg}
	mux.Handle("GET "+importsPath, wrap(http.HandlerFunc(h.list)))
	mux.Handle("POST "+importsPath, wrap(http.HandlerFunc(h.start)))
	mux.Handle("GET "+importsPath+"/list", wrap(http.HandlerFunc(h.listRuns)))
	mux.Handle("GET "+importsPath+"/list/export", wrap(http.HandlerFunc(h.exportRuns)))
	mux.Handle("GET "+importsPath+"/{id}", wrap(http.HandlerFunc(h.one)))
	mux.Handle("POST "+importsPath+"/{id}/stop", wrap(http.HandlerFunc(h.stop)))
	mux.Handle("GET "+importsPath+"/{id}/skipped", wrap(http.HandlerFunc(h.listSkipped)))
	mux.Handle("GET "+importsPath+"/{id}/skipped.csv", wrap(http.HandlerFunc(h.downloadSkipped)))
}

// list handles GET /api/v1/admin/catalog/imports.
//
// @Summary      List DataHub imports
// @Description  Returns the latest imports from DataHub into the platform catalog, newest first, and the DataHub the configuration names, which the platform imports from after its first catalog scan until a run against it finishes without error: who started each, against which DataHub, whether it is running, and its report when it finished. The report counts the definitions and datasets imported, the aspects written, left unchanged, and kept because something other than the import wrote them in the catalog, the lineage edges recorded, the stored references rewritten, and lists what was skipped and why.
// @Tags         Catalog
// @Produce      json
// @Success      200  {object}  RunList
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/catalog/imports [get]
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	runs, err := h.cfg.Runner.Runs(r.Context(), listedRuns)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "reading the imports failed")
		return
	}
	for i := range runs {
		runs[i] = shown(runs[i])
	}
	httpjson.WriteJSON(w, http.StatusOK, RunList{Imports: runs, Configured: h.configured()})
}

// start handles POST /api/v1/admin/catalog/imports.
//
// @Summary      Import from DataHub
// @Description  Starts an import of a DataHub into the platform catalog and answers 202 at once; GET reports the run. An empty body reads the DataHub the configuration names, and answers 400 when it names none. It reads every dataset, the ones DataHub marked removed included, and every glossary node, glossary term, tag, domain and data product. A dataset's curation lands on the catalog dataset with the same path, so scan the connections first; a removed record fills what the live record of the same path lacks. An aspect something other than the import wrote in the catalog is kept. It then rewrites the DataHub URNs stored in memories, insights, changesets, knowledge pages and call records into catalog references. Running it again writes only what changed. Answers 409 while an import is running. Before anything is started DataHub is asked whether it answers and takes the token; 400 has the type urn:mcp-data-platform:problem:datahub-token when it refuses the token and urn:mcp-data-platform:problem:datahub-address when it does not answer. The check is recorded in the audit log.
// @Tags         Catalog
// @Accept       json
// @Produce      json
// @Param        body  body      StartRequest  false  "The DataHub to import; empty for the configured one"
// @Success      202   {object}  catalogimport.Run
// @Failure      400   {object}  httpjson.ProblemDetail
// @Failure      409   {object}  httpjson.ProblemDetail
// @Failure      500   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/catalog/imports [post]
func (h *handler) start(w http.ResponseWriter, r *http.Request) {
	var in StartRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil && !errors.Is(err, io.EOF) {
		httpjson.WriteError(w, http.StatusBadRequest, fmt.Sprintf("the body is not an import request: %v", err))
		return
	}
	configured, address := in.configured(), strings.TrimSpace(in.URL)
	if !configured {
		if err := in.validate(); err != nil {
			httpjson.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if !h.check(w, r, configured, address, in.Token) {
		return
	}
	run, address, err := h.begin(r, configured, address, in.Token)
	_, unread := errors.AsType[*catalogimport.OpenError](err)
	switch {
	case errors.Is(err, catalogimport.ErrRunning):
		httpjson.WriteError(w, http.StatusConflict, err.Error())
	case unread, errors.Is(err, catalogimport.ErrNoSource):
		httpjson.WriteError(w, http.StatusBadRequest, apiknowledge.Scrub(err.Error(), address))
	case err != nil:
		reqlog.Failed(r, "starting the import from DataHub failed", errors.New(apiknowledge.Scrub(err.Error(), address)))
		httpjson.WriteError(w, http.StatusInternalServerError, "The import could not be started. Try again.")
	default:
		httpjson.WriteJSON(w, http.StatusAccepted, shown(run))
	}
}

// begin starts the run and says which address it reads.
func (h *handler) begin(r *http.Request, configured bool, address, token string) (run catalogimport.Run, read string, err error) {
	if configured {
		run, err = h.cfg.Runner.StartConfigured(r.Context(), h.author(r))
		return run, h.cfg.Runner.Configured(), err
	}
	run, err = h.cfg.Runner.Start(r.Context(), address, token, h.author(r))
	return run, address, err
}

// configured reports whether the request names no DataHub, so the one the
// configuration names is read.
func (in StartRequest) configured() bool {
	return strings.TrimSpace(in.URL) == "" && strings.TrimSpace(in.Token) == ""
}

// refusal is why a request is refused, as the page says it.
type refusal string

func (r refusal) Error() string { return string(r) }

// validate requires an http or https URL and a token.
func (in StartRequest) validate() error {
	address := strings.TrimSpace(in.URL)
	if utf8.RuneCountInString(address) > maxAddress {
		return refusal(fmt.Sprintf("The address of DataHub can have at most %d characters.", maxAddress))
	}
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return refusal("Enter a full address that starts with https:// or http://.")
	}
	if u.User != nil {
		return refusal("Enter the address without a username and password.")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return refusal("Enter the address without a query (?) or fragment (#). Enter the token in its own field.")
	}
	if strings.TrimSpace(in.Token) == "" {
		return refusal("Enter a token.")
	}
	return nil
}

// author resolves the acting admin, or "" with no resolver.
func (h *handler) author(r *http.Request) string {
	if h.cfg.Author == nil {
		return ""
	}
	return h.cfg.Author(r)
}
