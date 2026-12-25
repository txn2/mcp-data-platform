package renamehttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrename"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

const maxNamesBytes = 8 << 10

// namesRequest is the two names of an automation; an absent one stays.
type namesRequest struct {
	DisplayName *string `json:"display_name,omitempty" example:"Sales by region"`
	Name        *string `json:"name,omitempty" example:"sales-by-region"`
}

// namesResponse is the names it has now.
type namesResponse struct {
	DisplayName string `json:"display_name" example:"Sales by region"`
	Name        string `json:"name" example:"sales-by-region"`
	// Version is the automation's version now, for If-Match of the next save.
	Version int `json:"version" example:"9"`
	// Outputs is how many files of the automation moved with its name.
	Outputs int `json:"outputs" example:"4"`
}

// names changes both names at once.
//
// @Summary      Change the names of an automation
// @Description  Changes the name people read, the name in code and links, or both (#3405). Both change, or neither. Restricted to the automation's owner and administrators. GET .../rename?to= says what a new name in code changes.
// @Tags         Scripts
// @Accept       json
// @Produce      json
// @Param        id        path    string        true   "Automation id"
// @Param        If-Match  header  string        false  "The version the page shows"
// @Param        body      body    namesRequest  true   "The names"
// @Success      200  {object}  namesResponse
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  refusal
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/names [put]
func (h *Handler) names(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.caller(w, r)
	if !ok {
		return
	}
	in, ok := readNames(w, r)
	if !ok {
		return
	}
	sc, err := h.deps.Renamer.Script(r.Context(), *actor, r.PathValue("id"))
	if err != nil {
		answer(w, nil, err)
		return
	}
	out := namesResponse{Name: sc.Name}
	save := func(ctx context.Context) error {
		now, ok := h.deps.Edit(w, r.WithContext(ctx), func(s *script.Script) {
			if in.DisplayName != nil {
				s.DisplayName = *in.DisplayName
			}
		})
		if !ok {
			return errAnswered
		}
		out.DisplayName, out.Version = now.DisplayName, now.Version
		return nil
	}
	if in.Name == nil || *in.Name == sc.Name {
		err = save(r.Context())
	} else {
		var done *scriptrename.Result
		if done, err = h.deps.Renamer.RenameWith(r.Context(), *actor, sc, *in.Name, save); err == nil {
			out.Name, out.Outputs = done.Name, done.Outputs
		}
	}
	if !errors.Is(err, errAnswered) {
		answer(w, out, err)
	}
}

// readNames is the names a request asks for, or its answer when it asks for none
// that can be given.
func readNames(w http.ResponseWriter, r *http.Request) (namesRequest, bool) {
	var in namesRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxNamesBytes)).Decode(&in); err != nil || (in.DisplayName == nil && in.Name == nil) {
		httpjson.WriteError(w, http.StatusBadRequest, "send display_name, name, or both")
		return in, false
	}
	if in.Name != nil {
		*in.Name = strings.TrimSpace(*in.Name)
	}
	if in.DisplayName == nil {
		return in, true
	}
	*in.DisplayName = strings.TrimSpace(*in.DisplayName)
	why := refuseDisplay(*in.DisplayName)
	if why != "" {
		httpjson.WriteError(w, http.StatusBadRequest, why)
	}
	return in, why == ""
}

// errAnswered is a save that answered why it was refused.
var errAnswered = errors.New("answered")

func refuseDisplay(name string) string {
	switch n := utf8.RuneCountInString(name); {
	case n == 0:
		return "Type a name."
	case n > script.MaxDisplayNameLen:
		return fmt.Sprintf("The name can have at most %d characters, and this has %d.", script.MaxDisplayNameLen, n)
	}
	return ""
}
