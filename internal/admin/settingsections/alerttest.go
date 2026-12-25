package settingsections

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyalert"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// auditTool names a test in the audit log.
const auditTool = "alert_test"

// Alerts is what every alert is sent through. notifyalert.Sender is one.
type Alerts interface {
	Check(ctx context.Context, r notification.Routing) error
	Told(ctx context.Context, r notification.Routing) []notifyalert.Told
	Tell(ctx context.Context, r notification.Routing, p notification.Payload) int
}

// TestInput asks for a test of an alert.
type TestInput struct {
	// Recipients tests a list that is not saved yet. Left out, the one saved is
	// tested.
	Recipients *notification.RoutingInput `json:"recipients,omitempty"`
}

// ChannelTest is what became of the test in one channel.
type ChannelTest struct {
	Name string `json:"name" example:"store-ops"`
	Sent bool   `json:"sent"`
	// Reason is what the service said when it did not take the message.
	Reason string `json:"reason,omitempty" example:"channel_not_found"`
}

// TestResult is who a test told.
type TestResult struct {
	// People are those who found it in their Inbox, and People's email follows
	// their own choice, as the alert's does.
	People   []notifyalert.Told `json:"people"`
	Channels []ChannelTest      `json:"channels"`
	// ChannelsSent is how many of the channels took it.
	ChannelsSent int `json:"channels_sent" example:"1"`
}

// test handles POST /api/v1/admin/settings/sections/{section}/test.
//
// @Summary      Send a test of an alert
// @Description  Sends a message marked as a test to everyone the section's alert tells: the people and each member of the personas find it in their Inbox, with an email as they chose for alerts, and each channel gets it at once (#3503). The body may name recipients that are not saved yet; without them the saved ones are used. The answer lists the people told and what became of each channel, with what its service said when it refused. Nothing is saved, and the test is in the audit log.
// @Tags         Settings
// @Accept       json
// @Produce      json
// @Param        section  path  string                     true   "The section, such as run-failures"
// @Param        body     body  settingsections.TestInput  false  "Recipients to test that are not saved"
// @Success      200  {object}  settingsections.TestResult
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/sections/{section}/test [post]
func (h *handler) test(w http.ResponseWriter, r *http.Request) {
	s, ok := h.byID[r.PathValue("section")]
	if !ok || !s.Alert {
		httpjson.WriteError(w, http.StatusNotFound, "This section has no alert to test.")
		return
	}
	if h.Alerts == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "This platform sends no notifications. Whoever installed it can turn them on.")
		return
	}
	to, status, why := h.recipients(w, r, s)
	if why != "" {
		httpjson.WriteError(w, status, why)
		return
	}
	out := TestResult{People: h.Alerts.Told(r.Context(), to), Channels: h.testChannels(r.Context(), to.Channels)}
	if len(out.People) == 0 && len(out.Channels) == 0 {
		httpjson.WriteError(w, http.StatusBadRequest, "This alert tells nobody, so there is nobody to send a test to. Add a person, a persona or a channel.")
		return
	}
	for _, c := range out.Channels {
		if c.Sent {
			out.ChannelsSent++
		}
	}
	told := h.Alerts.Tell(r.Context(), notification.Routing{People: to.People, Personas: to.Personas}, testNotice(s.Name))
	h.record(r, s, to, told, out)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// recipients is who to test: those in the body, checked as a save checks them,
// or those the alert has. why is a refusal, answered with status.
func (h *handler) recipients(w http.ResponseWriter, r *http.Request, s *Section) (to notification.Routing, status int, why string) {
	var in TestInput
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&in)
	if err != nil && !errors.Is(err, io.EOF) {
		return to, http.StatusBadRequest, "The request body is not valid JSON."
	}
	if in.Recipients == nil {
		if to, err = h.saved(r, s); err != nil {
			reqlog.Failed(r, "settings: reading who an alert tells failed", err)
			return to, http.StatusInternalServerError, "Who this alert tells could not be read. Nothing was sent."
		}
		return to, 0, ""
	}
	if to, err = in.Recipients.Apply(notification.Routing{}); err != nil {
		return to, http.StatusBadRequest, err.Error()
	}
	err = h.Alerts.Check(r.Context(), to)
	if refused, ok := errors.AsType[*notifyalert.RefusedError](err); ok {
		return to, http.StatusBadRequest, refused.Msg
	}
	if err != nil {
		reqlog.Failed(r, "settings: checking who to test failed", err)
		return to, http.StatusInternalServerError, "The channels could not be read. Nothing was sent."
	}
	return to, 0, ""
}

// saved is who the alert tells now.
func (h *handler) saved(r *http.Request, s *Section) (notification.Routing, error) {
	raw, err := h.ask(r, s.Path)
	if err != nil {
		return notification.Routing{}, err
	}
	var now struct {
		Recipients notification.Routing `json:"recipients"`
	}
	if err := json.Unmarshal(raw, &now); err != nil {
		return notification.Routing{}, fmt.Errorf("who %s tells: %w", s.ID, err)
	}
	return now.Recipients.Normalized(), nil
}

// testChannels posts the test to every channel side by side.
func (h *handler) testChannels(ctx context.Context, names []string) []ChannelTest {
	out := make([]ChannelTest, len(names))
	var g errgroup.Group
	g.SetLimit(atOnce)
	for i, name := range names {
		out[i].Name = name
		if h.Channel == nil {
			out[i].Reason = "This platform sends to no channels."
			continue
		}
		g.Go(func() error {
			if err := h.Channel(ctx, name); err != nil {
				out[i].Reason = reasonOf(name, err)
				return nil
			}
			out[i].Sent = true
			return nil
		})
	}
	_ = g.Wait()
	return out
}

// reasonOf is what a channel's service said, without the channel's name in
// front of it.
func reasonOf(name string, err error) string {
	return strings.TrimPrefix(err.Error(), fmt.Sprintf("channel %q: ", name))
}

// testNotice is what a person finds in their Inbox.
func testNotice(section string) notification.Payload {
	return notification.Payload{Kind: notification.KindAlert, ItemTitle: "Test: " + section, Document: &notification.Document{
		Title:  "Test: " + section,
		Body:   "An administrator sent this test from Settings, " + section + ". You are told when this alert is raised. There is nothing to do.",
		Type:   notification.DocumentTest,
		Source: &notification.DocumentSource{Kind: notification.DocumentSourceAdmin},
	}}
}

// notTakenError is a test that some channels did not take.
type notTakenError struct{ missed, all int }

func (e notTakenError) Error() string {
	return fmt.Sprintf("%d of %d channels did not take it", e.missed, e.all)
}

// record writes the test to the audit log, with who sent it and to whom.
func (h *handler) record(r *http.Request, s *Section, to notification.Routing, told int, out TestResult) {
	var failed error
	if out.ChannelsSent < len(out.Channels) {
		failed = notTakenError{missed: len(out.Channels) - out.ChannelsSent, all: len(out.Channels)}
	}
	h.Trail.Record(r.Context(), h.Actor(r), auditTool, map[string]any{
		"section": s.ID, "people": to.People, "personas": to.Personas, "channels": to.Channels,
		"people_told": told, "channels_sent": out.ChannelsSent,
	}, failed)
}
