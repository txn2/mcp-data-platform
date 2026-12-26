package oauth

import (
	"context"
	"errors"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/pageframe"
)

// Why a client's request is refused. A program reads the word itself.
var (
	errUnknownClient = errors.New("invalid client_id")
	errEndedClient   = errors.New("client is not active")
	errRedirectURI   = errors.New("invalid redirect_uri")
	errResponseType  = errors.New("unsupported response_type")
	errNoChallenge   = errors.New("code_challenge required")
)

// reasons say the same to those who make the application, on the page a
// browser is shown.
var reasons = map[error]string{
	errUnknownClient: "unknown client",
	errRedirectURI:   "invalid redirect address",
	errResponseType:  "unsupported response type",
	errNoChallenge:   "missing code challenge",
}

// endedClients is a store that keeps the clients an administrator ended.
type endedClients interface {
	ClientEnded(ctx context.Context, clientID string) (bool, error)
}

// refuse answers a request the client made in a wrong way: a page for the
// person in a browser (#3532), the OAuth error for a program.
func (s *Server) refuse(w http.ResponseWriter, r *http.Request, code string, why error) {
	if !pageframe.WantsPage(r) {
		s.writeError(w, http.StatusBadRequest, code, why.Error())
		return
	}
	reason, ok := reasons[why]
	if !ok {
		reason = "unsupported code challenge method"
	}
	s.pages().Wrong(w, reason)
}

// refuseClient answers a request the client may not make. One that an
// administrator ended is named as that to the person who still uses it.
func (s *Server) refuseClient(w http.ResponseWriter, r *http.Request, clientID string, why error) {
	if pageframe.WantsPage(r) && (errors.Is(why, errEndedClient) || s.clientEnded(r.Context(), clientID)) {
		s.pages().Withdrawn(w)
		return
	}
	s.refuse(w, r, errInvalidRequest, why)
}

func (s *Server) clientEnded(ctx context.Context, clientID string) bool {
	store, ok := s.storage.(endedClients)
	if !ok || clientID == "" {
		return false
	}
	ended, err := store.ClientEnded(ctx, clientID)
	return err == nil && ended
}

// fail answers a request the server could not finish.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error, desc string) {
	if pageframe.WantsPage(r) {
		s.pages().Failed(w, r, err)
		return
	}
	s.writeError(w, http.StatusInternalServerError, errServerError, desc)
}
