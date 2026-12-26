// Package conneditapi is what the connection editor asks before anything is
// saved (#3470): whether a name is free, whether the settings work, where a
// sign-in's answer has its token, and what a certificate or key file is.
package conneditapi

import (
	"context"
	"crypto/x509"
	"database/sql"
	"encoding/pem"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/admin/connlistapi"
	"github.com/txn2/mcp-data-platform/internal/admin/connsave"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/connserved"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/serverlist"
	"github.com/txn2/mcp-data-platform/internal/upstreamauth/googlekey"
	"github.com/txn2/mcp-data-platform/internal/upstreamauth/sessionlogin"
)

// Config is what the routes use.
type Config struct {
	Save connsave.Service
	// Live are the connections this process serves.
	Live func() []connserved.Live
	DB   *sql.DB
	// Trail records each try with who made it.
	Trail  adminchange.Trail
	Decode func(w http.ResponseWriter, r *http.Request, dst any) error
	Author func(ctx context.Context) string
	// Redirect is the address an app is registered with at another service.
	Redirect func(r *http.Request) string
}

type handler struct{ cfg Config }

// Register adds the routes to mux, which is behind the administrators'
// sign-in.
func Register(mux *http.ServeMux, cfg Config) {
	h := &handler{cfg: cfg}
	mux.HandleFunc("GET /api/v1/admin/connection-instances/name-available", h.name)
	mux.HandleFunc("GET /api/v1/admin/connection-instances/editor", h.editor)
	mux.HandleFunc("GET /api/v1/admin/connection-instances/catalog-choices", h.catalogs)
	mux.HandleFunc("POST /api/v1/admin/connection-instances/check", h.check)
	mux.HandleFunc("POST /api/v1/admin/connection-instances/try-sign-in", h.trySignIn)
	mux.HandleFunc("POST /api/v1/admin/connection-instances/read-file", h.readFile)
}

// NameAnswer says whether a name is free.
type NameAnswer struct {
	Available bool   `json:"available" example:"false"`
	Reason    string `json:"reason,omitempty" example:"A connection of this type with this name already exists."`
}

// name handles GET /api/v1/admin/connection-instances/name-available.
//
// @Summary      Check a connection's name
// @Description  Says whether a new connection of the kind can have the name, by the same rule as adding it: 1 to 64 small letters, numbers, dashes and underscores, beginning with a letter, and no other connection of the kind has it.
// @Tags         Connections
// @Produce      json
// @Param        kind  query  string  true  "Kind (trino, s3, mcp, api, graphql, appdb)"
// @Param        name  query  string  true  "Name"
// @Success      200  {object}  NameAnswer
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/name-available [get]
func (h *handler) name(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	if !connserved.Kinds[kind] {
		httpjson.WriteError(w, http.StatusBadRequest, "unknown connection kind")
		return
	}
	out := NameAnswer{Available: true}
	if err := h.cfg.Save.Name(r.Context(), kind, r.URL.Query().Get("name"), h.cfg.Live()); err != nil {
		out = NameAnswer{Reason: err.Error()}
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// Editor is what the editor says besides the connection.
type Editor struct {
	// Servers is how many servers run the portal, 0 when it is not known: each
	// opens up to max_conns connections to an application database.
	Servers int `json:"servers" example:"2"`
	// RedirectURL is what an app at another service is registered with.
	RedirectURL string `json:"redirect_url" example:"https://portal.example.com/api/v1/admin/oauth/callback"`
}

// editor handles GET /api/v1/admin/connection-instances/editor.
//
// @Summary      Get what the connection editor shows
// @Description  Returns how many servers run the portal, each of which opens its own connections to an application database, and the address to register an app with at an OAuth service.
// @Tags         Connections
// @Produce      json
// @Success      200  {object}  Editor
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/editor [get]
func (h *handler) editor(w http.ResponseWriter, r *http.Request) {
	servers, err := serverlist.Count(r.Context(), h.cfg.DB)
	if err != nil {
		listanswer.Failed(w, r, "the number of servers", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, Editor{Servers: servers, RedirectURL: h.cfg.Redirect(r)})
}

// Settings are the settings of a connection that is not saved. A secret that
// was not entered again is sent as [REDACTED].
type Settings struct {
	Kind   string         `json:"kind" example:"trino"`
	Name   string         `json:"name" example:"warehouse"`
	Config map[string]any `json:"config"`
}

func (h *handler) settings(w http.ResponseWriter, r *http.Request) (Settings, bool) {
	var in Settings
	if err := h.cfg.Decode(w, r, &in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return in, false
	}
	if !connserved.Kinds[in.Kind] {
		httpjson.WriteError(w, http.StatusBadRequest, "unknown connection kind")
		return in, false
	}
	return in, true
}

// check handles POST /api/v1/admin/connection-instances/check.
//
// @Summary      Try a connection's settings before saving them
// @Description  Asks the other system once with the settings of the body, the way a saved connection does and by the same rules of where the platform may connect to. Nothing is stored, nothing is changed there, and the audit log records who tried which address. state is works, refused (it answered and refused the user, key or password), down, enter_again, waiting (a stored secret has no value yet) or sign_in (a person signs in once it is saved). A kept secret ([REDACTED]) and a stored one are only sent to the address the connection was saved with: with another address, port or protection the answer is enter_again, with the settings in fields. An MCP server's tools are listed with their names in the portal, a Trino server's catalogs with the schemas of the one that is set, and a file store's buckets. Settings a save would refuse are refused with 400.
// @Tags         Connections
// @Accept       json
// @Produce      json
// @Param        body  body  Settings  true  "The settings"
// @Success      200  {object}  connsave.Outcome
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/check [post]
func (h *handler) check(w http.ResponseWriter, r *http.Request) {
	in, ok := h.settings(w, r)
	if !ok {
		return
	}
	address := connlistapi.Address(in.Kind, in.Config)
	out, err := h.cfg.Save.Try(r.Context(), in.Kind, in.Name, in.Config, h.cfg.DB)
	h.record(r, tried{tool: "connection_check", in: in, address: address, state: out.State, err: err})
	if err != nil {
		refused(w, err)
		return
	}
	if out.State == connsave.Works {
		out.Warnings = connsave.Warnings(in.Kind, in.Config)
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// SignInAnswer is what a tried sign-in found.
type SignInAnswer struct {
	connsave.Outcome
	// Places are the values of the answer. A text is told by its length, never
	// by itself.
	Places []sessionlogin.Place `json:"places"`
}

// trySignIn handles POST /api/v1/admin/connection-instances/try-sign-in.
//
// @Summary      Try a session sign-in before saving it
// @Description  Signs in once with the settings of an API or GraphQL connection that signs in for a session, and lists the values of the answer, for choosing which one is the token. A text is told by its length and never by itself, since it may be the token. Nothing is stored; a session whose token and sign-out address are set is ended again. It is recorded and held to the same rules as check.
// @Tags         Connections
// @Accept       json
// @Produce      json
// @Param        body  body  Settings  true  "The settings"
// @Success      200  {object}  SignInAnswer
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/try-sign-in [post]
func (h *handler) trySignIn(w http.ResponseWriter, r *http.Request) {
	in, ok := h.settings(w, r)
	if !ok {
		return
	}
	address, _ := in.Config["session_login_url"].(string)
	address = connlistapi.Address("mcp", map[string]any{"endpoint": address})
	out, places, err := h.cfg.Save.TrySignIn(r.Context(), in.Kind, in.Name, in.Config)
	h.record(r, tried{tool: "connection_try_sign_in", in: in, address: address, state: out.State, err: err})
	if err != nil {
		refused(w, err)
		return
	}
	if places == nil {
		places = []sessionlogin.Place{}
	}
	httpjson.WriteJSON(w, http.StatusOK, SignInAnswer{Outcome: out, Places: places})
}

// tried is a try and how it ended.
type tried struct {
	tool    string
	in      Settings
	address string
	state   string
	err     error
}

// record writes who tried which address and how it ended. No setting beside
// the address is in it.
func (h *handler) record(r *http.Request, t tried) {
	h.cfg.Trail.Record(context.WithoutCancel(r.Context()), h.cfg.Author(r.Context()), t.tool,
		map[string]any{"kind": t.in.Kind, "name": t.in.Name, "address": t.address, "state": t.state}, t.err)
}

func refused(w http.ResponseWriter, err error) {
	if no, ok := errors.AsType[*connsave.RefusedError](err); ok {
		no.Write(w)
		return
	}
	httpjson.WriteError(w, http.StatusInternalServerError, "the settings could not be judged")
}

// The files the editor takes.
const (
	fileCertificate = "certificate"
	fileKey         = "key"
	fileGoogle      = "google_key"
)

// File is a file to read.
type File struct {
	Kind string `json:"kind" example:"certificate" enums:"certificate,key,google_key"`
	Text string `json:"text"`
}

// FileFacts are what a file says of itself, never its key.
type FileFacts struct {
	OK bool `json:"ok" example:"true"`
	// Reason is why it cannot be used.
	Reason    string     `json:"reason,omitempty" example:"This is not a certificate."`
	Subject   string     `json:"subject,omitempty" example:"CN=portal"`
	Issuer    string     `json:"issuer,omitempty" example:"CN=Example CA"`
	NotBefore *time.Time `json:"not_before,omitempty"`
	NotAfter  *time.Time `json:"not_after,omitempty"`
	// Certificates counts those of a file with several.
	Certificates int                 `json:"certificates,omitempty" example:"1"`
	Google       *googlekey.Identity `json:"google,omitempty"`
}

// readFile handles POST /api/v1/admin/connection-instances/read-file.
//
// @Summary      Read a certificate or key file
// @Description  Says what a certificate or a key file is before it is saved: until when a certificate is valid and who issued it, or which account and project a Google key file is for. A file that cannot be used answers ok false with the reason. Nothing is stored, and no key is in the answer.
// @Tags         Connections
// @Accept       json
// @Produce      json
// @Param        body  body  File  true  "The file's text and what it should be"
// @Success      200  {object}  FileFacts
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/read-file [post]
func (h *handler) readFile(w http.ResponseWriter, r *http.Request) {
	var in File
	if err := h.cfg.Decode(w, r, &in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	var out FileFacts
	switch in.Kind {
	case fileCertificate:
		out = certificate(in.Text)
	case fileKey:
		out = key(in.Text)
	case fileGoogle:
		out = google(in.Text)
	default:
		httpjson.WriteError(w, http.StatusBadRequest, "kind is certificate, key or google_key")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// certificate reads the first certificate of text, the one that is sent, and
// the day the earliest of them ends.
func certificate(text string) FileFacts {
	out, rest := FileFacts{}, []byte(text)
	for {
		var block *pem.Block
		if block, rest = pem.Decode(rest); block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return FileFacts{Reason: "This certificate is not valid."}
		}
		out.Certificates++
		if out.Certificates == 1 {
			out.OK, out.Subject, out.Issuer, out.NotBefore = true, cert.Subject.String(), cert.Issuer.String(), &cert.NotBefore
		}
		if out.NotAfter == nil || cert.NotAfter.Before(*out.NotAfter) {
			out.NotAfter = &cert.NotAfter
		}
	}
	if !out.OK {
		return FileFacts{Reason: "This is not a certificate. A certificate begins with -----BEGIN CERTIFICATE-----."}
	}
	return out
}

func key(text string) FileFacts {
	block, _ := pem.Decode([]byte(text))
	switch {
	case block == nil || !strings.HasSuffix(block.Type, "PRIVATE KEY"):
		return FileFacts{Reason: "This is not a private key. A private key begins with -----BEGIN PRIVATE KEY-----."}
	case block.Type == "ENCRYPTED PRIVATE KEY" || block.Headers["DEK-Info"] != "":
		return FileFacts{Reason: "This key is protected with a password. Remove the password from the key, then upload it again."}
	}
	for _, reads := range []func([]byte) bool{
		func(b []byte) bool { _, err := x509.ParsePKCS8PrivateKey(b); return err == nil },
		func(b []byte) bool { _, err := x509.ParsePKCS1PrivateKey(b); return err == nil },
		func(b []byte) bool { _, err := x509.ParseECPrivateKey(b); return err == nil },
	} {
		if reads(block.Bytes) {
			return FileFacts{OK: true}
		}
	}
	return FileFacts{Reason: "This key is not valid."}
}

func google(text string) FileFacts {
	file, err := googlekey.Parse(text)
	if err != nil {
		return FileFacts{Reason: err.Error()}
	}
	id := file.Identity()
	return FileFacts{OK: true, Google: &id}
}
