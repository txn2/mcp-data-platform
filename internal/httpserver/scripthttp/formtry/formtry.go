// Package formtry tries an automation that is a form from its code page
// (#3406): the form's questions with the values of its last submission, and
// one submission of the values a person chose, sent with that person's own
// rights and stored nowhere.
//
// Who may: the automation's owner and administrators, as a dry run. What it
// could give away is the last submission: they read it on its own page too,
// and here its encrypted answers are left out and named instead.
package formtry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"

	"github.com/google/uuid"
	"go.starlark.net/starlark"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eprun"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp/draftview"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptdialect"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptdraft"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlint"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

const maxBody = 2 << 20

// Deps is what the routes read.
type Deps struct {
	Scripts interface {
		GetByID(ctx context.Context, id string) (*script.Script, error)
	}
	Runner *eprun.Runner
	Drafts interface {
		Run(ctx context.Context, req scriptdraft.Request) (*scriptdraft.Outcome, error)
	}
	Destinations []script.Destination
	// Owned is the id of the automation in the path for its owner or an
	// administrator, or writes the refusal and reports false.
	Owned func(w http.ResponseWriter, r *http.Request) (id, actor string, ok bool)
	// Identity is who tries it: the try has their rights and nobody else's.
	Identity func(*http.Request) scriptdraft.Identity
	// Latest is the values of the newest submission, without encrypted ones.
	Latest func(ctx context.Context, scriptID string) (map[string]any, error)
}

type api struct{ Deps }

// Mount serves the routes; none without a form runner.
func Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler, d Deps) {
	if d.Runner == nil || d.Drafts == nil {
		return
	}
	a := &api{Deps: d}
	mux.Handle("POST /api/v1/portal/scripts/{id}/form-try/questions", wrap(http.HandlerFunc(a.questions)))
	mux.Handle("POST /api/v1/portal/scripts/{id}/form-try", wrap(http.HandlerFunc(a.try)))
}

type tryRequest struct {
	// Source is unsaved code to try; empty tries the saved version.
	Source string         `json:"source,omitempty"`
	Values map[string]any `json:"values,omitempty"`
	// AllowWrites lets the form really write. Without it the try stops before
	// the first step that would.
	AllowWrites bool `json:"allow_writes,omitempty"`
}

// Questions is a form ready to try.
type Questions struct {
	Fields []epform.Field `json:"fields"`
	// Values is the values of the last submission that still fit a field,
	// and Enter the names of the encrypted fields, which are never filled in.
	Values map[string]any `json:"values"`
	Enter  []string       `json:"enter"`
	// Refusal is why the form cannot be tried here.
	Refusal string `json:"refusal,omitempty"`
}

// Tried is what one try did.
type Tried struct {
	Accepted     bool   `json:"accepted"`
	Confirmation string `json:"confirmation,omitempty" example:"Thank you."`
	Redirect     string `json:"redirect,omitempty"`
	// Errors is why each value was refused, by field.
	Errors map[string]string `json:"errors"`
	// Run is what the code did, absent when a value was refused before it ran.
	Run *draftview.Response `json:"run,omitempty"`
}

// questions answers the form's fields.
//
// @Summary      Read the questions of a form to try it
// @Description  Runs form_spec of the saved version, or of the unsaved source sent, as a draft under the caller's own rights, and answers its fields with the values of the last submission that still fit. Encrypted fields are named in enter and never filled in. Restricted to the automation's owner and administrators.
// @Tags         Scripts
// @Accept       json
// @Produce      json
// @Param        id    path  string              true   "Script ID"
// @Param        body  body  formtry.tryRequest  false  "Unsaved code"
// @Success      200  {object}  formtry.Questions
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/form-try/questions [post]
func (a *api) questions(w http.ResponseWriter, r *http.Request) {
	t, _, ok := a.start(w, r)
	if !ok {
		return
	}
	form, err := t.spec(r.Context())
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "The questions of the form could not be read: "+err.Error())
		return
	}
	spec := form.spec
	out := Questions{Fields: spec.Fields, Enter: spec.Sensitive(), Refusal: cannot(spec)}
	if out.Enter == nil {
		out.Enter = []string{}
	}
	var last map[string]any
	if a.Latest != nil {
		if last, err = a.Latest(r.Context(), t.script.ID); err != nil {
			// The form can be tried without the last values.
			slog.WarnContext(r.Context(), "form try: reading the last submission failed", "error", logsan.SanitizeForLog(err.Error()))
		}
	}
	out.Values = filledIn(spec, last)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// filledIn are the values the fields start with: those of the form, and over
// them those of the last submission.
func filledIn(spec epform.Spec, last map[string]any) map[string]any {
	values := map[string]any{}
	for _, f := range spec.Fields {
		if f.Sensitive || f.Type == epform.TypeFile {
			continue
		}
		if v, ok := spec.Prefill[f.Name]; ok {
			values[f.Name] = v
		}
		if v, ok := last[f.Name]; ok && f.Type != epform.TypeHidden {
			values[f.Name] = v
		}
	}
	return values
}

// try sends the form once.
//
// @Summary      Try a form
// @Description  Sends the form of the saved version, or of the unsaved source sent, once with the values given, as a draft under the caller's own rights. The submission is stored nowhere. Without allow_writes the try stops before the first step that would write (run.refused_write); with it the form really writes, as a real submission does. A value the form refuses is in errors. Such a try is not recorded for a test, since a submission can hold private values. Restricted to the automation's owner and administrators.
// @Tags         Scripts
// @Accept       json
// @Produce      json
// @Param        id    path  string              true  "Script ID"
// @Param        body  body  formtry.tryRequest  true  "Values, and whether it may write"
// @Success      200  {object}  formtry.Tried
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/form-try [post]
func (a *api) try(w http.ResponseWriter, r *http.Request) {
	t, in, ok := a.start(w, r)
	if !ok {
		return
	}
	form, err := t.spec(r.Context())
	if err != nil {
		if form.ran == nil {
			t.refuse(w, err)
			return
		}
		view := draftview.Of(form.ran)
		httpjson.WriteJSON(w, http.StatusOK, Tried{Errors: map[string]string{}, Run: &view})
		return
	}
	if why := cannot(form.spec); why != "" {
		httpjson.WriteError(w, http.StatusBadRequest, why)
		return
	}
	out, err := t.send(r.Context(), in, form.token)
	if err != nil {
		t.refuse(w, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// cannot is why a form is not tried here, "" when it is.
func cannot(spec epform.Spec) string {
	for _, f := range spec.Fields {
		if f.Type == epform.TypeFile && f.Required {
			return "This form asks for a file. Open the preview of the form to try it with one."
		}
	}
	return ""
}

func (a *api) start(w http.ResponseWriter, r *http.Request) (*attempt, tryRequest, bool) {
	var in tryRequest
	id, _, ok := a.Owned(w, r)
	if !ok {
		return nil, in, false
	}
	if r.ContentLength != 0 && json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&in) != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
		return nil, in, false
	}
	sc, err := a.Scripts.GetByID(r.Context(), id)
	if err != nil || sc == nil {
		httpjson.WriteError(w, http.StatusNotFound, "script not found")
		return nil, in, false
	}
	source := script.DraftSource(in.Source, sc)
	switch {
	case script.RefuseDraftRun(sc) != nil:
		httpjson.WriteError(w, http.StatusBadRequest, script.RefuseDraftRun(sc).Error())
		return nil, in, false
	case !epform.DefinesSource(source):
		httpjson.WriteError(w, http.StatusBadRequest, "This code is not a form, or it has a mistake. Press “Check” to see it.")
		return nil, in, false
	}
	if detail := scriptlint.DraftRefusal(source, a.Destinations); detail != "" {
		httpjson.WriteError(w, http.StatusBadRequest, detail)
		return nil, in, false
	}
	return &attempt{api: a, script: sc, source: source, id: uuid.NewString(), as: a.Identity(r)}, in, true
}

// attempt is one try: what is tried and who tries it.
type attempt struct {
	*api
	script *script.Script
	source string
	id     string
	as     scriptdraft.Identity
}

func (*attempt) refuse(w http.ResponseWriter, err error) {
	if errors.Is(err, scriptdraft.ErrBusy) {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "Too many tries are running at the moment. Wait a moment and try again.")
		return
	}
	httpjson.WriteError(w, http.StatusBadRequest, err.Error())
}

// serve sends one request to the form as its preview does, and answers what
// the code did beside the form's answer: nil when it did not run.
func (t *attempt) serve(ctx context.Context, method string, body []byte, writes bool) (eprun.Response, *scriptdraft.Outcome, error) {
	var ran *scriptdraft.Outcome
	exec := func(ctx context.Context, name string, args starlark.Tuple) (starlark.Value, error) {
		var returned starlark.Value = starlark.None
		out, err := t.Drafts.Run(ctx, scriptdraft.Request{
			Source: t.source, Name: t.script.Name, Script: t.script, Identity: t.as, AllowWrites: writes,
			Handler: &scriptdialect.Handler{Name: name, Args: args, Returned: func(v starlark.Value) error {
				returned = v
				return nil
			}},
		})
		if err != nil {
			return nil, fmt.Errorf("trying the form: %w", err)
		}
		ran = out
		if out.Err != nil {
			return nil, out.Err
		}
		return returned, nil
	}
	resp, err := t.Runner.ServePreview(ctx, eprun.Preview{
		ID: t.id, Script: t.script, Version: t.script.Version, Source: t.source, Exec: exec, AtOnce: true,
	}, eprun.Request{
		Method: method, Path: eprun.PreviewPrefix + t.id, Header: http.Header{"Content-Type": {"application/json"}}, Body: body,
		Caller: &eprun.Caller{UserID: t.as.UserID, Email: t.as.Email, AuthType: t.as.AuthType},
	})
	return resp, ran, err
}

// answered is the JSON the form runner answers.
type answered struct {
	Spec         epform.Spec       `json:"spec"`
	FormToken    string            `json:"form_token"`
	Errors       map[string]string `json:"errors"`
	Confirmation string            `json:"confirmation"`
	Redirect     string            `json:"redirect"`
	Error        string            `json:"error"`
}

// opened is the form as it is opened.
type opened struct {
	spec  epform.Spec
	token string
	// ran is what the code did, nil when it did not run or answered no form.
	ran *scriptdraft.Outcome
}

func (t *attempt) spec(ctx context.Context) (opened, error) {
	resp, ran, err := t.serve(ctx, http.MethodGet, nil, false)
	if err != nil {
		if ran != nil && !ran.Failed() {
			ran = nil // the code ran and what it answered is no form
		}
		return opened{ran: ran}, err
	}
	var got answered
	if err := json.Unmarshal(resp.Body, &got); err != nil || resp.Status != http.StatusOK {
		return opened{}, errors.New("this form is not available")
	}
	return opened{spec: got.Spec, token: got.FormToken, ran: ran}, nil
}

func (t *attempt) send(ctx context.Context, in tryRequest, token string) (Tried, error) {
	out := Tried{Errors: map[string]string{}}
	values := map[string]any{}
	maps.Copy(values, in.Values)
	values[epform.TokenField] = token
	body, err := json.Marshal(values)
	if err != nil {
		return out, errors.New("the values could not be read")
	}
	resp, ran, err := t.serve(ctx, http.MethodPost, body, in.AllowWrites)
	if err != nil && ran == nil {
		return out, err
	}
	if ran != nil {
		view := draftview.Of(ran)
		out.Run = &view
	}
	var got answered
	if json.Unmarshal(resp.Body, &got) != nil {
		return out, errors.New("the form's answer could not be read")
	}
	err = out.settle(resp.Status, got, ran, err)
	return out, err
}

// settle fills in how the try ended. failed is what stopped the form after its
// code ran.
func (out *Tried) settle(status int, got answered, ran *scriptdraft.Outcome, failed error) error {
	switch {
	case status == http.StatusOK:
		out.Accepted, out.Confirmation, out.Redirect = true, got.Confirmation, got.Redirect
	case len(got.Errors) > 0:
		out.Errors = got.Errors
	case ran == nil:
		return errors.New(got.Error)
	case !ran.Failed() && failed != nil:
		out.Run.Status, out.Run.Error = script.RunStatusFailed, failed.Error()
	}
	return nil
}
