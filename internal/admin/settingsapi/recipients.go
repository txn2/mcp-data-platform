package settingsapi

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/notification/notifyalert"
	"github.com/txn2/mcp-data-platform/internal/notification/notifychannel"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// RecipientChecker checks and resolves who an alert is sent to (#2909):
// whether each persona and channel exists, and the people a routing reaches
// now. notifyalert.Sender implements it.
type RecipientChecker interface {
	Check(ctx context.Context, r notification.Routing) error
	Told(ctx context.Context, r notification.Routing) []notifyalert.Told
	Left(r notification.Routing) []string
}

// routingValid refuses an alert's recipients naming a persona or channel
// that does not exist, or a channel that is turned off, answering 400 itself, so an operator's typo is
// reported where it was made rather than discovered when the alert fires into
// nothing. With no checker wired the channels are checked against the
// channel store and any persona is refused.
func (h *handler) routingValid(w http.ResponseWriter, r *http.Request, to notification.Routing) bool {
	var err error
	if h.cfg.Recipients == nil {
		err = notifyalert.ValidateRouting(r.Context(), h.cfg.Channels, nil, to)
	} else {
		err = h.cfg.Recipients.Check(r.Context(), to)
	}
	var refused *notifyalert.RefusedError
	switch {
	case err == nil:
		return true
	case errors.As(err, &refused):
		writeError(w, http.StatusBadRequest, refused.Msg)
	default:
		writeError(w, http.StatusInternalServerError, "reading notification channels failed")
	}
	return false
}

// RecipientDirectory is what the recipients control shows beside an alert's
// routing (#2909): every persona with how many people it reaches now, and
// whether an address belongs to someone with an account here.
type RecipientDirectory interface {
	Personas(ctx context.Context) []PersonaOption
	HasAccount(ctx context.Context, email string) bool
}

// PersonaOption is one persona an alert may name, with how many people it
// reaches now.
type PersonaOption struct {
	Name        string `json:"name" example:"ops"`
	DisplayName string `json:"display_name" example:"Operations"`
	People      int    `json:"people" example:"9"`
}

// RecipientsView is who an alert's routing tells now, and what is wrong with
// any recipient it names. Every list is [], never null.
type RecipientsView struct {
	// People is everyone told now: the addresses named and each member of
	// the personas named, once each.
	People []string `json:"people"`
	// Told is the same people, each with whether the alert names them and the
	// personas they are told through (#3503). Their names come from
	// POST /portal/users/names.
	Told []notifyalert.Told `json:"told"`
	// Channels is how many of the channels named exist and are enabled.
	Channels int `json:"channels" example:"1"`
	// PersonaOptions is every persona an alert may name, with its people.
	PersonaOptions []PersonaOption `json:"persona_options"`
	// UnknownPersonas are personas named that no longer exist.
	UnknownPersonas []string `json:"unknown_personas"`
	// EmptyPersonas are personas named that nobody holds yet.
	EmptyPersonas []string `json:"empty_personas"`
	// UnknownChannels are channels named that no longer exist.
	UnknownChannels []string `json:"unknown_channels"`
	// DisabledChannels are channels named that are turned off.
	DisabledChannels []string `json:"disabled_channels"`
	// DisconnectedChannels are channels named whose connection is gone, so
	// nothing reaches them (#3503).
	DisconnectedChannels []string `json:"disconnected_channels"`
	// Left are addresses named whose person is set to No access. They are
	// told nothing.
	Left []string `json:"left"`
	// NoAccount are addresses named that no account here holds; they get
	// email only.
	NoAccount []string `json:"no_account"`
}

// resolveRecipients handles POST /api/v1/admin/settings/alert-recipients/resolve.
//
// @Summary      Preview who an alert's recipients tell
// @Description  Resolves an alert's recipients as they would be sent now (#2909): people is everyone told (the addresses named and each member of the personas named, once each), channels how many named channels exist and are enabled, and persona_options every persona with how many people it reaches. unknown_personas and unknown_channels name recipients that no longer exist, empty_personas personas nobody holds yet, disabled_channels channels turned off, disconnected_channels channels whose connection is gone, left addresses whose person is set to No access and is told nothing, and no_account addresses with no account here, which get email only. told lists the same people with whether the alert names them and the personas they are told through. Nothing is stored or sent.
// @Tags         Settings
// @Accept       json
// @Produce      json
// @Param        request  body  notification.Routing  true  "The recipients to preview"
// @Success      200  {object}  RecipientsView
// @Failure      400  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/alert-recipients/resolve [post]
func (h *handler) resolveRecipients(w http.ResponseWriter, r *http.Request) {
	var in notification.Routing
	if err := h.cfg.Decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	to, err := (&notification.RoutingInput{People: &in.People, Personas: &in.Personas, Channels: &in.Channels}).Apply(notification.Routing{})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx := r.Context()
	view := RecipientsView{
		People: to.People, Told: []notifyalert.Told{}, Left: []string{}, DisconnectedChannels: []string{},
		PersonaOptions: []PersonaOption{}, UnknownPersonas: []string{}, EmptyPersonas: []string{},
		UnknownChannels: []string{}, DisabledChannels: []string{}, NoAccount: []string{},
	}
	if h.cfg.Recipients != nil {
		view.Told, view.Left = h.cfg.Recipients.Told(ctx, to), h.cfg.Recipients.Left(to)
		view.People = make([]string, 0, len(view.Told))
		for _, t := range view.Told {
			view.People = append(view.People, t.Email)
		}
	}
	if !h.resolveChannels(w, r, to.Channels, &view) {
		return
	}
	h.resolvePersonas(ctx, to.Personas, &view)
	for _, addr := range to.People {
		if !slices.Contains(view.Left, addr) && !h.cfg.Directory.HasAccount(ctx, addr) {
			view.NoAccount = append(view.NoAccount, addr)
		}
	}
	writeJSON(w, http.StatusOK, view)
}

// resolvePersonas lists every persona an alert can name with its people into
// view, and the named personas that do not exist or hold nobody.
func (h *handler) resolvePersonas(ctx context.Context, names []string, view *RecipientsView) {
	view.PersonaOptions = append(view.PersonaOptions, h.cfg.Directory.Personas(ctx)...)
	people := make(map[string]int, len(view.PersonaOptions))
	for _, p := range view.PersonaOptions {
		people[p.Name] = p.People
	}
	for _, name := range names {
		n, ok := people[name]
		switch {
		case !ok:
			view.UnknownPersonas = append(view.UnknownPersonas, name)
		case n == 0:
			view.EmptyPersonas = append(view.EmptyPersonas, name)
		}
	}
}

// resolveChannels counts the named channels that exist and are enabled into
// view and lists the rest, answering a store failure itself.
func (h *handler) resolveChannels(w http.ResponseWriter, r *http.Request, names []string, view *RecipientsView) bool {
	for _, name := range names {
		var ch *notification.Channel
		err := notifychannel.ErrChannelNotFound
		if h.cfg.Channels != nil {
			ch, err = h.cfg.Channels.Get(r.Context(), name)
		}
		switch {
		case errors.Is(err, notifychannel.ErrChannelNotFound):
			view.UnknownChannels = append(view.UnknownChannels, name)
		case err != nil:
			writeError(w, http.StatusInternalServerError, "reading notification channels failed")
			return false
		case !ch.Enabled:
			view.DisabledChannels = append(view.DisabledChannels, name)
		case ch.Connection != "" && h.cfg.ConnectionExists != nil && !h.cfg.ConnectionExists(r.Context(), ch.Connection):
			view.DisconnectedChannels = append(view.DisconnectedChannels, name)
		default:
			view.Channels++
		}
	}
	return true
}
