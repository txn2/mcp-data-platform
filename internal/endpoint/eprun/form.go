package eprun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"go.starlark.net/starlark"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epcollect"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptdialect"
	"github.com/txn2/mcp-data-platform/internal/platform/starlarkconv"
	"github.com/txn2/mcp-data-platform/internal/secretref"
)

// The keys a form's answers carry.
const (
	keyError        = "error" // in the log too
	keyErrors       = "errors"
	keyConfirmation = "confirmation"
	keyRedirect     = "redirect"
	keyNumber       = "number"
	keyFiles        = "files"
	keyReason       = "reason"
	keyWait         = "wait_seconds"
)

// invocation is the function a request calls, the arguments it is called
// with, and how what it returns becomes the response.
type invocation struct {
	name    string
	args    starlark.Tuple
	respond func(starlark.Value) (Response, error)
	// sensitive holds a form submission's sensitive values, which a failure's
	// text never carries into a stored row (#2360). Nil for anything else.
	sensitive *secretref.Redactor
	// caller is who sent the request, nil on a public endpoint (#2403).
	caller *Caller
	// ended is told whether a sending that can be recognized arrived (#3534);
	// nil for any other request.
	ended func(ctx context.Context, as epform.SendState)
}

// invocationFor is what t calls for req (#2176): handle(req) on a script that
// is not a form; on a form, form_spec(req) on a GET or HEAD and form_submit(
// req, values) on anything else, once the submission passed the spec its
// token carries. A submission refused before the script runs is answered
// with the response returned in place of an invocation, and an error when the
// form's history keeps the refusal.
func (r *Runner) invocationFor(ctx context.Context, t *Target, req Request, reqValue starlark.Value) (*invocation, *Response, error) {
	if !t.Form {
		return &invocation{name: scriptdialect.HandlerName, args: starlark.Tuple{reqValue}, respond: handlerResponse}, nil, nil
	}
	if req.Method == http.MethodGet || req.Method == http.MethodHead {
		return &invocation{name: epform.SpecName, args: starlark.Tuple{reqValue}, respond: r.named(ctx, t, req, r.specResponse(ctx, t))}, nil, nil
	}
	ok, refusal := r.checkSubmission(ctx, t, req)
	if refusal != nil {
		return nil, refusal, nil
	}
	if refusal, found := r.scanFiles(ctx, ok); refusal != nil {
		return nil, refusal, found
	}
	return r.submission(ctx, t, req, reqValue, ok)
}

// submission is the call of form_submit a checked submission makes, or the
// answer to one it does not run for: one sent before, or that cannot be saved.
func (r *Runner) submission(ctx context.Context, t *Target, req Request, reqValue starlark.Value, ok checked) (*invocation, *Response, error) {
	send := r.sendOf(t, req, ok)
	s, answer, err := r.begin(ctx, t, send, ok.spec)
	if answer != nil {
		return nil, answer, err
	}
	ended := r.ender(send, s.Began)
	sub := submission{target: t, req: req, spec: ok.spec, values: ok.values, eventID: send, receivedAt: s.Received}
	refused := r.prepareFiles(ctx, &sub, ok.uploads)
	if s.State == epform.SendAccepted {
		resp, err := r.storeAccepted(ctx, sub, refused, ended)
		return nil, &resp, err
	}
	sv, err := starlarkconv.ToStarlark(ok.values)
	if err != nil && refused == nil {
		resp := errorResponse(http.StatusBadRequest, "the submission could not be read")
		refused = &resp
	}
	if refused != nil {
		if ended != nil {
			ended(context.WithoutCancel(ctx), epform.SendFresh)
		}
		return nil, refused, nil // the submitter is answered; the form's history keeps refused files only
	}
	return &invocation{
		name: epform.SubmitName, args: starlark.Tuple{reqValue, sv}, respond: r.submitResponse(ctx, sub),
		sensitive: sensitiveValues(ok.spec.Sensitive(), ok.values), ended: ended,
	}, nil, nil
}

// storeAccepted stores a submission form_submit accepted before and that could
// not be stored then, unless it is refused again.
func (r *Runner) storeAccepted(ctx context.Context, sub submission, refused *Response, ended func(context.Context, epform.SendState)) (Response, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeWithin)
	defer cancel()
	as := epform.SendAccepted
	if refused != nil {
		ended(ctx, as)
		return *refused, nil
	}
	resp, err := r.store(ctx, sub, jsonResponse(http.StatusOK, acceptedAs(sub.spec, numberOf(r.collector(), sub.eventID))))
	if err == nil {
		as = epform.SendArrived
	}
	ended(context.WithoutCancel(ctx), as)
	return resp, redactFailure(sensitiveValues(sub.spec.Sensitive(), sub.values), err)
}

// sensitiveValues records each sensitive field's submitted value under the
// field's name, so a failure's text has it replaced, raw and escaped (#2360).
func sensitiveValues(names []string, values map[string]any) *secretref.Redactor {
	if len(names) == 0 {
		return nil
	}
	red := &secretref.Redactor{}
	for _, name := range names {
		addValue(red, name, values[name])
	}
	return red
}

// addValue records one submitted value: a string as it is, each element of a
// list of choices, anything else as its JSON.
func addValue(red *secretref.Redactor, name string, v any) {
	switch t := v.(type) {
	case nil:
	case string:
		red.Add(name, t)
	case []any:
		for _, e := range t {
			addValue(red, name, e)
		}
	case []string:
		for _, e := range t {
			red.Add(name, e)
		}
	default:
		if b, err := json.Marshal(t); err == nil {
			red.Add(name, string(b))
		}
	}
}

// sensitiveError is a failure whose text has a submission's sensitive values
// replaced; Unwrap keeps the error it came from.
type sensitiveError struct {
	msg string
	err error
}

func (e sensitiveError) Error() string { return e.msg }
func (e sensitiveError) Unwrap() error { return e.err }

// redactFailure is err with red's values replaced in its text, or err when
// there is nothing to replace.
func redactFailure(red *secretref.Redactor, err error) error {
	if err == nil || red.Empty() {
		return err
	}
	return sensitiveError{msg: red.Error(err), err: err}
}

// prepareFiles names where a submission's files will be saved before
// form_submit is handed their addresses (#2333), or the response that
// refuses it: 422 for a file the platform does not store, 503 when they
// cannot be saved here.
func (r *Runner) prepareFiles(ctx context.Context, sub *submission, uploads []epform.Upload) *Response {
	if len(uploads) == 0 {
		return nil
	}
	cs := sub.collected()
	fieldErrs, err := r.collector().Prepare(ctx, &cs, uploads)
	switch {
	case err != nil:
		resp := errorResponse(http.StatusServiceUnavailable, "the submission's files cannot be saved: "+err.Error())
		return &resp
	case len(fieldErrs) > 0:
		resp := jsonResponse(http.StatusUnprocessableEntity, map[string]any{keyErrors: fieldErrs})
		return &resp
	}
	sub.eventID, sub.receivedAt, sub.files = cs.EventID, cs.ReceivedAt, cs.Files
	return nil
}

// handlerResponse is what handle(req) returned as the response, or 500 for
// something that is not one.
func handlerResponse(v starlark.Value) (Response, error) {
	resp, err := responseFrom(v)
	if err != nil {
		return errorResponse(http.StatusInternalServerError, "the endpoint answered with something that is not a response"), err
	}
	return resp, nil
}

// checked is a submission that passed its spec: the spec its token carried,
// its values, and the files it carries. submitted is its fields as they came,
// while they are not checked.
type checked struct {
	spec      epform.Spec
	values    map[string]any
	uploads   []epform.Upload
	submitted map[string][]string
}

// checkSubmission is a submission checked against the spec its token
// carries, or the response that refuses it: 400 for one refused whole, 422
// with the fields it got wrong.
func (r *Runner) checkSubmission(ctx context.Context, t *Target, req Request) (checked, *Response) {
	submitted, uploads, err := epform.Read(req.Header.Get(headerContentType), req.Body)
	if err != nil {
		resp := errorResponse(http.StatusBadRequest, err.Error())
		return checked{}, &resp
	}
	now := r.now()
	token := ""
	if v := submitted[epform.TokenField]; len(v) > 0 {
		token = v[0]
	}
	spec, issued, err := epform.Open(r.FormKey, t.Binding.Name, token, now)
	if err != nil {
		if c, ok := r.sentBefore(ctx, t, req, err, checked{spec: spec, uploads: uploads, submitted: submitted}); ok {
			return c, nil
		}
		return checked{}, refusedForm(err)
	}
	if t.atOnce {
		issued = time.Time{}
	}
	spec = r.collector().Limited(ctx, spec)
	values, fieldErrs, err := epform.Check(spec, issued, submitted, uploads, now)
	switch {
	case err != nil:
		return checked{}, refusedForm(err)
	case len(fieldErrs) > 0:
		resp := refusedFields(fieldErrs, spec.FileFaults(uploads, nil))
		return checked{}, &resp
	}
	return checked{spec: spec, values: values, uploads: uploads}, nil
}

// specResponse answers a GET with the spec form_spec returned, checked, and
// the token a submission carries it back in.
func (r *Runner) specResponse(ctx context.Context, t *Target) func(starlark.Value) (Response, error) {
	return func(v starlark.Value) (Response, error) {
		spec, err := epform.SpecFrom(v)
		if err == nil {
			err = r.storable(spec)
		}
		if err != nil {
			return errorResponse(http.StatusInternalServerError, "the form's spec is not one this platform renders"), err
		}
		token, err := epform.Sign(r.FormKey, t.Binding.Name, spec, r.now())
		if err != nil {
			return errorResponse(http.StatusInternalServerError, "the form could not be signed"), err
		}
		resp := jsonResponse(http.StatusOK, map[string]any{
			"spec": r.collector().Limited(ctx, spec), "form_token": token, "token_field": epform.TokenField, "honeypot_field": epform.HoneypotField,
		})
		resp.Secret = true
		return resp, nil
	}
}

// submitResponse answers a submission with what form_submit returned: None
// accepts it with the spec's confirmation and redirect; {"errors": {...}}
// refuses it field by field (422); {"confirmation": ..., "redirect": ...}
// accepts it with its own. An accepted submission is stored in the form's
// source before it is answered (#2178), and one that could not be stored is
// answered 503 rather than confirmed.
func (r *Runner) submitResponse(ctx context.Context, sub submission) func(starlark.Value) (Response, error) {
	return func(v starlark.Value) (Response, error) {
		if sub.eventID == "" && r.collector() != nil {
			id, err := epcollect.NewEventID()
			if err != nil {
				return errorResponse(http.StatusInternalServerError, "the form failed"), fmt.Errorf("naming the submission: %w", err)
			}
			sub.eventID = id
		}
		resp, err := formAnswer(sub.spec, v, numberOf(r.collector(), sub.eventID))
		if err != nil || resp.Status != http.StatusOK {
			return resp, err
		}
		// form_submit has run, so its answers are stored though whoever sent
		// them has gone.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeWithin)
		defer cancel()
		return r.store(ctx, sub, resp)
	}
}

// storable reports what stops this deployment storing the spec's
// submissions: a sensitive field with no key to encrypt it, or a file field
// with nowhere to save its files.
func (r *Runner) storable(spec epform.Spec) error {
	c := r.collector()
	switch {
	case len(spec.Sensitive()) > 0 && !c.CanSeal():
		return epcollect.ErrCannotSeal
	case !spec.HasFiles():
		return nil
	case !c.CanSaveFiles():
		return epcollect.ErrCannotSaveFiles
	}
	return nil
}

// submission is a submission that passed its spec, on its way to form_submit
// and, accepted, to the form's source: with files, the event Prepare named
// and the files Store saves.
type submission struct {
	target     *Target
	req        Request
	spec       epform.Spec
	values     map[string]any
	eventID    string
	receivedAt time.Time
	files      []epcollect.File
}

// collected is the submission as the collector stores it.
func (s submission) collected() epcollect.Submission {
	out := epcollect.Submission{
		ScriptID: s.target.Script.ID, Endpoint: s.target.Binding.Name, Version: s.target.Version.Version,
		Spec: s.spec, Values: s.values, EventID: s.eventID, ReceivedAt: s.receivedAt, Files: s.files,
	}
	if s.req.Caller != nil {
		out.Submitter = &epcollect.Submitter{UserID: s.req.Caller.UserID, Email: s.req.Caller.Email, AuthType: s.req.Caller.AuthType}
	}
	return out
}

// store writes an accepted submission to its form's source and returns the
// answer accepting it, or the one saying it was not stored. A deployment with
// no webhook sources stores nothing and accepts it, as a form did before
// submissions were stored.
func (r *Runner) store(ctx context.Context, s submission, accepted Response) (Response, error) {
	c := r.collector()
	if c == nil {
		return accepted, nil
	}
	if err := c.Store(ctx, s.collected()); err != nil {
		resp := errorResponse(http.StatusServiceUnavailable, "the submission could not be stored; send it again")
		if ra, ok := errors.AsType[retryable](err); ok && ra.RetryAfter() > 0 {
			resp.Header.Set("Retry-After", strconv.Itoa(ra.RetryAfter()))
		}
		return resp, &unstoredError{err: err}
	}
	return accepted, nil
}

// retryable is a store refusal that says when to send the submission again.
type retryable interface {
	error
	RetryAfter() int
}

// formAnswer is the answer form_submit's return value makes. number is what a
// stored submission is called, "" for one that is not stored.
func formAnswer(spec epform.Spec, v starlark.Value, number string) (Response, error) {
	accepted := acceptedAs(spec, number)
	if v == starlark.None {
		return jsonResponse(http.StatusOK, accepted), nil
	}
	d, ok := v.(*starlark.Dict)
	if !ok {
		return errorResponse(http.StatusInternalServerError, "the form failed"),
			fmt.Errorf("the submit handler %s(req, values) returned %s; it returns None or a dict of errors, confirmation and redirect", epform.SubmitName, v.Type())
	}
	plain, err := starlarkconv.FromStarlark(d)
	if err != nil {
		return errorResponse(http.StatusInternalServerError, "the form failed"), fmt.Errorf("reading what %s returned: %w", epform.SubmitName, err)
	}
	return acceptedOrRefused(accepted, plain)
}

// acceptedOrRefused reads form_submit's dict: errors refuse the submission,
// confirmation and redirect replace the spec's.
func acceptedOrRefused(accepted map[string]any, plain any) (Response, error) {
	m, _ := plain.(map[string]any)
	if errs, ok := m[keyErrors].(map[string]any); ok && len(errs) > 0 {
		return jsonResponse(http.StatusUnprocessableEntity, map[string]any{keyErrors: errs}), nil
	}
	for _, key := range []string{keyConfirmation, keyRedirect} {
		if v, ok := m[key].(string); ok {
			accepted[key] = v
		}
	}
	for key := range m {
		if key != keyErrors && key != keyConfirmation && key != keyRedirect {
			return errorResponse(http.StatusInternalServerError, "the form failed"),
				fmt.Errorf("the submit handler %s(req, values) returned the key %q; it returns errors, confirmation and redirect", epform.SubmitName, key)
		}
	}
	return jsonResponse(http.StatusOK, accepted), nil
}

// jsonResponse is v as a JSON answer.
func jsonResponse(status int, v any) Response {
	body, err := json.Marshal(v)
	if err != nil {
		return errorResponse(http.StatusInternalServerError, "the endpoint could not answer")
	}
	return Response{Status: status, Header: http.Header{headerContentType: {mediaJSON}}, Body: body}
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// errNoForm is a form request on a deployment with no key to sign its token.
var errNoForm = errors.New("this deployment cannot sign a form token: it needs auth.browser_session.signing_key")

// SetCollector is where accepted submissions are stored from here on: the
// webhook receiver, which is assembled after the runner. It is set before
// the routes are served.
func (r *Runner) SetCollector(c *epcollect.Collector) {
	r.mu.Lock()
	r.forms = c
	r.mu.Unlock()
}

func (r *Runner) collector() *epcollect.Collector {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.forms
}
