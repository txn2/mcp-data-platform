// Package approval is the Approvals queue (#2437): a request for a decision,
// made by the person who needs it and decided by an administrator. This
// release carries one subject, a managed script's version, for one purpose:
// serving a form to callers with no session (#2494). A request names the
// version by number and fixes it by the sha256 of its source, so what is
// approved is exactly what the approver was shown, and it says what changed
// since the version last approved for the same purpose.
//
// Administrators decide. An administrator may decide their own request, and
// the record says so; nobody else may decide one, their own included.
package approval

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/waitson"
)

// The subject kinds and purposes a request has.
const (
	SubjectScriptVersion = "script_version"
	SubjectSiteRelease   = "site_release"
	// SubjectSiteEnvironment is one environment of a site, by SiteID and
	// Target (#2604).
	SubjectSiteEnvironment = "site_environment"
	PurposeFormPublic      = "form_public"
	PurposeSitePromote     = "site_promote"
	// PurposeSitePublic makes a site environment that requires approval
	// public; SourceSHA256 is the access it was asked against.
	PurposeSitePublic = "site_public"
	// PurposeSiteRedirect redirects a site environment that requires
	// approval to another website (#2632); Target is the environment and
	// SourceSHA256 the redirect asked for (its target and path rule).
	PurposeSiteRedirect = "site_redirect"
	// SubjectCall is a held tool call (#2437): approved, it is an allowance
	// of calls of one operation, for one person, on one connection, until a
	// deadline.
	SubjectCall = "call"
	// PurposeCallAllowance is a call request's purpose.
	PurposeCallAllowance = "call_allowance"
	// PurposeCallHandler approves a script version to run as a tool-call
	// handler (#2436): a policy, transform or watch runs the highest version
	// approved for it, with the roles of the administrator who approved it.
	PurposeCallHandler = "call_handler"
	// PurposeSiteApplication opens a site environment to everyone its
	// application environment's identity provider signs in (#2878): Target
	// is the environment and SourceSHA256 the provider it was asked against.
	PurposeSiteApplication = "site_application"
	// PurposeSiteFolder changes the folders a site environment serves (#2956):
	// Rendering says which, one to a line, and SourceSHA256 fixes the approval
	// to them.
	PurposeSiteFolder = "site_folder"
	// SubjectApplicationEnvironment is one environment of an application,
	// by ApplicationID and Target (#2878).
	SubjectApplicationEnvironment = "application_environment"
	// PurposeApplicationIdentity names or changes an application
	// environment's identity provider (#2878): SourceSHA256 is the
	// provider's stamp (issuer, client, secret, scopes).
	PurposeApplicationIdentity = "application_identity"
	// SubjectApplication is an application, by ApplicationID, and
	// SubjectScript a script, by ScriptID (#2875).
	SubjectApplication = "application"
	SubjectScript      = "script"
	// PurposeApplicationRename and PurposeScriptRename rename an
	// application or a script an agent asked to rename (#2875): Target is
	// the name asked for and SourceSHA256 the rename's stamp (RenameStamp).
	PurposeApplicationRename = "application_rename"
	PurposeScriptRename      = "script_rename"
	// PurposeApplicationRelease moves a release into an application
	// environment only people release into, as an agent asked (#2968):
	// Target is the environment, Rendering what the person is asked and
	// SourceSHA256 the move's stamp, so the approval covers that one move.
	PurposeApplicationRelease = "application_release"
)

// The kinds a list filters requests by.
const (
	KindCall           = "call"
	KindHandlerVersion = "handler_version"
	KindForm           = "form"
	KindSite           = "site"
	KindApplication    = "application"
	KindPlan           = "plan"
)

// Kinds is every kind a list filters by. The portal's Type filter offers each
// (TestEveryKindIsAChoiceInThePortal).
var Kinds = []string{KindApplication, KindCall, KindFile, KindForm, KindHandlerVersion, KindPlan, KindSite}

// kindOf is the kind a request is listed under. A purpose with no kind of
// its own is listed as itself, never as another kind (#2876): every purpose
// not named here used to be listed, and emailed, as a site's.
func kindOf(subject, purpose string) string {
	switch {
	case subject == SubjectCall:
		return KindCall
	case subject == SubjectPlan:
		return KindPlan
	case subject == SubjectFile:
		return KindFile
	case purpose == PurposeCallHandler:
		return KindHandlerVersion
	case purpose == PurposeFormPublic:
		return KindForm
	case purpose == PurposeSitePromote, purpose == PurposeSitePublic, purpose == PurposeSiteRedirect, purpose == PurposeSiteApplication, purpose == PurposeSiteFolder:
		return KindSite
	case purpose == PurposeApplicationIdentity, purpose == PurposeApplicationRename, purpose == PurposeScriptRename, purpose == PurposeApplicationRelease:
		return KindApplication
	}
	return purpose
}

// The statuses a request moves through. A request is decided once.
const (
	StatusPending   = "pending"
	StatusApproved  = "approved"
	StatusDenied    = "denied"
	StatusWithdrawn = "withdrawn"
	// StatusExpired is a request nobody decided by its ExpiresAt (#2438).
	StatusExpired = "expired"
)

// Said is a status in the words a person reads (#2907): a decision reads
// Approved or Declined, as an access request's does. The stored value is
// unchanged.
func Said(status string) string {
	if status == StatusDenied {
		return "declined"
	}
	return status
}

// The decisions an administrator makes, and the one the requester of a plan
// or a file version makes on their own request (#2438).
const (
	DecisionApprove  = "approve"
	DecisionDeny     = "deny"
	DecisionWithdraw = "withdraw"
)

// MaxReason bounds the reason a requester gives and the comment a decision
// carries, in characters.
const MaxReason = 2000

// maxDiff bounds the source diff a request carries.
const maxDiff = 64 << 10

// Errors a caller reads by identity.
var (
	ErrNotFound   = errors.New("approval: no such request")
	ErrNotAllowed = errors.New("approval: not allowed")
	ErrDecided    = errors.New("approval: the request was already decided")
	ErrPending    = errors.New("approval: a request for this version is already waiting")
)

// RefusedError is a request refused for a reason the caller can act on.
type RefusedError struct{ Msg string }

func (e *RefusedError) Error() string { return e.Msg }

func refused(format string, args ...any) error {
	return &RefusedError{Msg: fmt.Sprintf(format, args...)}
}

// Changes is what changed since the version last approved for the same
// purpose: none approved before is a first request.
type Changes struct {
	// ApprovedVersion is the version approved before, 0 for none.
	ApprovedVersion int `json:"approved_version"`
	// Diff is the unified diff of the source from that version, empty for a
	// first request; Truncated says it was cut at the bound.
	Diff      string `json:"diff,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	// Added and Removed count the diff's changed lines.
	Added   int `json:"added"`
	Removed int `json:"removed"`
}

// Request is one request for a decision.
type Request struct {
	ID               string  `json:"id" example:"apr_0f3c9d2e"`
	SubjectKind      string  `json:"subject_kind" example:"script_version"`
	Purpose          string  `json:"purpose" example:"form_public"`
	ScriptID         string  `json:"script_id"`
	ScriptName       string  `json:"script_name,omitempty" example:"order-intake"`
	Version          int     `json:"version" example:"2"`
	SourceSHA256     string  `json:"source_sha256"`
	RequesterEmail   string  `json:"requester_email" example:"jane@example.com"`
	RequesterPersona string  `json:"requester_persona,omitempty"`
	Reason           string  `json:"reason,omitempty"`
	Changes          Changes `json:"changes"`
	// SiteReleaseID and Target name a site release a promotion waits on and
	// the environment it would serve (#2518); SourceSHA256 is then the
	// release's manifest digest and Version its number.
	SiteReleaseID string `json:"site_release_id,omitempty"`
	Target        string `json:"target,omitempty" example:"prod"`
	// SiteID is the site an environment request is about (#2604).
	SiteID string `json:"site_id,omitempty"`
	// SiteName is the site the release or environment belongs to.
	SiteName string `json:"site_name,omitempty" example:"marketing"`
	// ApplicationID and ApplicationName are the application an
	// application_environment request is about (#2878).
	ApplicationID   string     `json:"application_id,omitempty"`
	ApplicationName string     `json:"application_name,omitempty" example:"partner-portal"`
	Status          string     `json:"status" example:"pending"`
	DecidedBy       string     `json:"decided_by,omitempty"`
	DecidedAt       *time.Time `json:"decided_at,omitempty"`
	DecisionComment string     `json:"decision_comment,omitempty"`
	SelfApproved    bool       `json:"self_approved"`
	// ByAgent is whether an assistant made the request (#3331).
	ByAgent   bool      `json:"by_agent,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	// Kind is what the request is about: call, handler_version, form, site,
	// application, plan or file.
	Kind string `json:"kind"`
	// WaitsOn is who the request waits on and URL where a person opens it, in
	// what an agent is answered (#3710). They are worked out when it is read,
	// and are not part of the record.
	WaitsOn *waitson.On `json:"waits_on,omitempty"`
	URL     string      `json:"url,omitempty" example:"https://platform.example.com/portal/approvals/apr_0f3c9d2e"`
	// Owner is who owns what the request is about, empty for a call. The
	// request is about it, not theirs, and it is not part of the record.
	Owner string `json:"-"`
	// DecidedRoles are the roles of the administrator who approved a
	// handler version, which the handler runs with. They are never shown.
	DecidedRoles []string `json:"-"`
	CallSubject
	PlanSubject
	FileSubject
}

// SayWaits is who r waits on and where it opens, as the agent of the person with
// the address reads it, "" when neither is known.
func (r *Request) SayWaits(email string) string { return waitson.Say(r.WaitsOn, email, r.URL) }

// CallSubject is a call request's subject (#2437): the call as the caller
// sent it, frozen when filed, what the platform made of it, the handlers
// that held it, who may decide it, and the allowance.
type CallSubject struct {
	CallTool       string         `json:"tool,omitempty" example:"api_invoke_endpoint"`
	CallConnection string         `json:"connection,omitempty" example:"billing-api"`
	CallOperation  string         `json:"operation,omitempty" example:"addSubscribers"`
	CallArguments  map[string]any `json:"arguments,omitempty"`
	// Rendering is the platform's own reading of the call, which the
	// approver reads, never only a summary someone wrote.
	Rendering string `json:"rendering,omitempty"`
	// Handlers are the policies that held the call, with what each said.
	Handlers []HandlerAsk `json:"handlers,omitempty"`
	// Approvers are the people or personas the policies named; empty is an
	// administrator.
	Approvers     []string   `json:"approvers,omitempty"`
	CallsAsked    int        `json:"calls_asked,omitempty"`
	CallsApproved int        `json:"calls_approved,omitempty"`
	CallsUsed     int        `json:"calls_used,omitempty"`
	Until         *time.Time `json:"until,omitempty"`
}

// HandlerAsk is one policy that held a call, and what it said.
type HandlerAsk struct {
	ID      string `json:"id"`
	Script  string `json:"script"`
	Summary string `json:"summary,omitempty"`
}

// Store keeps requests.
type Store interface {
	Insert(ctx context.Context, r *Request) error
	Get(ctx context.Context, id string) (*Request, error)
	List(ctx context.Context, f Filter) ([]Request, error)
	// Count is how many requests f finds, its Limit and Offset aside.
	Count(ctx context.Context, f Filter) (int, error)
	// Decide records a pending request's decision, refusing one that is not
	// pending with ErrDecided.
	Decide(ctx context.Context, id string, d Decision) (*Request, error)
	// LatestApproved is the highest version approved for a script and
	// purpose, ErrNotFound for none.
	LatestApproved(ctx context.Context, scriptID, purpose string) (*Request, error)
	// Unapproved is the code in version of a script, or since the version
	// approved for handlers last, that somebody other than besides wrote and
	// no approval covers.
	Unapproved(ctx context.Context, scriptID string, version int, besides string) ([]Lines, error)
	// ReleaseApproved reports whether a site release is approved for a
	// target at the digest.
	ReleaseApproved(ctx context.Context, releaseID, target, digest string) (bool, error)
	// EnvironmentApproved reports whether making a site environment public
	// is approved for the access stamp.
	EnvironmentApproved(ctx context.Context, siteID, target, stamp string) (bool, error)
}

// NewID is a request id.
func NewID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "apr_" + hex.EncodeToString(b[:])
}

// SourceHash is the sha256 a version's source is fixed by.
func SourceHash(source string) string {
	sum := sha256.Sum256([]byte(source))
	return hex.EncodeToString(sum[:])
}

// limitReason trims and bounds a reason or comment.
func limitReason(s string) (string, error) {
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n > MaxReason {
		return "", refused("%s characters is too long: write at most %s", grouped(n), grouped(MaxReason))
	}
	return s, nil
}
