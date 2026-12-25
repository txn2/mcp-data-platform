package mentionhttp

import (
	"context"
	"fmt"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	userdir "github.com/txn2/mcp-data-platform/pkg/user"
)

// NameReader gives the names behind addresses. pkg/user.PostgresStore
// implements it.
type NameReader interface {
	Names(ctx context.Context, emails []string) (map[string]string, error)
}

// maxNamesBody holds MaxNames addresses of the longest kind.
const maxNamesBody = 64 << 10

type namesRequest struct {
	Emails []string `json:"emails" example:"dana@example.com"`
}

type namesResponse struct {
	// Names is each person's full name by the address asked for. An address
	// without a name is left out.
	Names map[string]string `json:"names"`
}

// names handles POST /api/v1/portal/users/names. It is a POST so that no
// address stands in a URL, where logs keep it.
//
// @Summary      Get the names behind email addresses
// @Description  Returns the name of each person whose address is given, up to 100 at once, also for another address they sign in with. An address without a name is left out. A person of an external persona is refused, as for the directory.
// @Tags         User
// @Accept       json
// @Produce      json
// @Param        body  body  namesRequest  true  "The addresses"
// @Success      200  {object}  namesResponse
// @Failure      400  {object}  errorBody
// @Failure      401  {object}  errorBody
// @Failure      500  {object}  errorBody
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/users/names [post]
func (h *Handler) names(w http.ResponseWriter, r *http.Request) {
	if h.caller(w, r) == nil {
		return
	}
	var in namesRequest
	if err := httpjson.DecodeBody(w, r, &in, maxNamesBody); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if len(in.Emails) > userdir.MaxNames {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("at most %d addresses at once", userdir.MaxNames))
		return
	}
	found, err := h.deps.Names.Names(r.Context(), in.Emails)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read names")
		return
	}
	writeJSON(w, http.StatusOK, namesResponse{Names: found})
}
