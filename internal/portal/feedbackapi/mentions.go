package feedbackapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/portal/mention"

	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// resolveMentions returns the eligible mentions in a thread event's body.
func (h *Handler) resolveMentions(ctx context.Context, t *threads.Thread, body, author string) []string {
	if h.cfg.Mentions == nil || body == "" {
		return nil
	}
	resolved := h.cfg.Mentions.ResolveMentions(ctx, t.TargetType, t.TargetID(), body, author)
	if t.Visibility == threads.VisibilityShared || h.cfg.ExternalAddress == nil {
		return resolved
	}
	// An internal thread reaches nobody outside the organization (#2227): a
	// person of an external account named in one is not notified, and the
	// name posts as plain text.
	internal := make([]string, 0, len(resolved))
	for _, email := range resolved {
		if !h.cfg.ExternalAddress(ctx, email) {
			internal = append(internal, email)
		}
	}
	return internal
}

// stampMentions records mentions on the event about to be written, so they are
// stored in the same insert as the body that names them rather than by a
// follow-up update that could fail on its own. A metadata document that cannot
// be re-encoded leaves the event unchanged: the comment must still post.
func stampMentions(e threads.ThreadEvent, mentions []string) threads.ThreadEvent {
	merged, err := mention.WithMentions(e.Metadata, mentions)
	if err != nil {
		slog.Warn("mention: stamping event metadata failed; posting without mentions", // #nosec G706 -- structured slog call; error sanitized
			"error", logsan.SanitizeForLog(err.Error()))
		return e
	}
	e.Metadata = merged
	return e
}

// complete adds to a message what its writer sent beside the text: how it is
// read, and its files (#3595). place is the thread's. It writes the refusal
// itself.
func (h *Handler) complete(w http.ResponseWriter, r *http.Request, e *threads.ThreadEvent, place string, with messageExtras) bool {
	switch with.Format {
	case "", threads.FormatMarkdown, threads.FormatPlain:
		e.Format = with.Format
	default:
		httpjson.WriteError(w, http.StatusBadRequest, "format is markdown or plain")
		return false
	}
	got, ok := h.attach(w, r, place, threads.Attaching{Body: e.Body, References: with.Attachments})
	e.Files, e.Body = got.Files, got.Body
	return ok
}

// attach finds the files a message on a page or in a topic gains, the pictures
// in its text among them (#3731). It writes the refusal itself.
func (h *Handler) attach(w http.ResponseWriter, r *http.Request, place string, m threads.Attaching) (threads.Attached, bool) {
	as := threads.Attached{Body: m.Body}
	if len(m.References) == 0 && len(m.Placed()) == 0 {
		return as, true
	}
	if h.cfg.Discussion == nil || place == "" {
		if len(m.References) == 0 {
			return as, true
		}
		httpjson.WriteError(w, http.StatusBadRequest, "files are attached only to a message on a page, an epic or a work item of a project, or in one of its topics")
		return as, false
	}
	got, err := h.cfg.Discussion.Attach(r, place, m)
	if err != nil {
		h.logFailed(r.Context(), "attaching files to a message failed", err)
		failWrite(w, err, "the files could not be attached; try again")
		return as, false
	}
	return got, true
}

// fill adds the files and the reactions of events as the caller reads them.
func (h *Handler) fill(w http.ResponseWriter, r *http.Request, events []threads.ThreadEvent) bool {
	if h.cfg.Discussion == nil {
		return true
	}
	if err := h.cfg.Discussion.Fill(r, events); err != nil {
		h.logFailed(r.Context(), "reading the files of messages failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to list events")
		return false
	}
	return true
}

// logFailed logs a failure that is not a refusal of what was asked for.
func (*Handler) logFailed(ctx context.Context, what string, err error) {
	if _, refused := errors.AsType[*threads.RefusedError](err); refused || errors.Is(err, threads.ErrArchived) {
		return
	}
	slog.ErrorContext(ctx, what, logKeyError, logsan.SanitizeForLog(err.Error()))
}

// standing is what a thread's page, or the project whose topic it is, makes of
// the caller: nothing for a thread about anything else. One that cannot be
// judged is closed to them.
func (h *Handler) standing(ctx context.Context, t *threads.Thread) threads.Standing {
	if t == nil || t.Place() == "" {
		return threads.Standing{}
	}
	if h.cfg.Discussion == nil {
		return threads.Standing{Closed: t.IsTopic()}
	}
	s, err := h.cfg.Discussion.Standing(ctx, t.Place())
	if err != nil {
		h.logFailed(ctx, "judging the reader of a project's page failed", err)
		return threads.Standing{Closed: true}
	}
	return s
}

// namesOf is the names of files, which is all a notice says of them.
func namesOf(files []threads.EventFile) []string {
	names := make([]string, 0, len(files))
	for _, f := range files {
		names = append(names, f.Name)
	}
	return names
}
