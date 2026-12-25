package botcheckapi

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/botcheck"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

// tryPath tries a check that may not be saved yet. It is beside the settings
// because a check could be named "try".
const tryPath = "/api/v1/admin/settings/bot-checks/try"

const (
	auditTool = "bot_check_test"
	// madeUp stands in for the token of a browser that has not answered: the
	// provider still says whether it knows the secret key.
	madeUp = "bot-check-test"
	// maxSecret is the longest secret key a provider has given out, with room.
	maxSecret = 500
	maxToken  = 8 << 10
)

// Trier makes a trial challenge and asks a provider. *botcheck.Checker makes
// the one, *botcheck.Verifier asks the other.
type Trier struct {
	Trial func(difficulty int) (botcheck.Challenge, error)
	Try   func(ctx context.Context, provider, secret, token string) (botcheck.Tried, error)
}

// TryInput is the bot check to try, saved or not.
type TryInput struct {
	Provider string `json:"provider" enums:"pow,turnstile,hcaptcha" example:"turnstile"`
	// Difficulty is what the proof of work asks for; 0 is the default.
	Difficulty int `json:"difficulty" example:"16"`
	// SecretName is a stored secret holding the provider's secret key, and
	// Secret a key that is not stored yet, which is used once and not kept.
	SecretName string `json:"secret_name" example:"newsletter-key"`
	Secret     string `json:"secret"`
	// Token is what the provider's box gave the administrator's browser for
	// the site key. Without it only the secret key is checked.
	Token string `json:"token"`
}

// TryResult is what came of it.
type TryResult struct {
	Provider string `json:"provider" example:"turnstile"`
	// Challenge is the proof of work for the browser to solve. No endpoint
	// takes the answer.
	Challenge *botcheck.Challenge `json:"challenge,omitempty"`
	// SecretWorks is whether the provider knows the secret key, and
	// SiteKeyWorks whether it takes the token of the site key under it. The
	// latter is absent when no token was sent.
	SecretWorks  *bool `json:"secret_works,omitempty"`
	SiteKeyWorks *bool `json:"site_key_works,omitempty"`
	// Says is what the try shows, and what it does not.
	Says string `json:"says" example:"The provider knows the secret key. The site key was not tried: a provider checks it only when a visitor's browser shows its box."`
	// Answered are the provider's reasons in its own words.
	Answered []string `json:"answered" example:"invalid-input-secret"`
}

// What a try shows. A provider is asked with its secret key and a token of its
// box; it says nothing of a site key without one.
const (
	saysTrial      = "Your browser solves the same puzzle that a visitor's does. This shows how long it takes here; a slow phone takes longer."
	saysNoSecret   = "The provider does not know this secret key."
	saysSecretOnly = "The provider knows the secret key. The site key was not tried: a provider checks it only when a visitor's browser shows its box."
	saysBoth       = "The provider knows the secret key, and the site key belongs to it."
	saysNoToken    = "The provider knows the secret key, but did not take what its box answered. The site key may belong to another secret key, or the answer was too old."
)

// says is what the provider's answer shows; token reports whether one of the
// box was sent.
func says(got botcheck.Tried, token bool) string {
	switch {
	case !got.Secret:
		return saysNoSecret
	case !token:
		return saysSecretOnly
	case got.Token:
		return saysBoth
	default:
		return saysNoToken
	}
}

// try handles POST /api/v1/admin/settings/bot-checks/try.
//
// @Summary      Try a bot check
// @Description  Tries a bot check before it is saved (#3521). For the proof of work the answer is a challenge at the difficulty, which the administrator's browser solves to time it; no endpoint takes the answer. For Turnstile and hCaptcha the provider is asked whether it knows the secret key, stored or typed, and, with the token its box gave the browser, whether the site key belongs to it. Without that token the site key is not tried, since neither provider says anything of it: says tells what the try shows and what it does not. answered holds the provider's reasons. Nothing is saved, and the try is in the audit log without the key.
// @Tags         Settings
// @Accept       json
// @Produce      json
// @Param        body  body  botcheckapi.TryInput  true  "The bot check"
// @Success      200  {object}  botcheckapi.TryResult
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/bot-checks/try [post]
func (h *handler) try(w http.ResponseWriter, r *http.Request) {
	var in TryInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "The request body is not valid JSON.")
		return
	}
	switch in.Provider {
	case botcheck.ProviderPoW:
		h.trial(w, r, in)
	case botcheck.ProviderTurnstile, botcheck.ProviderHCaptcha:
		h.askProvider(w, r, in)
	default:
		httpjson.WriteError(w, http.StatusBadRequest, "Choose a kind: pow, turnstile or hcaptcha.")
	}
}

func (h *handler) trial(w http.ResponseWriter, r *http.Request, in TryInput) {
	if in.Difficulty == 0 {
		in.Difficulty = botcheck.DefaultDifficulty
	}
	c, err := h.cfg.Trier.Trial(in.Difficulty)
	h.cfg.Trail.Record(r.Context(), h.cfg.Author(r), auditTool, map[string]any{"provider": in.Provider, "difficulty": in.Difficulty}, err)
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, TryResult{Provider: in.Provider, Challenge: &c, Says: saysTrial, Answered: []string{}})
}

// secretOf is the secret key to try, or what to say when there is none.
func (h *handler) secretOf(ctx context.Context, in TryInput) (secret, refusal string) {
	secret = strings.TrimSpace(in.Secret)
	switch {
	case len(secret) > maxSecret || len(in.Token) > maxToken:
		return "", "The secret key or the token is too long to be one."
	case secret != "":
		return secret, ""
	case in.SecretName == "":
		return "", "Type the secret key, or choose the stored secret that holds it."
	}
	stored, err := h.cfg.Secret(ctx, in.SecretName)
	if err != nil {
		return "", err.Error()
	}
	return stored, ""
}

func (h *handler) askProvider(w http.ResponseWriter, r *http.Request, in TryInput) {
	secret, refusal := h.secretOf(r.Context(), in)
	if refusal != "" {
		httpjson.WriteError(w, http.StatusBadRequest, refusal)
		return
	}
	got, err := h.cfg.Trier.Try(r.Context(), in.Provider, secret, cmp.Or(in.Token, madeUp))
	h.cfg.Trail.Record(r.Context(), h.cfg.Author(r), auditTool, map[string]any{
		"provider": in.Provider, "secret_name": in.SecretName, "typed": in.Secret != "", "secret_works": err == nil && got.Secret,
	}, err)
	if err != nil {
		reqlog.Failed(r, "bot checks: asking the provider failed", err)
		httpjson.WriteError(w, http.StatusServiceUnavailable, "The provider could not be asked. Try again.")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, resultOf(in, got))
}

// resultOf is what the provider's answer says of the bot check.
func resultOf(in TryInput, got botcheck.Tried) TryResult {
	out := TryResult{Provider: in.Provider, SecretWorks: &got.Secret, Says: says(got, in.Token != ""), Answered: got.Codes}
	if in.Token != "" {
		out.SiteKeyWorks = &got.Token
	} else {
		// What it says of the made-up token is not about the bot check.
		out.Answered = slices.DeleteFunc(slices.Clone(got.Codes), func(c string) bool { return !strings.HasSuffix(c, "-input-secret") })
	}
	if out.Answered == nil {
		out.Answered = []string{}
	}
	return out
}
