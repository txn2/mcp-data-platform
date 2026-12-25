package apppages

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/apphttp"
)

// available says whether a name can be taken.
type available struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty" example:"An application with this name exists. Choose another name."`
}

// nameAvailable answers whether an application can take a name.
//
// @Summary      Whether an application name is free
// @Description  Whether a new or a renamed application can take the name, by the rules creating one applies, with the reason when it cannot. Applications are readable by everyone signed in, so one that has the name is said; a site that has it is not told as one.
// @Param        name  query  string  true  "The name"
// @Success      200  {object}  available
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/application-name-available [get]
func (p *pages) nameAvailable(w http.ResponseWriter, r *http.Request) {
	if _, ok := apphttp.ActorOf(w, r, p.Actor); !ok {
		return
	}
	name := r.URL.Query().Get("name")
	if application.CheckNewName(name) != nil {
		apphttp.Answer(w, available{Reason: nameRule(name)}, nil)
		return
	}
	app, site, err := p.NameHeld(r.Context(), name)
	switch {
	case err != nil:
		apphttp.Answer(w, nil, err)
	case app:
		apphttp.Answer(w, available{Reason: "An application with this name exists. Choose another name."}, nil)
	case site:
		apphttp.Answer(w, available{Reason: "This name cannot be used. Choose another name."}, nil)
	default:
		apphttp.Answer(w, available{Available: true}, nil)
	}
}

// maxName is the most characters a name has.
const maxName = 63

// nameRule says what is wrong with a name.
func nameRule(name string) string {
	switch {
	case name == "":
		return "Type a name."
	case len([]rune(name)) > maxName:
		return "The name has " + strconv.Itoa(len([]rune(name))) + " characters. Up to " + strconv.Itoa(maxName) + " are allowed."
	case strings.Contains(name, "--"):
		return "Use one dash at a time: two dashes are kept for the addresses of sites."
	}
	return "Use small letters, numbers and dashes, and start with a letter."
}
