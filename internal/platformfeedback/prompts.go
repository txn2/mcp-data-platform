package platformfeedback

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/feedbackprompt"
)

// promptQueryCorrected is the prompt that points at memory_capture rather
// than platform feedback, which the platform counts leave out.
const promptQueryCorrected = feedbackprompt.LabelQueryCorrected

// The periods prompt counts may cover, in days.
var promptPeriods = []int{7, 30, 90}

// PromptKinds is how many prompts of each kind a persona was shown.
type PromptKinds struct {
	Refusal int `json:"refusal"`
	Missing int `json:"missing"`
	Gate    int `json:"gate"`
	Pattern int `json:"pattern"`
}

// add counts one audit label's prompts under its kind.
func (k *PromptKinds) add(label string, n int) {
	switch {
	case label == feedbackprompt.LabelRefusal:
		k.Refusal += n
	case label == feedbackprompt.LabelMissing:
		k.Missing += n
	case label == feedbackprompt.LabelGate:
		k.Gate += n
	case strings.HasPrefix(label, feedbackprompt.PatternPrefix):
		k.Pattern += n
	}
}

func (k PromptKinds) total() int { return k.Refusal + k.Missing + k.Gate + k.Pattern }

// PersonaPrompts is one persona's prompts to post platform feedback over a
// period, and the posts it made in that period.
type PersonaPrompts struct {
	Persona string      `json:"persona"`
	Prompts PromptKinds `json:"prompts"`
	Shown   int         `json:"shown"`
	Posts   int         `json:"posts"`
}

// PromptsResponse is the prompts and posts of every persona that was shown a
// prompt or posted in the period, most prompted first.
type PromptsResponse struct {
	Days     int              `json:"days"`
	Personas []PersonaPrompts `json:"personas"`
}

// Prompts counts, per persona, the tool results that told an agent to post
// platform feedback over the last days (7, 30 or 90), and the posts it made:
// whether the prompts lead anywhere (#2885).
func (s *Service) Prompts(ctx context.Context, days int) (PromptsResponse, error) {
	if !slices.Contains(promptPeriods, days) {
		return PromptsResponse{}, &InvalidError{Msg: "days: one of 7, 30, 90"}
	}
	since := s.d.Now().Add(-time.Duration(days) * day)
	shown, err := s.store.promptCounts(ctx, since)
	if err != nil {
		return PromptsResponse{}, err
	}
	posts, err := s.store.postCounts(ctx, since)
	if err != nil {
		return PromptsResponse{}, err
	}
	by := map[string]*PersonaPrompts{}
	row := func(persona string) *PersonaPrompts {
		if by[persona] == nil {
			by[persona] = &PersonaPrompts{Persona: persona}
		}
		return by[persona]
	}
	for _, c := range shown {
		row(c.persona).Prompts.add(c.label, c.n)
	}
	for persona, n := range posts {
		row(persona).Posts = n
	}
	out := PromptsResponse{Days: days, Personas: make([]PersonaPrompts, 0, len(by))}
	for _, r := range by {
		r.Shown = r.Prompts.total()
		out.Personas = append(out.Personas, *r)
	}
	slices.SortFunc(out.Personas, func(a, b PersonaPrompts) int {
		return cmp.Or(cmp.Compare(b.Shown, a.Shown), cmp.Compare(b.Posts, a.Posts), strings.Compare(a.Persona, b.Persona))
	})
	return out, nil
}

// KindOf is which of refusal, missing, gate and pattern an audit label is, empty
// for one that did not ask for platform feedback.
func KindOf(label string) string {
	var k PromptKinds
	k.add(label, 1)
	switch {
	case k.Refusal > 0:
		return "refusal"
	case k.Missing > 0:
		return "missing"
	case k.Gate > 0:
		return "gate"
	case k.Pattern > 0:
		return "pattern"
	}
	return ""
}

// promptCount is how many results carried one prompt label for one persona.
type promptCount struct {
	persona, label string
	n              int
}

func (s pgStore) promptCounts(ctx context.Context, since time.Time) ([]promptCount, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT COALESCE(persona, ''), feedback_prompt, COUNT(*)
		  FROM audit_logs
		 WHERE timestamp >= $1 AND feedback_prompt IS NOT NULL AND feedback_prompt <> $2
		 GROUP BY 1, 2`, since, promptQueryCorrected)
	if err != nil {
		return nil, fmt.Errorf("counting platform feedback prompts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []promptCount
	for rows.Next() {
		var c promptCount
		if err := rows.Scan(&c.persona, &c.label, &c.n); err != nil {
			return nil, fmt.Errorf("scanning platform feedback prompts: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err() //nolint:wrapcheck // iteration error of the read above
}

func (s pgStore) postCounts(ctx context.Context, since time.Time) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT persona, COUNT(*) FROM platform_feedback_reports WHERE reported_at >= $1 GROUP BY persona`, since)
	if err != nil {
		return nil, fmt.Errorf("counting platform feedback posts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int{}
	for rows.Next() {
		var (
			persona string
			n       int
		)
		if err := rows.Scan(&persona, &n); err != nil {
			return nil, fmt.Errorf("scanning platform feedback posts: %w", err)
		}
		out[persona] = n
	}
	return out, rows.Err() //nolint:wrapcheck // iteration error of the read above
}
