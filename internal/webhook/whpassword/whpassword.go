// Package whpassword is the Mailbox password card on a person's Profile page
// (#3129): an administrator names one person on a mailbox source to set its
// password, and that person sees the sources naming them and sets or
// replaces the password. Nothing else on the source is theirs to change, and
// the password is never answered back, to them or to an administrator.
//
// The value goes through secretset, the one write-only setter: the source's
// store seals it with the platform's key set, the answer says only that it
// is set, by whom and when, and the audit row names the source, never the
// value.
package whpassword

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/secretset"
	"github.com/txn2/mcp-data-platform/internal/webhook/whadmin"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
)

// Prefix is where the cards are served.
const Prefix = "/api/v1/portal/mailbox-passwords"

// maxBody bounds a request: a password and its JSON.
const maxBody = secretset.MaxValueBytes + 1024

// Service is what the routes read and write. *whadmin.Service satisfies it.
type Service interface {
	PasswordsFor(ctx context.Context, email string) ([]whsource.Source, error)
	SetPassword(ctx context.Context, name, value, actor string, at time.Time) (whsource.Source, error)
}

// Config wires the routes.
type Config struct {
	Service Service
	// Email is the signed-in person's address, "" when signed out.
	Email func(r *http.Request) string
	// Setter stores each password and records each set.
	Setter secretset.Setter
}

// Card is one source naming the person, as their Profile page shows it.
type Card struct {
	Source   string `json:"source" example:"team-inbox"`
	Username string `json:"username" example:"lee@example.com"`
	Host     string `json:"host" example:"imap.example.com"`
	Enabled  bool   `json:"enabled"`
	// Set, SetBy and SetAt are whether a password is held, who set it and
	// when; never the password.
	Set   bool       `json:"set"`
	SetBy string     `json:"set_by,omitempty" example:"lee@example.com"`
	SetAt *time.Time `json:"set_at,omitempty"`
}

// cardsResponse is the person's cards.
type cardsResponse struct {
	Cards []Card `json:"cards"`
}

// passwordRequest is a password to set.
type passwordRequest struct {
	Password string `json:"password" example:"app-password"`
}

// Register mounts the routes behind wrap, the portal's sign-in.
func Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler, cfg Config) {
	if cfg.Service == nil || cfg.Email == nil {
		return
	}
	h := &handler{cfg: cfg}
	mux.Handle("GET "+Prefix, wrap(http.HandlerFunc(h.list)))
	mux.Handle("PUT "+Prefix+"/{name}", wrap(http.HandlerFunc(h.set)))
}

type handler struct {
	cfg Config
}

// cardOf is a source as its person's card.
func cardOf(src whsource.Source) Card {
	c := Card{Source: src.Name, Username: src.Auth.Username, Enabled: src.Enabled, Set: src.Auth.Secret != "", SetBy: src.Auth.SecretSetBy}
	if src.Config.IMAP != nil {
		c.Host = src.Config.IMAP.Host
	}
	if !src.Auth.SecretSetAt.IsZero() {
		at := src.Auth.SecretSetAt.UTC()
		c.SetAt = &at
	}
	return c
}

// list answers the mailbox sources naming the signed-in person.
//
// @Summary      List the mailbox passwords I set
// @Description  The mailbox sources an administrator named the signed-in person to set the password of (#3129): each one's name, mailbox, server, whether it is enabled, and whether a password is set, by whom and when. Never the password.
// @Success      200  {object}  cardsResponse
// @Tags         Webhooks
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/mailbox-passwords [get]
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	email := h.cfg.Email(r)
	if email == "" {
		httpjson.WriteError(w, http.StatusUnauthorized, "sign in to set a mailbox password")
		return
	}
	list, err := h.cfg.Service.PasswordsFor(r.Context(), email)
	if err != nil {
		failed(w, err)
		return
	}
	out := cardsResponse{Cards: make([]Card, 0, len(list))}
	for _, src := range list {
		out.Cards = append(out.Cards, cardOf(src))
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// set stores the password of a mailbox source naming the signed-in person.
//
// @Summary      Set a mailbox password
// @Description  Sets or replaces the password of mailbox source NAME, for the one person its administrator named to set it (#3129). The password is encrypted and never shown again, to them or to an administrator; the answer says only that it is set, by whom and when. Nothing else on the source changes: an enabled source reads with it at its next check, and one waiting for it stays off until an administrator enables it.
// @Param        name  path  string           true  "Source name"
// @Param        body  body  passwordRequest  true  "The password"
// @Success      200  {object}  Card
// @Tags         Webhooks
// @Accept       json
// @Produce      json
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/mailbox-passwords/{name} [put]
func (h *handler) set(w http.ResponseWriter, r *http.Request) {
	email := h.cfg.Email(r)
	if email == "" {
		httpjson.WriteError(w, http.StatusUnauthorized, "sign in to set a mailbox password")
		return
	}
	var req passwordRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&req); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	t := &target{svc: h.cfg.Service, name: r.PathValue("name")}
	_, err := h.cfg.Setter.Set(r.Context(), t, req.Password, email)
	req.Password = ""
	switch {
	case errors.Is(err, secretset.ErrInvalid), errors.Is(err, whsource.ErrInvalid):
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, whadmin.ErrNotSetter), errors.Is(err, whadmin.ErrNotFound):
		// A source that names someone else, or none, is refused alike.
		httpjson.WriteError(w, http.StatusForbidden, "You are no longer the person who sets the password for "+t.name+". Ask an administrator.")
	case err != nil:
		failed(w, err)
	default:
		httpjson.WriteJSON(w, http.StatusOK, cardOf(t.saved))
	}
}

// failed answers a store failure without repeating it.
func failed(w http.ResponseWriter, err error) {
	slog.Error("webhooks: a mailbox password request failed", "error", logsan.SanitizeForLog(err.Error()))
	httpjson.WriteError(w, http.StatusInternalServerError, "the password could not be saved; see the server log")
}

// target is one source's password as the setter stores it.
type target struct {
	svc   Service
	name  string
	saved whsource.Source
}

// Store saves value as the source's password through the service.
func (t *target) Store(ctx context.Context, value, actor string, at time.Time) error {
	saved, err := t.svc.SetPassword(ctx, t.name, value, actor, at)
	if err != nil {
		return err //nolint:wrapcheck // the service's refusal is what the route renders
	}
	t.saved = saved
	return nil
}

// Kind is what the audit row calls a mailbox password.
func (*target) Kind() string { return "mailbox_password" }

// Name is the mailbox source the password is for.
func (t *target) Name() string { return t.name }
