package eprun

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"go.starlark.net/starlark"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epcollect"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
)

// Sent is what is remembered of a form (#3534): which sendings arrived, and the
// name it last gave itself (internal/endpoint/epsent).
type Sent interface {
	Begin(ctx context.Context, endpointID, id string) (epform.Sending, error)
	Known(ctx context.Context, id string) (bool, error)
	End(ctx context.Context, id string, began time.Time, as epform.SendState) error
	KeepTitle(ctx context.Context, endpoint, title string) error
}

// reasonArriving answers a sending whose first try is still being answered.
const reasonArriving = "arriving"

const (
	// storeWithin and noteWithin bound storing a submission, and noting how its
	// sending ended, which nobody's leaving ends.
	storeWithin = time.Minute
	noteWithin  = 5 * time.Second
	// noteEvery is how often an end that could not be noted is noted again.
	noteEvery = 2 * time.Second
)

// unstoredError is why a submission form_submit accepted could not be stored.
type unstoredError struct{ err error }

func (e *unstoredError) Error() string { return "storing the submission: " + e.err.Error() }
func (e *unstoredError) Unwrap() error { return e.err }

// sendOf is the submission the request's sending makes, "" for a request that
// names none.
func (r *Runner) sendOf(t *Target, req Request, c checked) string {
	if r.Sent == nil {
		return ""
	}
	sender := ""
	if req.Caller != nil {
		sender = req.Caller.UserID + "\x00" + req.Caller.Email
	}
	return epform.SendID(r.FormKey, t.Binding.Name, sender, req.Header.Get(epform.SendHeader), c.spec.Answers(c.values, c.uploads))
}

// sentBefore is the submission of a form that was shown too long ago, when
// form_submit accepted these very answers before: whoever sends them again is told
// that they arrived, and not to fill in the form again.
func (r *Runner) sentBefore(ctx context.Context, t *Target, req Request, refusal error, c checked) (checked, bool) {
	if reason, _ := epform.Refusal(refusal); reason != epform.ReasonOld || r.Sent == nil {
		return checked{}, false
	}
	c.spec = r.collector().Limited(ctx, c.spec)
	values, fieldErrs, err := epform.Check(c.spec, time.Time{}, c.submitted, c.uploads, r.now())
	if err != nil || len(fieldErrs) > 0 {
		return checked{}, false
	}
	c.values = values
	send := r.sendOf(t, req, c)
	if send == "" {
		return checked{}, false
	}
	known, err := r.Sent.Known(ctx, send)
	if err != nil {
		slog.WarnContext(ctx, "a form's earlier sending could not be read", keyError, logsan.SanitizeForLog(err.Error()))
	}
	return c, known && err == nil
}

// begin is a sending that is new and goes on, or that only has to be stored, and
// the zero one for a request that names none; or the answer to one that arrived
// before, or that is being answered now. The answer to one that arrived holds
// the text the form was shown with: what form_submit said the first time is not
// kept, because it can repeat an answer.
func (r *Runner) begin(ctx context.Context, t *Target, send string, spec epform.Spec) (epform.Sending, *Response, error) {
	if send == "" {
		return epform.Sending{}, nil, nil
	}
	// It is begun though whoever sent it has gone meanwhile: one written down and
	// not known here would stand for a try that nobody makes.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), noteWithin)
	defer cancel()
	s, err := r.Sent.Begin(ctx, t.Binding.ID, send)
	var resp Response
	switch {
	case err != nil:
		resp = errorResponse(http.StatusServiceUnavailable, "the submission could not be stored; send it again")
		return s, &resp, fmt.Errorf("noting the sending: %w", err)
	case s.State == epform.SendArrived:
		resp = jsonResponse(http.StatusOK, acceptedAs(spec, numberOf(r.collector(), send)))
		return s, &resp, nil
	case s.State == epform.SendRunning:
		resp = jsonResponse(http.StatusConflict, map[string]any{keyError: "these answers are still being received; ask again in a moment", keyReason: reasonArriving})
		return s, &resp, nil
	}
	return s, nil, nil
}

// ender notes how a sending ended, nil for a request that names none. What
// cannot be noted now is noted once the database answers again: until then the
// sending is taken for one still being answered, and form_submit does not run
// for it a second time.
func (r *Runner) ender(send string, began time.Time) func(context.Context, epform.SendState) {
	if send == "" {
		return nil
	}
	return func(ctx context.Context, as epform.SendState) {
		note := func(ctx context.Context) error {
			ctx, cancel := context.WithTimeout(ctx, noteWithin)
			defer cancel()
			return r.Sent.End(ctx, send, began, as)
		}
		err := note(ctx)
		if err == nil {
			return
		}
		slog.WarnContext(ctx, "a form's sending was not noted; trying again", keyError, logsan.SanitizeForLog(err.Error()))
		go epcollect.NoteLater(ctx, cmp.Or(r.noteEvery, noteEvery), note)
	}
}

// endOf is how a sending answered with resp and err ended.
func endOf(resp Response, err error) epform.SendState {
	_, unstored := errors.AsType[*unstoredError](err)
	switch {
	case unstored:
		return epform.SendAccepted
	case err == nil && resp.Status == http.StatusOK:
		return epform.SendArrived
	}
	return epform.SendFresh
}

// numberOf is what a person is told a submission is called, "" where none is
// stored.
func numberOf(c *epcollect.Collector, id string) string {
	if c == nil {
		return ""
	}
	return epform.SendNumber(id)
}

// acceptedAs is the answer to a submission form_submit accepts.
func acceptedAs(spec epform.Spec, number string) map[string]any {
	out := map[string]any{"ok": true, keyConfirmation: spec.Confirmation, keyRedirect: spec.Redirect}
	if number != "" {
		out[keyNumber] = number
	}
	return out
}

// refusedForm refuses a submission as a whole, with why for the page.
func refusedForm(err error) *Response {
	reason, wait := epform.Refusal(err)
	body := map[string]any{keyError: err.Error(), keyReason: reason}
	if wait > 0 {
		body[keyWait] = wait
	}
	resp := jsonResponse(http.StatusBadRequest, body)
	return &resp
}

// refusedFields refuses answers field by field, and names each file that cannot
// be sent.
func refusedFields(errs map[string]string, files map[string][]epform.FileFault) Response {
	body := map[string]any{keyErrors: errs}
	if len(files) > 0 {
		body[keyFiles] = files
	}
	return jsonResponse(http.StatusUnprocessableEntity, body)
}

// named is respond, keeping the name the form gives itself in what it shows
// everybody: in answer to a request with no caller, query or cookie, in its
// application's last environment, and from the approved version. A form for
// signed-in people keeps none: its name may be meant for the person it is shown
// to, and its sign-in page is open to everybody.
func (r *Runner) named(ctx context.Context, t *Target, req Request, respond func(starlark.Value) (Response, error)) func(starlark.Value) (Response, error) {
	if r.Sent == nil || !shownToEverybody(t, req) || t.earlier || scriptsession.NoWrites(ctx) {
		return respond
	}
	return func(v starlark.Value) (Response, error) {
		resp, err := respond(v)
		if err != nil || resp.Status != http.StatusOK {
			return resp, err
		}
		return resp, r.keepName(ctx, t, v)
	}
}

// shownToEverybody reports whether what t answers req with is what anybody is
// shown.
func shownToEverybody(t *Target, req Request) bool {
	return req.Caller == nil && len(req.Query) == 0 && len(req.Cookies) == 0 &&
		t.Binding.AuthMode != epbinding.AuthAuthenticated && t.Version.Version == t.stamp.ApprovedVersion
}

// keepName keeps the name in the spec v, unless it is the one kept last.
func (r *Runner) keepName(ctx context.Context, t *Target, v starlark.Value) error {
	spec, err := epform.SpecFrom(v)
	if err != nil {
		return fmt.Errorf("reading the form's name: %w", err)
	}
	if last, ok := r.titles.Load(t.Binding.ID); ok && last == spec.Title {
		return nil
	}
	if err := r.Sent.KeepTitle(ctx, t.Binding.Name, spec.Title); err != nil {
		slog.WarnContext(ctx, "a form's name was not kept", keyError, logsan.SanitizeForLog(err.Error()))
		return nil
	}
	r.titles.Store(t.Binding.ID, spec.Title)
	return nil
}
