// Package epbinding is an endpoint's binding (#2171): the HTTP route a
// managed script answers at /endpoints/{name}/..., who may call it, and the
// limits each request runs under. It holds the record, its validation, the
// store contract and the matching of a request path against the binding's
// template; the store is internal/endpoint/epstore and the request surface
// internal/endpoint/ephttp.
package epbinding

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/personaname"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptdialect"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Access modes (#2259). An authenticated endpoint answers a platform API key
// or a browser session among its callers; a public one answers anyone with no
// check; a bot_check one answers anyone who passes the bot check it names.
const (
	AuthAuthenticated = "authenticated"
	AuthPublic        = "public"
	AuthBotCheck      = "bot_check"
	// AuthApplication answers only people signed in through the identity
	// provider of the application environment the request runs in, and
	// bearer access tokens that provider issued for one of TokenAudiences
	// (#2878). They are never platform users.
	AuthApplication = "application"
)

// AuthModes is every access mode, in the order they are offered.
var AuthModes = []string{AuthAuthenticated, AuthPublic, AuthBotCheck, AuthApplication}

// Callers an authenticated endpoint names: every authenticated caller, the
// callers whose persona is the named one, or the named API key. The database
// turns the entry of a key that is deleted into CallerDeletedKey (#3421), which
// admits nobody and stays until somebody takes it out.
const (
	CallersAll       = "*"
	CallerPersona    = "persona:"
	CallerAPIKey     = "api_key:"
	CallerDeletedKey = "deleted_key:"
	maxCallers       = 50
	maxCallerLength  = 200
)

// Response modes (#2517). An api endpoint's answer is held to the sandbox
// policy wherever it is served; a page endpoint's is served as a working
// browser page on its application's own origin.
const (
	ResponseAPI  = "api"
	ResponsePage = "page"
)

// ResponseModes is every response mode.
var ResponseModes = []string{ResponseAPI, ResponsePage}

// PathPrefix is where every endpoint is served: /endpoints/{name}/...
const PathPrefix = "/endpoints/"

// EnvironmentPrefix is where an application endpoint answers in an
// environment other than its application's last (#2696):
// /environments/{env}/endpoints/{name}/...
const EnvironmentPrefix = "/environments/"

// pathSep separates a path's segments.
const pathSep = "/"

// Limits a binding is held to, and the values one that names none gets.
const (
	DefaultTimeoutSeconds = 10
	MaxTimeoutSeconds     = 60

	DefaultMaxMemoryBytes int64 = 64 << 20
	MinMaxMemoryBytes     int64 = 1 << 20
	MaxMaxMemoryBytes     int64 = 1 << 30

	DefaultMaxBodyBytes = 1 << 20
	// MaxMaxBodyBytes is a webhook source's largest body too: a form that
	// takes files is sent them in one request, held in memory (#3572).
	MaxMaxBodyBytes = 64 << 20

	DefaultRateLimit       = 600
	DefaultCallerRateLimit = 120
	MaxRateLimit           = 100000

	maxNameLen       = 63
	maxCheckNameLen  = 63
	maxPathSegments  = 8
	maxOrigins       = 20
	maxOriginLen     = 253
	maxSegmentLength = 64
)

// Methods is every HTTP method a binding may answer.
var Methods = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"}

var (
	namePattern    = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	literalSegment = regexp.MustCompile(`^[A-Za-z0-9._~-]+$`)
	paramSegment   = regexp.MustCompile(`^\{([a-z][a-z0-9_]*)\}$`)
)

// Errors a binding is refused or looked up with.
var (
	// ErrNotFound reports a script with no binding, or a name no binding has.
	ErrNotFound = errors.New("this script is not bound to an endpoint")
	// ErrNameTaken reports a name another script's binding already has.
	ErrNameTaken = errors.New("another script's endpoint has this name")
	// ErrNotAllowed reports a caller who may not create or change a binding:
	// an administrator binds any script, and a form's owner binds their own
	// form (#2494). The error wrapping it says which rule refused.
	ErrNotAllowed = errors.New("the endpoint binding was refused")
	// ErrNoSuchCheck reports a binding naming a bot check that does not
	// exist.
	ErrNoSuchCheck = errors.New("no bot check has this name; an administrator configures them under Admin > Settings > Bot protection")
)

// Binding is one script's endpoint.
type Binding struct {
	ID       string `json:"id"`
	ScriptID string `json:"script_id"`
	// Name is the endpoint's segment of /endpoints/{name}, unique across the
	// deployment.
	Name string `json:"name" example:"order-lookup"`
	// Methods are the HTTP methods it answers.
	Methods []string `json:"methods" example:"GET"`
	// Path is the template under /endpoints/{name}: "" for the name alone,
	// "/{id}" for one parameter a request reads as req.params["id"].
	Path string `json:"path" example:"/{id}"`
	// AuthMode is authenticated, public or bot_check.
	AuthMode string `json:"auth_mode" example:"authenticated"`
	// Callers is who an authenticated endpoint admits besides the
	// administrator: "*" for every authenticated caller, "persona:<name>" and
	// "api_key:<name>". Empty admits no one but the administrator.
	Callers []string `json:"callers" example:"persona:analyst"`
	// CallerKeyIDs are the ids of the stored keys that Callers names, by name;
	// a key without one is of the configuration file (#3421). The database
	// keeps it as Callers is written.
	CallerKeyIDs map[string]string `json:"-"`
	// BotCheck is the named bot check a bot_check endpoint requires.
	BotCheck string `json:"bot_check,omitempty" example:"default"`
	// TokenAudiences are the audiences an application endpoint accepts a
	// bearer access token for, from its application environment's identity
	// provider (#2878); empty accepts only the signed-in session.
	TokenAudiences []string `json:"token_audiences" example:"partner-portal-api"`
	// CheckedMethods are the methods a bot_check endpoint checks, empty for
	// every method it answers; HEAD is checked where GET is.
	CheckedMethods []string `json:"checked_methods"`
	// TimeoutSeconds, MaxMemoryBytes and MaxBodyBytes bound one request.
	TimeoutSeconds int   `json:"timeout_seconds"`
	MaxMemoryBytes int64 `json:"max_memory_bytes"`
	MaxBodyBytes   int   `json:"max_body_bytes"`
	// AllowedOrigins are the browser origins a cross-origin request may come
	// from; empty answers no preflight.
	AllowedOrigins []string `json:"allowed_origins"`
	// ResponseMode is api, or page for an endpoint that serves a browser page
	// on its application's own origin (#2517).
	ResponseMode string `json:"response_mode" example:"api"`
	// PageCDNs are the https origins a page may load scripts, styles, images
	// and fonts from besides its own.
	PageCDNs []string `json:"page_cdns"`
	// PageFrameOrigins, PageConnectOrigins and PageFormOrigins are the https
	// origins a page may frame, call from its scripts and post its forms to,
	// besides its own (#2554).
	PageFrameOrigins   []string `json:"page_frame_origins"`
	PageConnectOrigins []string `json:"page_connect_origins"`
	PageFormOrigins    []string `json:"page_form_origins"`
	// RateLimit is the endpoint's requests per minute on each replica, and
	// CallerRateLimit one signed-in caller's.
	RateLimit       int `json:"rate_limit"`
	CallerRateLimit int `json:"caller_rate_limit"`
	// IPRateLimit is one client address's requests per minute on each
	// replica, 0 for no such limit (#2556).
	IPRateLimit int       `json:"ip_rate_limit"`
	Enabled     bool      `json:"enabled"`
	CreatedBy   string    `json:"created_by,omitempty"`
	UpdatedBy   string    `json:"updated_by,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// URLPath is the path a request reaches the endpoint at, with the template's
// parameters in braces.
func (b Binding) URLPath() string { return PathPrefix + b.Name + b.Path }

// Answers reports whether the binding answers method. HEAD is answered
// wherever GET is.
func (b Binding) Answers(method string) bool {
	return slices.Contains(b.Methods, method) || (method == "HEAD" && slices.Contains(b.Methods, "GET"))
}

// Checks reports whether a request with method must pass the binding's bot
// check.
func (b Binding) Checks(method string) bool {
	if b.AuthMode != AuthBotCheck {
		return false
	}
	if len(b.CheckedMethods) == 0 {
		return true
	}
	if method == "HEAD" {
		method = "GET"
	}
	return slices.Contains(b.CheckedMethods, method)
}

// Caller is who sent a request to an authenticated endpoint, as the binding's
// callers list is matched against it.
type Caller struct {
	// Admin is whether the caller is the platform's administrator, whom every
	// authenticated endpoint admits whatever its callers say: an
	// administrator is unrestricted on every surface.
	Admin bool
	// Persona is the persona the caller's roles resolve to, empty when none.
	Persona string
	// APIKey is the name of the API key the request carried, empty for a
	// browser session.
	APIKey string
	// APIKeyID is that key's id, empty for a key of the configuration file.
	APIKeyID string
}

// Admits reports whether an authenticated endpoint admits c: the
// administrator always, anyone else when the callers list names them.
func (b Binding) Admits(c Caller) bool {
	if c.Admin {
		return true
	}
	for _, entry := range b.Callers {
		switch {
		case entry == CallersAll:
			return true
		case strings.HasPrefix(entry, CallerPersona) && personaname.Holds(c.Persona, strings.TrimPrefix(entry, CallerPersona)):
			return true
		case c.APIKey != "" && entry == CallerAPIKey+c.APIKey && b.CallerKeyIDs[c.APIKey] == c.APIKeyID:
			return true
		}
	}
	return false
}

// Request is a binding set on a script. A nil field keeps what the binding
// had, or takes the default on a new one.
type Request struct {
	Name     string
	Methods  []string
	Path     *string
	AuthMode string
	// Callers, BotCheck and CheckedMethods are nil or empty to keep what the
	// binding had; a change of mode clears what the old mode named.
	Callers         []string
	BotCheck        string
	CheckedMethods  []string
	TokenAudiences  []string
	TimeoutSeconds  int
	MaxMemoryBytes  int64
	MaxBodyBytes    int
	AllowedOrigins  []string
	RateLimit       int
	CallerRateLimit int
	Enabled         *bool
	// ResponseMode is empty to keep what the binding had; PageCDNs and the
	// other page lists nil to keep them.
	ResponseMode       string
	PageCDNs           []string
	PageFrameOrigins   []string
	PageConnectOrigins []string
	PageFormOrigins    []string
	// IPRateLimit is nil to keep what the binding had, 0 for no limit.
	IPRateLimit *int
	Actor       string
}

// Build is the binding req sets on sc over prev, which is nil for a script
// not bound yet. It refuses a library, which nothing calls, and everything
// Validate refuses.
func Build(sc *script.Script, prev *Binding, req Request, now time.Time) (*Binding, error) {
	if sc.Library {
		return nil, errors.New("a library is loaded by other scripts and is never called, so it cannot be bound to an endpoint")
	}
	b := Binding{
		ScriptID: sc.ID, Methods: []string{"GET"}, TimeoutSeconds: DefaultTimeoutSeconds,
		MaxMemoryBytes: DefaultMaxMemoryBytes, MaxBodyBytes: DefaultMaxBodyBytes, AllowedOrigins: []string{},
		Callers: []string{}, CheckedMethods: []string{}, ResponseMode: ResponseAPI, PageCDNs: []string{},
		PageFrameOrigins: []string{}, PageConnectOrigins: []string{}, PageFormOrigins: []string{},
		RateLimit: DefaultRateLimit, CallerRateLimit: DefaultCallerRateLimit, Enabled: true,
		CreatedBy: req.Actor, CreatedAt: now,
	}
	if prev != nil {
		b = *prev
	}
	b.UpdatedBy, b.UpdatedAt = req.Actor, now
	apply(&b, req)
	if err := b.Validate(); err != nil {
		return nil, err
	}
	return &b, nil
}

// apply sets on b what req names.
func apply(b *Binding, req Request) {
	setString(&b.Name, strings.TrimSpace(req.Name))
	if req.AuthMode != "" && req.AuthMode != b.AuthMode {
		b.AuthMode, b.Callers, b.BotCheck, b.CheckedMethods, b.TokenAudiences = req.AuthMode, []string{}, "", []string{}, []string{}
	}
	if req.TokenAudiences != nil {
		b.TokenAudiences = normalizeAudiences(req.TokenAudiences)
	}
	if req.Callers != nil {
		b.Callers = normalizeCallers(req.Callers)
	}
	setString(&b.BotCheck, strings.TrimSpace(req.BotCheck))
	if req.CheckedMethods != nil {
		b.CheckedMethods = normalizeMethods(req.CheckedMethods)
	}
	if req.Methods != nil {
		b.Methods = normalizeMethods(req.Methods)
	}
	if req.Path != nil {
		b.Path = strings.TrimSuffix(strings.TrimSpace(*req.Path), pathSep)
	}
	if req.AllowedOrigins != nil {
		b.AllowedOrigins = req.AllowedOrigins
	}
	setString(&b.ResponseMode, strings.TrimSpace(req.ResponseMode))
	if req.PageCDNs != nil {
		b.PageCDNs = req.PageCDNs
	}
	applyPageOrigins(b, req)
	setBool(&b.Enabled, req.Enabled)
	setInt(&b.TimeoutSeconds, req.TimeoutSeconds)
	setInt(&b.MaxBodyBytes, req.MaxBodyBytes)
	setInt(&b.RateLimit, req.RateLimit)
	setInt(&b.CallerRateLimit, req.CallerRateLimit)
	if req.CallerRateLimit == 0 {
		// Nobody chose it: it never stands in the way of a lower limit for all.
		b.CallerRateLimit = min(b.CallerRateLimit, max(b.RateLimit, 1))
	}
	if req.IPRateLimit != nil {
		b.IPRateLimit = *req.IPRateLimit
	}
	if req.MaxMemoryBytes != 0 {
		b.MaxMemoryBytes = req.MaxMemoryBytes
	}
}

func setString(dst *string, v string) {
	if v != "" {
		*dst = v
	}
}

func setBool(dst, v *bool) {
	if v != nil {
		*dst = *v
	}
}

func setInt(dst *int, v int) {
	if v != 0 {
		*dst = v
	}
}

// normalizeCallers trims and de-duplicates callers, in order.
func normalizeCallers(in []string) []string {
	out := make([]string, 0, len(in))
	for _, c := range in {
		c = strings.TrimSpace(c)
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

// normalizeMethods upper-cases and de-duplicates methods, in order.
func normalizeMethods(in []string) []string {
	out := make([]string, 0, len(in))
	for _, m := range in {
		m = strings.ToUpper(strings.TrimSpace(m))
		if !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	return out
}

// Validate reports the first thing wrong with the binding.
func (b Binding) Validate() error {
	for _, check := range []func() error{b.validateName, b.validateMethods, b.validatePath, b.validateAuth, b.validateLimits, b.validateOrigins, b.validatePage} {
		if err := check(); err != nil {
			return err
		}
	}
	return nil
}

// ValidName reports whether an endpoint can have the name.
func ValidName(name string) bool { return len(name) <= maxNameLen && namePattern.MatchString(name) }

func (b Binding) validateName() error {
	if b.Name == "" {
		return errors.New("an endpoint needs a name: the segment of /endpoints/{name} it answers at")
	}
	if !ValidName(b.Name) {
		return fmt.Errorf("endpoint name %q must be at most %d lowercase letters, digits, hyphens and underscores, "+
			"starting with a letter or digit", b.Name, maxNameLen)
	}
	return nil
}

func (b Binding) validateMethods() error {
	if len(b.Methods) == 0 {
		return errors.New("an endpoint answers at least one method")
	}
	for _, m := range b.Methods {
		if !slices.Contains(Methods, m) {
			return fmt.Errorf("method %q is not one an endpoint answers (%s)", m, strings.Join(Methods, ", "))
		}
	}
	return nil
}

func (b Binding) validatePath() error {
	if b.Path == "" {
		return nil
	}
	if !strings.HasPrefix(b.Path, pathSep) {
		return fmt.Errorf("path %q must start with /", b.Path)
	}
	segs := strings.Split(b.Path[1:], pathSep)
	if len(segs) > maxPathSegments {
		return fmt.Errorf("path %q has more than %d segments", b.Path, maxPathSegments)
	}
	if err := validateCatchAll(b.Path, segs); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, seg := range segs {
		if len(seg) > maxSegmentLength {
			return fmt.Errorf("path segment %q is longer than %d characters", seg, maxSegmentLength)
		}
		m := paramSegment.FindStringSubmatch(seg)
		if m == nil {
			m = catchAllSegment.FindStringSubmatch(seg)
		}
		if m != nil {
			if seen[m[1]] {
				return fmt.Errorf("path %q names the parameter %q twice", b.Path, m[1])
			}
			seen[m[1]] = true
			continue
		}
		if !literalSegment.MatchString(seg) {
			return fmt.Errorf("path segment %q must be letters, digits and ._~-, a whole {parameter}, or a last {name...} catching the rest", seg)
		}
	}
	return nil
}

func (b Binding) validateAuth() error {
	modes := strings.Join(AuthModes, ", ")
	switch {
	case b.AuthMode == "":
		return fmt.Errorf("an endpoint needs an auth mode: %s", modes)
	case !slices.Contains(AuthModes, b.AuthMode):
		return fmt.Errorf("auth mode %q is not one of %s", b.AuthMode, modes)
	case len(b.Callers) > 0 && b.AuthMode != AuthAuthenticated:
		return fmt.Errorf("callers name who an %s endpoint admits; a %s endpoint names none", AuthAuthenticated, b.AuthMode)
	case (b.BotCheck != "" || len(b.CheckedMethods) > 0) && b.AuthMode != AuthBotCheck:
		return fmt.Errorf("bot_check and checked_methods belong to a %s endpoint; a %s endpoint names neither", AuthBotCheck, b.AuthMode)
	case len(b.TokenAudiences) > 0 && b.AuthMode != AuthApplication:
		return fmt.Errorf("token_audiences belong to an %s endpoint; a %s endpoint names none", AuthApplication, b.AuthMode)
	case len(b.TokenAudiences) > maxCallers:
		return fmt.Errorf("an endpoint names at most %d token audiences", maxCallers)
	case b.AuthMode == AuthAuthenticated:
		return b.validateCallers()
	case b.AuthMode == AuthBotCheck:
		return b.validateBotCheck()
	}
	return nil
}

func (b Binding) validateCallers() error {
	if len(b.Callers) > maxCallers {
		return fmt.Errorf("an endpoint names at most %d callers", maxCallers)
	}
	for _, c := range b.Callers {
		if c == CallersAll {
			if len(b.Callers) > 1 {
				return errors.New(`callers "*" admits every authenticated caller, so it is named alone`)
			}
			continue
		}
		name, ok := strings.CutPrefix(c, CallerPersona)
		for _, kind := range []string{CallerAPIKey, CallerDeletedKey} {
			if !ok {
				name, ok = strings.CutPrefix(c, kind)
			}
		}
		if !ok || name == "" || len(c) > maxCallerLength || strings.ContainsAny(name, " \t\n") {
			return fmt.Errorf(`caller %q must be "*", "persona:<name>" or "api_key:<name>"`, c)
		}
	}
	return nil
}

func (b Binding) validateBotCheck() error {
	if b.BotCheck == "" {
		return errors.New("a bot_check endpoint names the bot check it requires, one an administrator " +
			"configured under Admin > Settings > Bot protection")
	}
	if len(b.BotCheck) > maxCheckNameLen {
		return fmt.Errorf("bot check name %q is longer than %d characters", b.BotCheck, maxCheckNameLen)
	}
	for _, m := range b.CheckedMethods {
		if !b.Answers(m) {
			return fmt.Errorf("checked method %q is not one the endpoint answers (%s)", m, strings.Join(b.Methods, ", "))
		}
	}
	return nil
}

func (b Binding) validateLimits() error {
	switch {
	case outside(int64(b.TimeoutSeconds), 1, MaxTimeoutSeconds):
		return fmt.Errorf("timeout_seconds must be from 1 to %d", MaxTimeoutSeconds)
	case outside(b.MaxMemoryBytes, MinMaxMemoryBytes, MaxMaxMemoryBytes):
		return fmt.Errorf("max_memory_bytes must be from %d to %d", MinMaxMemoryBytes, MaxMaxMemoryBytes)
	case outside(int64(b.MaxBodyBytes), 1, MaxMaxBodyBytes):
		return fmt.Errorf("max_body_bytes must be from 1 to %d", MaxMaxBodyBytes)
	case outside(int64(b.RateLimit), 1, MaxRateLimit):
		return fmt.Errorf("rate_limit must be from 1 to %d requests a minute", MaxRateLimit)
	case outside(int64(b.CallerRateLimit), 1, int64(b.RateLimit)):
		return fmt.Errorf("caller_rate_limit must be from 1 to the endpoint's rate_limit (%d)", b.RateLimit)
	case outside(int64(b.IPRateLimit), 0, int64(b.RateLimit)):
		return fmt.Errorf("ip_rate_limit must be from 0 (no limit) to the endpoint's rate_limit (%d)", b.RateLimit)
	}
	return nil
}

// outside reports whether v is not from lo to hi.
func outside(v, lo, hi int64) bool { return v < lo || v > hi }

func (b Binding) validateOrigins() error {
	if len(b.AllowedOrigins) > maxOrigins {
		return fmt.Errorf("an endpoint lists at most %d allowed origins", maxOrigins)
	}
	for _, o := range b.AllowedOrigins {
		if err := validateOrigin(o); err != nil {
			return err
		}
	}
	return nil
}

// opaqueOrigin is the Origin a sandboxed frame sends, a portal asset's
// among them.
const opaqueOrigin = "null"

// errOpaqueOrigin refuses "null" as an allowed origin (#3027): every sandboxed
// frame anywhere sends it, so allowing it would let any page call the
// endpoint. A portal asset reaches an endpoint another way, and the refusal
// says which.
var errOpaqueOrigin = errors.New(`allowed origin "null" is refused: every sandboxed frame on any site sends it, ` +
	"so it would let any page call the endpoint. A portal asset (HTML or JSX) calls an endpoint by declaring " +
	"mcp:endpoint:<name> in its references and fetching that address, which needs no allowed origin; " +
	"fetch the knowledge page platform-asset-references-and-the-refresh-loop for how")

// validateOrigin accepts a browser origin: scheme, host and an optional port,
// nothing else.
func validateOrigin(o string) error {
	if strings.EqualFold(strings.TrimSpace(o), opaqueOrigin) {
		return errOpaqueOrigin
	}
	u, err := url.Parse(o)
	if err != nil || len(o) > maxOriginLen || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" ||
		u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return fmt.Errorf("allowed origin %q must be a scheme and host such as https://forms.example.com", o)
	}
	return nil
}

// Callable refuses a source an endpoint cannot call: one that defines
// neither a top-level handle(req) taking one parameter nor a form's
// form_spec(req) and form_submit(req, values) (#2176). It is asked when a
// script is bound and when a bound script is saved
// (internal/platform/scriptsave).
func Callable(source string) error {
	file, err := scriptdialect.Options.Parse("script", source, 0)
	if err != nil {
		return fmt.Errorf("the source does not parse: %w", err)
	}
	if scriptdialect.HandlerOf(file) == nil && !epform.Defines(file) {
		return fmt.Errorf("an endpoint calls %s(req) with each request, or %s(req) and %s(req, values) on a form, "+
			"and the source defines no %s(req) taking one parameter, nor both form handlers",
			scriptdialect.HandlerName, epform.SpecName, epform.SubmitName, scriptdialect.HandlerName)
	}
	return nil
}

// normalizeAudiences trims and drops blank or repeated audiences.
func normalizeAudiences(list []string) []string {
	out := []string{}
	for _, a := range list {
		if a = strings.TrimSpace(a); a != "" && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}
