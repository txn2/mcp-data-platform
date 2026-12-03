package platformfeedback

import (
	"slices"
	"strings"
)

// The kinds of post.
const (
	// KindBlocked is a post about something the platform could not do: what
	// the agent was trying to do and what stopped it (#2820).
	KindBlocked = "blocked"
	// KindImprovement is a post about something the platform made harder than
	// it had to be: what the agent observed, the change it proposes, and what
	// that change would buy (#2885).
	KindImprovement = "improvement"
)

// The benefit kinds an improvement may name, in the order the list ranks
// them: a task that becomes possible ranks above one that takes fewer steps,
// calls or tokens.
const (
	BenefitPossible    = "possible"
	BenefitFewerSteps  = "fewer_steps"
	BenefitFewerCalls  = "fewer_calls"
	BenefitFewerTokens = "fewer_tokens"
)

// benefitKinds is every benefit kind, highest rank first.
var benefitKinds = []string{BenefitPossible, BenefitFewerSteps, BenefitFewerCalls, BenefitFewerTokens}

// Field limits of an improvement.
const (
	maxObserved = 2000
	maxProposal = 2000
	maxBenefit  = 1000
)

// The improvement's field names.
const (
	fieldObserved    = "observed"
	fieldProposal    = "proposal"
	fieldBenefit     = "benefit"
	fieldBenefitKind = "benefit_kind"
)

// Improvement is what an improvement post carries.
type Improvement struct {
	// Observed is what was slow, repetitive or awkward, as what the agent did.
	Observed string `json:"observed,omitempty"`
	// Proposal is the tool, parameter, action, page or behavior that would
	// remove it.
	Proposal string `json:"proposal,omitempty"`
	// Benefit is what changes: fewer calls or tokens, one step instead of a
	// workaround, a task that becomes possible.
	Benefit string `json:"benefit,omitempty"`
	// BenefitKind is the benefit as one of the ranked kinds, optional.
	BenefitKind string `json:"benefit_kind,omitempty"`
}

func (i Improvement) normalized() Improvement {
	i.Observed, i.Proposal = strings.TrimSpace(i.Observed), strings.TrimSpace(i.Proposal)
	i.Benefit, i.BenefitKind = strings.TrimSpace(i.Benefit), strings.ToLower(strings.TrimSpace(i.BenefitKind))
	return i
}

// checkKind refuses a post missing a field its kind requires, naming the
// first one missing.
func (p Post) checkKind() error {
	switch p.Kind {
	case KindBlocked:
		if p.TryingTo == "" || p.BlockedBy == "" {
			return refused(CodeInvalid, "trying_to and blocked_by are required: what you were trying to do, and what stopped it")
		}
		return nil
	case KindImprovement:
		for _, f := range []struct{ name, value, says string }{
			{fieldObserved, p.Observed, "what was slow, repetitive or awkward, as what you did"},
			{fieldProposal, p.Proposal, "the tool, parameter, action, page or behavior that would remove it"},
			{fieldBenefit, p.Benefit, "what changes: fewer calls or tokens, one step instead of a workaround, a task that becomes possible"},
		} {
			if f.value == "" {
				return refused(CodeInvalid, "%s is required for kind=improvement: %s", f.name, f.says)
			}
		}
		if p.BenefitKind != "" && !slices.Contains(benefitKinds, p.BenefitKind) {
			return refused(CodeInvalid, "%s: one of %s", fieldBenefitKind, strings.Join(benefitKinds, ", "))
		}
		return nil
	default:
		return refused(CodeInvalid, "kind: %s or %s", KindBlocked, KindImprovement)
	}
}

// closedRefusal refuses a post repeating one already shipped or declined,
// with the release or the reason the operator gave.
func closedRefusal(prior closedPost) *RefusedError {
	if prior.status == StatusDone {
		if prior.release != "" {
			return refused(CodeShipped, "this repeats feedback the operator marked shipped in %s (%s); check that release before posting it again", prior.release, prior.id)
		}
		return refused(CodeShipped, "this repeats feedback the operator marked shipped (%s)", prior.id)
	}
	if prior.reason != "" {
		return refused(CodeDeclined, "this repeats feedback the operator declined (%s): %s", prior.id, prior.reason)
	}
	return refused(CodeDeclined, "this repeats feedback the operator declined (%s)", prior.id)
}

// closedPost is a shipped or declined post a new one may repeat.
type closedPost struct {
	id, status, release, reason string
}
