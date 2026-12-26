// Package webhooktryapi tries what an administrator typed for a webhook source
// before it is saved (#3491 to #3493): an example request, the sign-in to a
// mailbox, the connection that is to keep the events, and the tables of an
// application database.
//
// Every try is an administrator's, goes the way the saved source would go,
// stores nothing, and is recorded with who made it. A stored password is used
// only for the mail server it was entered for.
package webhooktryapi

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/imapmail"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/namesort"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/webhook/whadmin"
	"github.com/txn2/mcp-data-platform/internal/webhook/whimap"
	"github.com/txn2/mcp-data-platform/internal/webhook/whoutbox"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whtable"
	"github.com/txn2/mcp-data-platform/internal/webhook/whtry"
)

// Service is what the tries ask of the sources. *whadmin.Service satisfies it.
type Service interface {
	List(ctx context.Context) ([]whsource.Source, error)
	Look(ctx context.Context, src whsource.Source) (whimap.Look, error)
	CanStore(connection string) error
	CheckConnection(ctx context.Context, connection string) error
	DatabaseTables(ctx context.Context, connection string) ([]whoutbox.Table, bool, error)
}

// Config is what the routes are served from.
type Config struct {
	Service Service
	// Connections are the Trino connections, with what each is described as.
	Connections func(ctx context.Context) ([]Named, error)
	Trail       adminchange.Trail
	Author      func(*http.Request) string
}

// Named is a connection by its name.
type Named struct{ Name, Description string }

type handler struct{ cfg Config }

// Register adds the routes to mux, each behind the administrators' sign-in.
func Register(mux *http.ServeMux, auth func(http.Handler) http.Handler, cfg Config) {
	h := &handler{cfg: cfg}
	mux.Handle("POST /api/v1/admin/webhooks/try/request", auth(http.HandlerFunc(h.request)))
	mux.Handle("POST /api/v1/admin/webhooks/try/mailbox", auth(http.HandlerFunc(h.mailbox)))
	mux.Handle("GET /api/v1/admin/webhooks/connections", auth(http.HandlerFunc(h.connections)))
	mux.Handle("POST /api/v1/admin/webhooks/connections/{name}/check", auth(http.HandlerFunc(h.checkConnection)))
	mux.Handle("GET /api/v1/admin/webhooks/databases/{name}/tables", auth(http.HandlerFunc(h.tables)))
}

const (
	toolRequest    = "webhook_try_request"
	toolMailbox    = "webhook_try_mailbox"
	toolConnection = "webhook_check_connection"
	toolTables     = "webhook_list_tables"
	// maxExample bounds a pasted request with its settings.
	maxExample = 2 << 20
	notFound   = "webhook source not found"
)

// RequestInput is an example request with the settings to check it by.
type RequestInput struct {
	// Source names a saved source, whose secret is used when auth.secret is
	// empty. Leave it out for a new one.
	Source string `json:"source,omitempty" example:"new-orders"`
	// Request is the pasted text: headers, an empty line, and the body, or the
	// body alone. A first line with POST and the path may stand before them.
	Request string          `json:"request" example:"X-Signature: 5d61\n\n{\"id\":\"evt_1\"}"`
	Auth    whsource.Auth   `json:"auth"`
	Config  whsource.Config `json:"config"`
}

// request handles POST /api/v1/admin/webhooks/try/request.
//
// @Summary      Check an example request
// @Description  Checks a pasted request as a source with these settings would (#3491): whether it is accepted, why not, and which events it makes. When its signature does not fit the settings, the known senders and the usual ways to sign are tried with the secret, and the settings that fit are answered. Its age is not checked. Nothing is stored, no automation starts, and the request is not in the audit log. Audited as webhook_try_request.
// @Tags         Webhooks
// @Accept       json
// @Produce      json
// @Param        body  body  RequestInput  true  "The example and the settings"
// @Success      200  {object}  whtry.Result
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/webhooks/try/request [post]
func (h *handler) request(w http.ResponseWriter, r *http.Request) {
	var in RequestInput
	if !decode(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Request) == "" {
		httpjson.WriteError(w, http.StatusBadRequest, "Paste a request to check.")
		return
	}
	src := whsource.Source{Auth: in.Auth, Config: in.Config}
	src.Auth.PreviousSecret = ""
	if in.Source != "" {
		saved, ok := h.saved(w, r, in.Source)
		if !ok {
			return
		}
		src.Auth.Secret = cmp.Or(src.Auth.Secret, saved.Auth.Secret)
	}
	out, err := whtry.Request(src, whtry.Read(in.Request), time.Now())
	h.record(r, toolRequest, map[string]any{"source": in.Source, "state": out.State}, err)
	if err != nil {
		h.failed(w, r, "the example could not be checked", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// MailboxInput is a sign-in to a mailbox.
type MailboxInput struct {
	// Source names a saved source, whose password is used when password is
	// empty and the server is the one it was entered for.
	Source   string `json:"source,omitempty" example:"invoice-inbox"`
	Username string `json:"username" example:"invoices@example.com"`
	// Password is used for this try and is not kept.
	Password string        `json:"password,omitempty" example:"app password"`
	IMAP     whsource.IMAP `json:"imap"`
}

// What a sign-in to a mailbox came to.
const (
	mailboxWorks   = "works"
	mailboxRefused = "refused"
	mailboxDown    = "down"
	// mailboxAgain asks for the password: the server or the account is not
	// the one the stored password was entered for.
	mailboxAgain = "enter_again"
	// mailboxWaiting is a mailbox whose password another person has not
	// entered yet.
	mailboxWaiting = "waiting"
)

// MailboxResult is what a sign-in to a mailbox found.
type MailboxResult struct {
	State string `json:"state" enums:"works,refused,down,enter_again,waiting" example:"works"`
	// Message says so in a sentence.
	Message string `json:"message,omitempty" example:"The mail server rejected the username or password."`
	whimap.Look
	// ServerNameCertain is whether the server's name can be filled in without
	// asking: every message that was looked at carries it.
	ServerNameCertain bool `json:"server_name_certain"`
}

// mailbox handles POST /api/v1/admin/webhooks/try/mailbox.
//
// @Summary      Sign in to a mailbox and look
// @Description  Signs in to a mailbox the way a source would, and lists its folders with their messages and the name its server signs its checks with (#3492). It reads no message's text, changes nothing in the mailbox and stores nothing. The password of a saved source is used only while the server, the port and the account are the ones it was entered for; otherwise the state is enter_again. Audited as webhook_try_mailbox, without the password.
// @Tags         Webhooks
// @Accept       json
// @Produce      json
// @Param        body  body  MailboxInput  true  "The mailbox"
// @Success      200  {object}  MailboxResult
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/webhooks/try/mailbox [post]
func (h *handler) mailbox(w http.ResponseWriter, r *http.Request) {
	var in MailboxInput
	if !decode(w, r, &in) {
		return
	}
	src := whsource.Source{
		Auth:   whsource.Auth{Mode: whsource.AuthIMAP, Username: strings.TrimSpace(in.Username), Secret: in.Password},
		Config: whsource.Config{Input: whsource.InputIMAP, IMAP: &in.IMAP},
	}.WithDefaults()
	if err := whsource.ValidateMailbox(src); err != nil {
		h.failed(w, r, "", err)
		return
	}
	out := MailboxResult{State: mailboxAgain, Message: "Enter the password."}
	if in.Password == "" && in.Source != "" {
		saved, ok := h.saved(w, r, in.Source)
		if !ok {
			return
		}
		src.Auth.Secret, out.State, out.Message = kept(saved, src)
	}
	var err error
	if src.Auth.Secret != "" {
		out, err = h.look(r.Context(), src)
	}
	h.record(r, toolMailbox, map[string]any{
		"source": in.Source, "host": src.Config.IMAP.Host, "port": src.Config.IMAP.Port, "username": src.Auth.Username, "state": out.State,
	}, err)
	if err != nil {
		h.failed(w, r, "the mailbox could not be tried", err)
		return
	}
	if out.Folders == nil {
		out.Folders = []imapmail.Folder{}
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// kept is the stored password when the try goes to the mailbox it was entered
// for, or why it cannot be used.
func kept(saved, src whsource.Source) (password, state, message string) {
	switch {
	case saved.WaitsForPassword() && saved.Auth.SecretSetter != "":
		return "", mailboxWaiting, saved.Auth.SecretSetter + " has not entered the password yet."
	case !whadmin.SameMailbox(saved, src):
		return "", mailboxAgain, "Enter the password again. The stored one is only used with the server, the trusted certificates and the account it was entered for."
	}
	return saved.Auth.Secret, "", ""
}

func (h *handler) look(ctx context.Context, src whsource.Source) (MailboxResult, error) {
	look, err := h.cfg.Service.Look(ctx, src)
	switch {
	case errors.Is(err, whimap.ErrRefused):
		return MailboxResult{State: mailboxRefused, Message: "The mail server rejected the username or password."}, nil
	case errors.Is(err, whimap.ErrDown):
		return MailboxResult{State: mailboxDown, Message: "The mail server could not be reached or did not respond."}, nil
	case err != nil:
		return MailboxResult{}, err
	}
	return MailboxResult{State: mailboxWorks, Look: look, ServerNameCertain: whimap.Certain(look.Server)}, nil
}

// Connection is a Trino connection a new source could keep its events on.
type Connection struct {
	Name        string `json:"name" example:"warehouse"`
	Description string `json:"description,omitempty"`
	// CanStore is what its settings say, and Why what is missing. The check
	// of one connection asks the connection itself.
	CanStore bool   `json:"can_store"`
	Why      string `json:"why,omitempty" example:"The connection is read-only."`
}

// ConnectionList is every Trino connection, the ones that can store first.
type ConnectionList struct {
	Items []Connection `json:"items"`
}

// connections handles GET /api/v1/admin/webhooks/connections.
//
// @Summary      List the connections a webhook source could use
// @Description  Lists every Trino connection, the ones that can keep a source's events first, and says of the others why not (#3491). It reads their settings alone; the check of a connection asks it.
// @Tags         Webhooks
// @Produce      json
// @Success      200  {object}  ConnectionList
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/webhooks/connections [get]
func (h *handler) connections(w http.ResponseWriter, r *http.Request) {
	all, err := h.cfg.Connections(r.Context())
	if err != nil {
		h.failed(w, r, "the connections could not be loaded", err)
		return
	}
	out := ConnectionList{Items: make([]Connection, 0, len(all))}
	for _, c := range all {
		why := whyNot(h.cfg.Service.CanStore(c.Name))
		out.Items = append(out.Items, Connection{Name: c.Name, Description: c.Description, CanStore: why == "", Why: why})
	}
	slices.SortFunc(out.Items, func(a, b Connection) int {
		if a.CanStore != b.CanStore {
			return map[bool]int{true: -1, false: 1}[a.CanStore]
		}
		return namesort.Compare(a.Name, b.Name)
	})
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func whyNot(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, whtable.ErrNoScratchTarget):
		return "No scratch catalog and schema are set for tables of the portal."
	case errors.Is(err, whtable.ErrReadOnly):
		return "The connection is read-only."
	}
	return "The connection is currently not available."
}

// ConnectionCheck is what a connection answered.
type ConnectionCheck struct {
	Works bool `json:"works"`
	// Why is what is missing, and Details the connection's own words.
	Why     string `json:"why,omitempty" example:"The connection could not create and read the tables of a source."`
	Details string `json:"details,omitempty"`
}

// checkConnection handles POST /api/v1/admin/webhooks/connections/{name}/check.
//
// @Summary      Check a connection for a webhook source
// @Description  Makes the tables a new source would need under a name of their own, reads them, and removes them again (#3491), so a connection is found out before it is chosen. It takes a few seconds. Audited as webhook_check_connection.
// @Tags         Webhooks
// @Produce      json
// @Param        name  path  string  true  "Connection name"
// @Success      200  {object}  ConnectionCheck
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/webhooks/connections/{name}/check [post]
func (h *handler) checkConnection(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	all, err := h.cfg.Connections(r.Context())
	if err != nil {
		h.failed(w, r, "the connection could not be checked", err)
		return
	}
	if !slices.ContainsFunc(all, func(c Named) bool { return c.Name == name }) {
		httpjson.WriteError(w, http.StatusNotFound, "connection not found")
		return
	}
	err = h.cfg.Service.CheckConnection(r.Context(), name)
	h.record(r, toolConnection, map[string]any{"connection": name}, err)
	out := ConnectionCheck{Works: err == nil}
	switch {
	case errors.Is(err, whadmin.ErrUnusable):
		out.Why, out.Details = "The connection could not create and read the tables of a source.", err.Error()
	case err != nil:
		out.Why = whyNot(err)
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// TableList are the tables of an application database.
type TableList struct {
	// Items are at most 500, the outboxes first.
	Items []whoutbox.Table `json:"items"`
	// More is set when the database has more.
	More bool `json:"more"`
}

// tables handles GET /api/v1/admin/webhooks/databases/{name}/tables.
//
// @Summary      List the tables a webhook source could read
// @Description  Lists the tables of an application database, the outboxes first with the rows that wait in them, and says of each other table why a source cannot read it: it has other columns, or the connection's user may not read it or delete from it (#3493). No row is read. Audited as webhook_list_tables.
// @Tags         Webhooks
// @Produce      json
// @Param        name  path  string  true  "The application database's connection"
// @Success      200  {object}  TableList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/webhooks/databases/{name}/tables [get]
func (h *handler) tables(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	list, more, err := h.cfg.Service.DatabaseTables(r.Context(), name)
	h.record(r, toolTables, map[string]any{"connection": name}, err)
	switch {
	case errors.Is(err, whsource.ErrInvalid):
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	case err != nil:
		slog.WarnContext(r.Context(), "webhooks: listing a database's tables", "error", logsan.SanitizeForLog(err.Error()))
		httpjson.WriteError(w, http.StatusServiceUnavailable, "The database did not respond. See the page of the connection for details.")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, TableList{Items: list, More: more})
}

// saved is the source named, and answers for one there is not.
func (h *handler) saved(w http.ResponseWriter, r *http.Request, name string) (whsource.Source, bool) {
	all, err := h.cfg.Service.List(r.Context())
	if err != nil {
		h.failed(w, r, "the source could not be read", err)
		return whsource.Source{}, false
	}
	for _, s := range all {
		if s.Name == name {
			return s.WithDefaults(), true
		}
	}
	httpjson.WriteError(w, http.StatusNotFound, notFound)
	return whsource.Source{}, false
}

func (h *handler) record(r *http.Request, tool string, params map[string]any, err error) {
	h.cfg.Trail.Record(r.Context(), h.cfg.Author(r), tool, params, err)
}

// failed answers a refusal in its own words, and anything else as said, with
// the cause in the log.
func (*handler) failed(w http.ResponseWriter, r *http.Request, said string, err error) {
	if errors.Is(err, whsource.ErrInvalid) {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	reqlog.Failed(r, "webhooks: "+said, err)
	httpjson.WriteError(w, http.StatusInternalServerError, strings.ToUpper(said[:1])+said[1:]+". Try again.")
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxExample))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the body cannot be read: "+err.Error())
		return false
	}
	return true
}
