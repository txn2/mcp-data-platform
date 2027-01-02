// Package notification is the domain of the platform's email notifications:
// the event model, the preference model, the two store contracts that persist
// them, and the enqueue path share and thread-comment triggers call.
//
// It is the vocabulary every other layer of the substrate is written in, and
// depends on none of them:
//
//	pkg/notification/smtp                     admin-configured mail server settings
//	internal/notification/notifyprefs         preference persistence
//	internal/notification/notifyqueue         queue persistence + LISTEN wakeup
//	internal/notification/notifyrender        branded email rendering
//	internal/notification/notifysend          SMTP transport
//	internal/notification/notifyworker        the send worker that drains the queue
//	internal/httpserver/notifyhttp            self-scoped preference REST
//	internal/httpserver/unsubhttp             no-login unsubscribe endpoint
//
// internal/platform/notifydelivery assembles them into one startable handle.
package notification

import (
	"errors"
	"slices"
	"time"
)

// ErrNoWork is returned by QueueStore claim methods when no due row is
// available.
var ErrNoWork = errors.New("notification: no work available")

// Notification categories. Every notification addressed to a person reaches
// their Inbox; the category decides whether, and when, it is also emailed,
// by the person's choice for it (#2906), and names the email's template
// family. A kind is filed under one category (KindCategory).
const (
	// CategoryShare covers something shared with the recipient, or with a
	// persona they are in: an asset, a collection, a prompt, a file, a site.
	CategoryShare = "share"
	// CategoryComment covers feedback: replies, status changes and
	// validation requests on feedback the recipient raised or on what they
	// own, and the acknowledgement of a General feedback post. The settings
	// page calls it Feedback.
	CategoryComment = "comment"
	// CategoryMention covers being named in a comment with an @-mention
	// (#627), apart from CategoryComment so a person who turned feedback
	// email off still hears when someone addresses them by name.
	CategoryMention = "mention"
	// CategoryReviewQueue covers the knowledge review queue waiting past its
	// threshold (#803), sent to the people an administrator names.
	CategoryReviewQueue = "review_queue"
	// CategoryScriptRun covers an automation the recipient owns: a SCHEDULED
	// run that failed (#1286), and a vendor library it loads that is no
	// longer trusted (#2880). The settings page calls it Automations.
	//
	// A run somebody asked for through run_script never comes here: that
	// failure is reported to the caller in the tool's own response, and mailing
	// it as well would notify a person about something they are already
	// reading.
	CategoryScriptRun = "script_run"
	// CategoryConnectionAuth covers a connection whose credential the
	// platform discarded after its upstream refused a refresh (#1694), sent
	// to the person who authorized it and to whoever an administrator named
	// for a connection nobody came back to. The settings page calls it
	// Connections.
	CategoryConnectionAuth = "connection_auth"
	// CategoryChannel covers a document sent to an email channel that lists
	// the recipient's address (#1720). A delivery-list channel's rows ignore
	// preferences (#2743).
	CategoryChannel = "channel"
	// CategoryVerification covers the reminder that an asset's Verified badge
	// expires within a week (#2503), sent to the person who verified it and
	// the asset's owner.
	CategoryVerification = "verification"
	// CategoryApproval covers a decision waiting on the recipient and the
	// answer to one they asked for (#2876): a request for access to an item
	// they own, the answer to theirs, a request for an administrator's
	// approval and its decision, and the approvals queue waiting past its
	// threshold.
	CategoryApproval = "approval"
	// CategoryAlert covers the alerts an administrator sends to people
	// rather than to a channel (#2909): storage, webhook, application
	// database, API change and platform feedback alerts.
	CategoryAlert = "alert"
	// CategoryBudget covers a budget or goal of a project the recipient leads,
	// or of a work item or epic that is theirs, reaching a percentage an
	// administrator chose (#3738). The settings page calls it Budgets and goals.
	CategoryBudget = "budget"
	// CategoryAssigned covers a work item that somebody else made the recipient
	// the assignee of (#3756). The settings page calls it Assigned to you.
	CategoryAssigned = "assigned"
	// CategoryChat covers messages of a chat that the recipient did not read yet
	// (#3602, #3603). The settings page calls it Chats.
	CategoryChat = "chat"
	// CategoryMessage covers a message or a report another person, or their
	// automation, sent the recipient by name (#3044). The settings page calls
	// it Messages.
	CategoryMessage = "message"
	// CategoryAccount covers a change an administrator made to how the
	// recipient signs in (#2883): an address added to their account. It is
	// always emailed, so a change the person did not make reaches them, and
	// has no setting.
	CategoryAccount = "account"
)

// Delivery modes: how a person has a category emailed.
const (
	// ModeOff sends no email; the notification reaches the Inbox only.
	ModeOff = "off"
	// ModeImmediate queues one email per event.
	ModeImmediate = "immediate"
	// ModeDaily batches a user's events into one digest email per day.
	ModeDaily = "daily"
)

// Queue row statuses.
const (
	// StatusPending marks a row waiting to be claimed.
	StatusPending = "pending"
	// StatusSending marks a row claimed by a worker (lease via locked_until).
	StatusSending = "sending"
	// StatusSent marks a delivered row.
	StatusSent = "sent"
	// StatusFailed marks a row that exhausted its attempts, or that was
	// not delivered within its window.
	StatusFailed = "failed"
	// StatusInbox marks a row the recipient chose not to have emailed
	// (#2906): it reaches their Inbox and is never sent.
	StatusInbox = "inbox"
)

// Payload item kinds.
const (
	// KindAsset marks a shared asset.
	KindAsset = "asset"
	// KindCollection marks a shared collection.
	KindCollection = "collection"
	// KindPrompt marks a shared prompt.
	KindPrompt = "prompt"
	// KindResource marks a shared managed resource, which people see as a
	// file (#2258).
	KindResource = "resource"
	// KindSite marks a site someone was given access to (#2876). ItemTitle
	// is the site's name and Link its address for them.
	KindSite = "site"
	// KindComment marks a thread comment.
	KindComment = "comment"
	// KindFeedback marks a thread feedback event.
	KindFeedback = "feedback"
	// KindMention marks a comment that named the recipient.
	KindMention = "mention"
	// KindReviewQueue marks a knowledge review-queue staleness alert (#803).
	// Its payload carries a Review rollup instead of an item reference.
	KindReviewQueue = "review_queue"
	// KindApprovalQueue marks an approvals queue staleness alert (#2437):
	// requests waiting for a decision, in a Review rollup.
	KindApprovalQueue = "approval_queue"
	// KindScriptRun marks a failed scheduled script run (#1286). Its payload
	// names the script in ItemTitle, the run in ItemID, and carries the failure
	// and the tail of what the script printed in Message.
	KindScriptRun = "script_run"
	// KindConnectionAuth marks a connection whose credential was discarded
	// (#1694). Its payload carries a ConnectionAuth describing the revocation
	// instead of an item reference.
	KindConnectionAuth = "connection_auth"
	// KindChannel marks a document addressed to a channel (#1720). Its
	// payload carries a Document instead of an item reference, and the row's
	// Channel names the destination.
	KindChannel = "channel"
	// KindAlert marks a platform alert sent to a person its settings name,
	// directly or as a member of a persona (#2909): a storage, webhook or
	// application database condition, an API change report, a platform
	// feedback post. Like KindChannel, its payload carries a Document.
	KindAlert = "alert"
	// KindMessage marks a message, or a published asset, one person sent
	// another by name, from a session or an automation (#3044). Like
	// KindChannel its payload carries a Document, and the row names no
	// Channel: it is addressed to a person. Actor is the sender and People
	// what the send recorded beside the document.
	KindMessage = "message"
	// KindAccessRequest marks a request for access to an item its owner is
	// asked to answer (#2090). Actor is the requester, Message their note.
	KindAccessRequest = "access_request"
	// KindAccessDecision marks the answer to a person's request for access
	// (#2090). Message says how it was answered.
	KindAccessDecision = "access_decision"
	// KindApprovalRequest marks a request for an administrator's approval
	// (#2437, #2494): ItemTitle names what is to be approved, Actor the
	// requester, Message their reason.
	KindApprovalRequest = "approval_request"
	// KindApprovalDecision marks the decision on a person's request for
	// approval. Message says how it was decided.
	KindApprovalDecision = "approval_decision"
	// KindRequestHanded tells a person that somebody handed them a waiting
	// request (#3710). ItemTitle names the request, ItemID is its id, Actor who
	// handed it over and Message what they wrote.
	KindRequestHanded = "request_handed"
	// KindRequestReminder reminds a person of a request that waits on them
	// (#3710). ItemTitle names the request, ItemID is its id, and Actor who
	// reminded them, empty for the platform.
	KindRequestReminder = "request_reminder"
	// KindFeedbackReceived tells the person who posted to the General feedback
	// channel that it was sent to the people who handle feedback (#2603),
	// without naming them. ItemTitle is the thread's title.
	KindFeedbackReceived = "feedback_received"
	// KindVerificationExpiring marks the reminder that an asset's
	// verification expires soon (#2503). ItemTitle names the asset and
	// Message carries the expiry date.
	KindVerificationExpiring = "verification_expiring"
	// KindAssetGone tells the owner of an asset that an asset it uses was
	// moved to Trash (#3364). ItemTitle names the recipient's own asset and
	// Message says which one is gone.
	KindAssetGone = "asset_gone"
	// KindAddressAdded tells a person an administrator added an address to
	// their account (#2883). Actor is the administrator, ItemTitle the address
	// added, and Message when it was added.
	KindAddressAdded = "address_added"
	// KindVendorLibraryUntrusted tells the owner of an automation that loads
	// a vendor's library that no connection of the library's catalog is
	// trusted any longer (#2880). ItemTitle names the catalog, Message the
	// automations, Link the first of them.
	KindVendorLibraryUntrusted = "vendor_library_untrusted"
	// KindThreadStatus tells a thread's author and participants that its
	// status changed (#2908), once the undo window closes. ItemID is the
	// thread, ItemTitle what it is about, Status the new status and Yours
	// whether the recipient raised the feedback.
	KindThreadStatus = "thread_status"
	// KindValidationRequest tells the author of feedback that someone asks
	// them to confirm it was resolved correctly (#2908). ItemID is the thread.
	KindValidationRequest = "validation_request"
	// KindValidationAnswer tells the person who asked what the author of the
	// feedback answered (#3306): Status is validated or disputed, Message what
	// they say is still wrong. ItemID is the thread.
	KindValidationAnswer = "validation_answer"
	// KindInsightDecision tells the person whose assistant noted an insight
	// what a reviewer decided (#3339). ItemID is the insight, ItemTitle its
	// first sentence, Status approved, declined or outdated, and Message the
	// reason.
	KindInsightDecision = "insight_decision"
	// KindBudget tells the Leads of a project, and the person a work item or
	// epic is of, that a percentage of its budget or goal was reached (#3738).
	// Budget says which and holds the figures as the recipient reads them, About
	// is the project, epic or work item, and ItemTitle its title.
	KindBudget = "budget"
	// KindAssigned tells a person that somebody else assigned work items to them
	// (#3756). Actor is who, and Assigned says which. A row about one item has its
	// page in ItemID and About and its title in ItemTitle; one about several names
	// none of them.
	KindAssigned = "assigned"
	// KindChat tells a person that somebody wrote in a chat (#3602, #3603). ItemID
	// is the chat, EventID the message, Actor who wrote it and ItemTitle the
	// project's name, or General, and empty for a chat between people. It says nothing
	// of what was written. Chat holds the rest.
	KindChat = "chat"
)

// threadKinds are the kinds about a feedback thread. A person whose persona
// has no Feedback area reads no thread, so they are told none of these and
// their Inbox lists none (#2907).
var threadKinds = []string{KindComment, KindFeedback, KindMention, KindThreadStatus, KindValidationRequest, KindValidationAnswer, KindFeedbackReceived}

// ThreadKinds returns the kinds about a feedback thread.
func ThreadKinds() []string { return slices.Clone(threadKinds) }

// IsThreadKind reports whether kind is about a feedback thread.
func IsThreadKind(kind string) bool { return slices.Contains(threadKinds, kind) }

// ReviewQueue is the pending-review rollup a KindReviewQueue notification
// carries. The renderer turns it into the alert's subject and body, so the
// queued row holds the numbers rather than a sentence about them.
//
// The values are the queue as the check saw it. A daily-digest recipient
// therefore reads what actually tripped the threshold, not a re-measurement
// taken when the digest happened to go out.
type ReviewQueue struct {
	// Pending is the total number of insights awaiting review.
	Pending int `json:"pending"`
	// OldestAgeDays is the age in days of the oldest pending insight.
	OldestAgeDays int `json:"oldest_age_days"`
	// StaleCount is how many pending insights are at least StaleAfterDays
	// old -- the accumulating review debt.
	StaleCount int `json:"stale_count"`
	// StaleAfterDays is the age at which a pending insight counts toward
	// StaleCount. The email states it rather than assuming the reader knows
	// the platform's staleness window.
	StaleAfterDays int `json:"stale_after_days"`
}

// ConnectionAuth is the revocation a KindConnectionAuth notification reports:
// which connection lost its credential, which upstream rejected it, what the
// upstream said, and when.
//
// The queued row holds the revocation as the platform saw it rather than a
// sentence about it, for the ReviewQueue reason: a digest recipient reads what
// actually happened, not a re-measurement taken when the digest went out. Here
// there is a second reason — by the time the mail is rendered the token row has
// been deleted, so nothing could be re-read even if the renderer wanted to.
type ConnectionAuth struct {
	// Kind is the connection kind (mcp, api, graphql). With Name it is how a
	// recipient finds the connection, and the two are rendered together rather
	// than as one joined string so the email can link to it.
	Kind string `json:"kind"`
	// Name is the connection name within the kind.
	Name string `json:"name"`
	// IDPHost is the host of the upstream token endpoint that rejected the
	// refresh. Empty when the platform decided locally (see Reason).
	IDPHost string `json:"idp_host,omitempty"`
	// Reason is what the upstream returned, in the stable short form the auth
	// event history records: an RFC 6749 error code such as invalid_grant or
	// invalid_client when the upstream answered, and no_refresh_token or
	// refresh_expired when the platform reached the verdict without calling
	// it. The email states which of those two it was, because they ask the
	// recipient for different things.
	Reason string `json:"reason,omitempty"`
	// Description is the upstream's error_description, bounded by the
	// platform. Carried for a refused jwt_bearer assertion, where it is
	// usually the only statement of which upstream approval is missing.
	Description string `json:"description,omitempty"`
	// SignedAssertion marks a refused jwt_bearer assertion rather than a
	// revoked authorization (#1734). The email then says there is nothing to
	// reconnect and sends the reader to the upstream: the key, the integration
	// user or the clocks, and it says the alert clears itself when an exchange
	// is next accepted.
	SignedAssertion bool `json:"signed_assertion,omitempty"`
	// AuthorizedBy is the identity that authorized the connection, and the
	// address the first alert is sent to. It is carried in the payload as well
	// so the escalation to the operator's chosen recipients can say whose
	// authorization lapsed.
	AuthorizedBy string `json:"authorized_by,omitempty"`
	// RevokedAt is when the credential was discarded.
	RevokedAt time.Time `json:"revoked_at,omitzero"`
	// EndsAt is when somebody has to sign in again, on the message sent some
	// days before (#3462). Zero on an alert about a credential that is gone.
	EndsAt time.Time `json:"ends_at,omitzero"`
	// Escalated marks the second alert: the connection was still unauthorized
	// after the operator's escalation window, so it went to the addresses the
	// operator named rather than to the person who authorized it. The two
	// alerts carry the same revocation and differ only in who is being asked
	// to act, which is what this field lets the email say.
	Escalated bool `json:"escalated,omitempty"`
	// EscalatedAfterHours is the window that elapsed before the escalation was
	// raised. Zero on the first alert.
	EscalatedAfterHours int `json:"escalated_after_hours,omitempty"`
}

// ScriptRecovery is the failure incident a recovered automation's alert
// closes (#2041): how long it was failing and how many runs failed, and the
// failed run that opened it. ItemID and Link on the payload are the run that
// succeeded.
type ScriptRecovery struct {
	FailedRuns   int       `json:"failed_runs"`
	FailingSince time.Time `json:"failing_since"`
	RecoveredAt  time.Time `json:"recovered_at"`
	OpeningRunID string    `json:"opening_run_id"`
	OpeningCause string    `json:"opening_cause,omitempty"`
	// OpeningError is the line of the opening run's error that names the
	// failure: its last, as a traceback ends with what was raised.
	OpeningError string `json:"opening_error,omitempty"`
	// OpeningLink is the opening run's page, empty when the deployment does
	// not know its own public address.
	OpeningLink string `json:"opening_link,omitempty"`
}

// BudgetMark is the percentage of a budget or goal that a KindBudget notification
// reports. The figures are the ones its recipient reads, so a row is made for
// one person and never sent on to another.
type BudgetMark struct {
	Percent int `json:"percent"`
	// Goal is a goal, which is reached, and not a budget, which is used.
	Goal bool `json:"goal,omitempty"`
	// Of is what is counted, as a sentence says it: hours.
	Of string `json:"of"`
	// Used and Budget are the figures, and Left what is left of it, "" for
	// none.
	Used   string `json:"used"`
	Budget string `json:"budget"`
	Left   string `json:"left,omitempty"`
	// Reference is a work item's, WEB-12.
	Reference string `json:"reference,omitempty"`
	// LogID, FieldID and AttributeID are what is compared: the recipient is
	// shown and emailed the row only while they read both.
	LogID       string `json:"log_id"`
	FieldID     string `json:"field_id"`
	AttributeID string `json:"attribute_id"`
}

// AssignedWork is the work items a KindAssigned notification reports: all that
// one call assigned to its recipient.
type AssignedWork struct {
	// Call is the call that assigned them, whose later items join the row.
	Call string `json:"call,omitempty"`
	// Items are their pages. The recipient is shown and emailed the row only while
	// they open one of them.
	Items []string `json:"items"`
	// Reference is the item's, WEB-12, "" for several.
	Reference string `json:"reference,omitempty"`
	// Projects are the projects they are in, and Project its name when it is one.
	Projects []string `json:"projects"`
	Project  string   `json:"project,omitempty"`
}

// ChatNews is what a KindChat notification reports of its chat: everything its
// recipient has not read there is one row.
type ChatNews struct {
	// Messages is how many messages the row stands for, and Seq the place of the
	// newest, which reading the chat is compared with.
	Messages int   `json:"messages"`
	Seq      int64 `json:"seq"`
	// Named is set where one of them names the recipient.
	Named bool `json:"named,omitempty"`
	// People is how many people a chat between people has, zero for a project's.
	People int `json:"people,omitempty"`
}

// About names an item: its kind (asset, collection, prompt, resource, site,
// knowledge_page, and project, epic and work_item for a budget or an
// assignment), its id and its owner's address, which only the owner's own
// email uses, to say that the item is theirs.
type About struct {
	Kind  string `json:"kind,omitempty"`
	ID    string `json:"id,omitempty"`
	Owner string `json:"owner,omitempty"`
}

// RunFacts are what an email about an automation's run says beside its result
// (#3538): when it started, when the schedule runs it next, and the file whose
// new version started it.
type RunFacts struct {
	StartedAt time.Time `json:"started_at,omitzero"`
	NextAt    time.Time `json:"next_at,omitzero"`
	File      string    `json:"file,omitempty"`
}

// Payload carries the event details a template needs to render an email.
// It is stored as the queue row's JSONB payload.
type Payload struct {
	// Kind is one of the Kind* constants.
	Kind string `json:"kind"`
	// ItemID identifies the shared or commented item.
	ItemID string `json:"item_id"`
	// ItemTitle is the human-readable name of the item.
	ItemTitle string `json:"item_title"`
	// Persona names the persona a share was addressed to, for a member told
	// of it (#2906). Empty for a share addressed to the recipient.
	Persona string `json:"persona,omitempty"`
	// Status is a KindThreadStatus thread's new status (#2908).
	Status string `json:"status,omitempty"`
	// Yours marks a KindThreadStatus row sent to the person who raised the
	// feedback, which says "your feedback" (#2908).
	Yours bool `json:"yours,omitempty"`
	// Actor is the email of the person who shared or commented.
	Actor string `json:"actor"`
	// OwnAgent marks a KindApprovalRequest row sent to the person whose own
	// assistant or automation made the request (#3600): the one notice of their own that a
	// person is sent, as they may not know of it.
	OwnAgent bool `json:"own_agent,omitempty"`
	// Message is an optional comment/feedback snippet.
	Message string `json:"message,omitempty"`
	// Link is the absolute portal deep link for the item.
	Link string `json:"link,omitempty"`
	// EventID is the thread message a comment, feedback or mention
	// notification is about (#2512), so deleting the message can take its
	// text out of every row it produced (#2514). Empty for every other kind.
	EventID string `json:"event_id,omitempty"`
	// Opened marks a comment that opened a topic of a project (#3597), which is
	// told as the topic and not as a reply in it.
	Opened bool `json:"opened,omitempty"`
	// Cause is why a KindScriptRun run failed, one of the script.Cause*
	// values (#1859), which decides whether the alert tells the owner to fix
	// the script or that the next run should succeed. Empty for every other
	// kind, and on a row enqueued before the cause was recorded.
	Cause string `json:"cause,omitempty"`
	// Repeats is how many finished runs of a KindScriptRun alert's script
	// have now failed in a row ending on the same error, this one included
	// (#1935). A failure that repeats is one the next run is not getting past
	// on its own; a single one may be a bad moment outside the script. Zero
	// where it was not read, which renders as a first failure.
	Repeats int `json:"repeats,omitempty"`
	// Trigger is what started a KindScriptRun alert's run: "schedule" or
	// "event" (#2876). An event run's failure was once called scheduled.
	// Empty on a row enqueued before it was recorded, which names neither.
	Trigger string `json:"trigger,omitempty"`
	// Held reports that the failure opened its script's incident, so further
	// failures are held until a run succeeds (#2876). False where no
	// incident is recorded, and every failure is then told.
	Held bool `json:"held,omitempty"`
	// Recovery is set on a KindScriptRun alert that a failing automation ran
	// successfully again (#2041), and is nil on a failure alert and every
	// other kind.
	Recovery *ScriptRecovery `json:"recovery,omitempty"`
	// Review carries the review-queue rollup of a KindReviewQueue alert and
	// is nil for every other kind.
	Review *ReviewQueue `json:"review,omitempty"`
	// Budget is the percentage a KindBudget row reports, nil for every other
	// kind.
	Budget *BudgetMark `json:"budget,omitempty"`
	// Assigned is the work a KindAssigned row reports, nil for every other kind.
	Assigned *AssignedWork `json:"assigned,omitempty"`
	// Chat is what a KindChat row reports, nil for every other kind.
	Chat *ChatNews `json:"chat,omitempty"`
	// Connection carries the revocation a KindConnectionAuth alert reports and
	// is nil for every other kind.
	Connection *ConnectionAuth `json:"connection,omitempty"`
	// People is what a KindMessage row records beside its document, and is
	// nil for every other kind (#3044).
	People *PeopleMessage `json:"people,omitempty"`
	// Document carries what a KindChannel, KindAlert or KindMessage row
	// delivers and is nil for every other kind. It holds the message rather than a reference to one
	// because a channel document has no platform record behind it to re-read
	// at send time: the sender composed it, and what was composed is what
	// must arrive.
	Document *Document `json:"document,omitempty"`
	// OptedOut is how many of an email channel's recipients were not sent
	// the send this row is one of because they turned email notifications
	// off (#2743), so the run that sent it says who it did not reach. Zero
	// for every other row.
	OptedOut int `json:"opted_out,omitempty"`
	// About is the item the update is about, so its email names what kind of
	// thing it is and a daily email joins several updates about it (#3538).
	About *About `json:"about,omitempty"`
	// Access is what a share or an approved request lets the recipient do, or
	// what a request asks for: viewer or editor (#3538).
	Access string `json:"access,omitempty"`
	// Assets is how many assets a shared collection holds, zero where that
	// was not read.
	Assets int `json:"assets,omitempty"`
	// Until is when a request ends unanswered, or a verification ends (#3538).
	Until time.Time `json:"until,omitzero"`
	// Run is when a KindScriptRun alert's run started and runs next.
	Run *RunFacts `json:"run,omitempty"`
	// DeliveryList marks a row of a delivery-list channel (#2743): its email
	// carries no preferences or unsubscribe link and no List-Unsubscribe
	// header.
	DeliveryList bool `json:"delivery_list,omitempty"`
}

// Notification is one queued delivery.
type Notification struct {
	ID        int64  `json:"id"`
	Recipient string `json:"recipient"`
	Category  string `json:"category"`
	// Channel names the destination a KindChannel row was sent to, and is
	// empty for every row addressed to a person alone. It is a column rather
	// than a payload field because the worker claims on it (a chat row is
	// deliverable with no mail server configured) and the admin history
	// filters on it.
	Channel      string     `json:"channel,omitempty"`
	Payload      Payload    `json:"payload"`
	Digest       bool       `json:"digest"`
	Status       string     `json:"status"`
	Attempts     int        `json:"attempts"`
	LastError    string     `json:"last_error,omitempty"`
	ScheduledFor time.Time  `json:"scheduled_for"`
	SentAt       *time.Time `json:"sent_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	// VisibleAt is when the Inbox shows the row. Zero when written means at
	// once; a status change's notice waits out the undo window (#2908).
	VisibleAt time.Time `json:"visible_at"`
}
