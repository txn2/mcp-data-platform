package notifylayer

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/notification/notifypeople"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	pkgsession "github.com/txn2/mcp-data-platform/pkg/session"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// ToolName is the MCP tool name, exported for composition roots that bind UI
// apps to it and for the platform's tool inventory.
const ToolName = "notify"

// Actions.
const (
	actionList    = "list"
	actionSend    = "send"
	actionPublish = "publish"
)

// toolDescription is what a model reads to decide whether this tool is the
// one. It states the two things the schema cannot: that a destination has to
// already exist, and that delivery is queued rather than immediate.
const toolDescription = `Tell people who use this platform, or who run what is built on it, about something: send a message, or publish a saved asset, to people by name or to a notification channel an administrator has configured (Slack, Mattermost, an incoming webhook, or an email list).

Do not use it to mail the customers of an application or a site (an order confirmation, a reply to someone who filled in a form, a newsletter): send that through an api connection to the application's own email service, as ` + customerMailPage + ` shows. Telling the team, or a site's owner, that an order or a form submission came in is what this tool is for.

To reach people, pass people: one address or name, or a list of them, each someone who signs in to this platform. It goes to each one's Inbox, and by email as they chose, from the person you act for. One name that matches nobody, or several people, refuses the whole message and sends it to no one. action=publish to people sends the asset's page to those who can open it; access=share (the default) first gives view access to anyone you could share it with, and access=existing gives none. The answer says who was sent it, who was given access and who was not sent it, and why. Your persona has to allow messaging people, which action=list reports as message_people, and one person's messages reach a limited number of people an hour.

For a channel, call action=list first: channel names are not guessable, and a channel this session cannot reach is not listed. A Slack or Mattermost channel lists the chat channels its bot is in under targets; pass one as target to post there. action=send posts a title and a markdown body with an optional link and up to 5 attached assets or resources. action=publish posts a portal asset -- its title, its content, its preview image, and a link the channel's readers can open: by default a link share any signed-in user opens (access=signed_in), or access=public with expires_in, or access=existing for the asset page, which opens only for people who already have access. signed_in and public need you to own the asset.

On an email channel, reply_to sets where a reader's Reply goes for this message, such as the visitor who filled in a form; it must be one plain address, and a value that is not is left off with the reason in the answer while the message is still sent. Other kinds ignore it.

For an alert that repeats, pass key: a second send with the same key inside the channel's repeat window is counted and not posted, and the next post says how many were held back. A channel refuses sends past its hourly cap.

Delivery is queued, so success means the message was accepted for delivery, not that it has already appeared. This tool does not create channels.`

// notifyInput is the tool's input schema, inferred by the SDK from these
// fields. The SDK validates a tools/call against it, which is why the input is
// a struct rather than a hand-written schema.
type notifyInput struct {
	// Action is list, send or publish.
	Action string `json:"action" jsonschema:"list, send or publish"`

	// Channel names the destination for send and publish.
	Channel string `json:"channel,omitempty" jsonschema:"the channel name, as action=list reports it; name a channel or people, not both"`
	// People names the people a send or a publish goes to instead of a
	// channel (#3044), in any of the forms parsePeople reads.
	People any `json:"people,omitempty" jsonschema:"for action=send and publish, the people to send to instead of a channel: one email address or name, a list of them (at most 50), or a string holding a JSON list; each has to be someone in this platform's user directory. target, data, reply_to and expires_in do not apply"`

	// Title and Body are the document for action=send.
	Title string `json:"title,omitempty" jsonschema:"the message title, required for action=send"`
	Body  string `json:"body,omitempty" jsonschema:"the message body as markdown"`
	// Link is the absolute URL a reader follows from the message.
	Link string `json:"link,omitempty" jsonschema:"an absolute URL the reader can follow"`
	// Data is structured JSON a webhook channel with format json delivers
	// verbatim; every other channel ignores it.
	Data any `json:"data,omitempty" jsonschema:"optional structured JSON for action=send, delivered verbatim to a webhook channel whose format is json (at most 64 KiB) and ignored by every other channel"`

	// Attachments name the assets and resources that travel with the
	// message as files, as a list of strings or of objects.
	Attachments []any `json:"attachments,omitempty" jsonschema:"optional files to attach, at most 5: each an asset id, an asset's portal URL, a resource id or mcp:resource: reference, or an object {asset_id or resource_id, name, scan}. scan true has the platform's file scanner check the file, and a message with a file it does not find clean is not sent"`
	// Key identifies a repeating alert, for send and publish.
	Key string `json:"key,omitempty" jsonschema:"optional key naming this alert; a second send with the same key inside the channel's repeat window is counted and not posted, and the next post states how many were held back"`
	// RepeatAfter lengthens the channel's repeat window for this key.
	RepeatAfter string `json:"repeat_after,omitempty" jsonschema:"optional duration such as 6h that lengthens the channel's repeat window for this key; a value shorter than the channel's own is ignored"`

	// Asset is the portal asset id for action=publish or, in a script's run,
	// the name of one of its own outputs.
	Asset string `json:"asset,omitempty" jsonschema:"the portal asset id to publish, for action=publish; in a script, the name of one of its own outputs also works"`
	// Message is an optional line published above the asset's content.
	Message string `json:"message,omitempty" jsonschema:"an optional line to publish above the asset"`

	// Target is the chat channel of a slack or mattermost channel a post
	// goes to, chosen among the ones its bot is in (#2241).
	Target string `json:"target,omitempty" jsonschema:"for a slack or mattermost channel, the id of one of the chat channels its bot is in, as action=list reports them under targets; empty posts to the channel's own"`
	// ReplyTo is the Reply-To of an email channel's message (#2903).
	ReplyTo string `json:"reply_to,omitempty" jsonschema:"for action=send on an email channel, the one plain address replies to this message go to, such as the visitor who filled in a form; overrides the channel's own Reply-To; a value that is not one plain address is not used and the answer says why; other kinds ignore it"`
	// Access is who the posted link opens for, for action=publish (#2088).
	Access string `json:"access,omitempty" jsonschema:"for action=publish, who can open the posted link: signed_in (the default) creates or reuses a link share any signed-in user opens, public creates a link share anyone opens until expires_in, existing posts the asset page's link, which opens only for the people who already have access. signed_in and public need you to own the asset. With people: share (the default) gives view access to each person who lacks it when you could share the asset, existing gives none"`
	// ExpiresIn is the public link's lifetime, for access=public.
	ExpiresIn string `json:"expires_in,omitempty" jsonschema:"for access=public, how long the link opens, such as 24h or 168h; required for public and refused otherwise"`
}

// channelSummary is one entry of the list action's answer.
type channelSummary struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Mode        string `json:"mode"`
	Description string `json:"description,omitempty"`
	// Carries states what this kind can show, so a caller knows before
	// sending whether its markdown will be read as markup or as text.
	Carries string `json:"carries"`
	// Target is the chat channel a post goes to when it names none: the
	// channel's own. Empty on a slack or mattermost channel that stands for
	// its bot, where a post names one of Targets.
	Target string `json:"target,omitempty"`
	// Targets are the chat channels the bot of a slack or mattermost
	// channel is in, read live (#2241). Empty for every other kind.
	Targets []notification.ChatTarget `json:"targets"`
	// TargetsError says why Targets could not be read.
	TargetsError string `json:"targets_error,omitempty"`
}

// listResult is the list action's answer.
type listResult struct {
	Channels []channelSummary `json:"channels"`
	// MessagePeople says whether this session may send to people by name
	// (#3044), and PeoplePerHour how many its person's messages may reach in
	// an hour.
	MessagePeople bool   `json:"message_people"`
	PeoplePerHour int    `json:"people_per_hour,omitempty"`
	Note          string `json:"note,omitempty"`
}

// sendResult is what send and publish answer with.
type sendResult struct {
	Channel string `json:"channel"`
	Kind    string `json:"kind"`
	// Queued is how many queue rows were written: one for a chat or webhook
	// channel, one per deliverable recipient for an email channel, one for
	// each person a message to people reached.
	Queued int `json:"queued"`
	// Recipients are the people a message to people reached, and NotSent the
	// ones it named and did not, with why (#3044).
	Recipients []recipientResult            `json:"recipients,omitempty"`
	NotSent    []notification.PersonNotSent `json:"not_sent,omitempty"`
	// Suppressed reports a keyed send held back by the channel's repeat
	// window: counted, and stated by the next post with the key.
	Suppressed bool `json:"suppressed,omitempty"`
	// OptedOut is how many of an email channel's recipients were not sent
	// the message because they turned email notifications off (#2743).
	OptedOut int `json:"opted_out,omitempty"`
	// Delivered is always false: nothing here waits for the transport. It is
	// stated rather than implied so a caller does not read "queued" as "seen".
	Delivered bool   `json:"delivered"`
	Detail    string `json:"detail"`
	// Link is the URL the message points at, when it carries one.
	Link string `json:"link,omitempty"`
	// Target is the chat channel the post went to when it named one.
	Target string `json:"target,omitempty"`
	// ReplyTo is the Reply-To an email channel's message carries, and
	// ReplyToFrom whose it is: sender or channel (#2903).
	ReplyTo     string `json:"reply_to,omitempty"`
	ReplyToFrom string `json:"reply_to_from,omitempty"`
	// Access, ShareID and ExpiresAt describe the link a publish posted: who
	// it opens for and the share that makes it open (#2088).
	Access    string     `json:"access,omitempty"`
	ShareID   string     `json:"share_id,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// RegisterTool registers notify on the server. A nil handle registers
// nothing, which is how a deployment with no channels advertises no tool.
func (h *Handle) RegisterTool(server *mcp.Server) {
	if h == nil || server == nil {
		return
	}
	toolkit.AddTool(server, &mcp.Tool{
		Name:        ToolName,
		Title:       "Notify a Channel or People",
		Description: toolDescription,
		InputSchema: inputSchema(),
		// A send leaves a message in somebody's chat client that nothing here
		// can take back, which is a write in every sense that matters. It is
		// not destructive: it removes nothing that was there.
		Annotations: toolkit.WriteAnnotations(false),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input notifyInput) (*mcp.CallToolResult, any, error) {
		return h.handle(ctx, input)
	})
}

// inputSchema is the schema the SDK infers from notifyInput, with the action
// verbs stated as an enum rather than only in prose (#1827): the write
// barrier's verb gate reads the enum to prove each verb is classified, and a
// caller reading the schema learns the set without parsing a sentence. It
// panics on a reflection failure, a programming error covered by tests.
func inputSchema() *jsonschema.Schema {
	s, err := jsonschema.For[notifyInput](nil)
	if err != nil {
		panic("notify: derive the input schema: " + err.Error())
	}
	s.Properties["action"].Enum = []any{actionList, actionSend, actionPublish}
	return s
}

// handle dispatches one call.
func (h *Handle) handle(ctx context.Context, input notifyInput) (*mcp.CallToolResult, any, error) {
	switch strings.TrimSpace(input.Action) {
	case actionList:
		return h.handleList(ctx)
	case actionSend:
		return h.handleSend(ctx, input)
	case actionPublish:
		return h.handlePublish(ctx, input)
	case "":
		return toolkit.ErrorResult("notify: action is required; call action=list to see the channels this session can reach"), nil, nil
	default:
		return toolkit.ErrorResult(fmt.Sprintf("notify: unknown action %q; use list, send or publish", input.Action)), nil, nil
	}
}

// caller is who a send is charged to and authorized as.
type caller struct {
	// email identifies the actor on the queue row and in the audit trail.
	email string
	// userID is the portal identity an entitlement check is made against.
	userID string
	// persona is the name whose connection rules decide which channels are
	// reachable.
	persona string
	// onBehalfOf is the address of the person a managed script's run acts
	// for, which the asset a run publishes is owned by.
	onBehalfOf string
	// unrestricted lifts the persona boundary for an administrator.
	unrestricted bool
}

// resolveCaller reads the acting identity from the platform context the
// tool-call middleware put there.
//
// A call arriving with no platform context is not treated as an
// administrator: persona stays empty, which the connection scope reads as the
// deny-all persona, so such a caller reaches email channels alone.
func (h *Handle) resolveCaller(ctx context.Context) caller {
	pc := middleware.GetPlatformContext(ctx)
	if pc == nil {
		return caller{}
	}
	return caller{
		email:        pc.UserEmail,
		userID:       pc.UserID,
		persona:      pc.PersonaName,
		onBehalfOf:   pc.OnBehalfOfEmail,
		unrestricted: pc.IsAdmin,
	}
}

// ownerEmail is the address an ownership check is made against: the person a
// script's run acts for, or the caller.
func (c caller) ownerEmail() string {
	if c.onBehalfOf != "" {
		return c.onBehalfOf
	}
	return c.email
}

// resolveChannel finds the channel a call names and reports why it cannot be
// used, in the words the caller needs.
//
// A channel the caller cannot reach is reported as not existing rather than as
// forbidden. The set of configured channel names is not something an
// unprivileged caller is entitled to enumerate, and two distinguishable
// refusals would enumerate it one guess at a time.
func (h *Handle) resolveChannel(ctx context.Context, name string, c caller) (*notification.Channel, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("channel is required; call action=list to see the channels this session can reach")
	}
	ch, err := h.cfg.Channels.Get(ctx, name)
	if err != nil || !ch.Enabled || !h.reachable(*ch, c.persona, c.unrestricted) {
		return nil, fmt.Errorf("no channel named %q is available to this session", name)
	}
	return ch, nil
}

// enqueueDocument writes the document to the channel. ok is false when the
// send was refused, with the refusal as the result's Detail.
func (h *Handle) enqueueDocument(ctx context.Context, ch notification.Channel, c caller, doc notification.Document, repeatAfter string) (sendResult, bool) {
	window, err := parseRepeatAfter(repeatAfter)
	if err != nil {
		return sendResult{Detail: err.Error()}, false
	}
	res, err := h.cfg.Enqueuer.NotifyChannel(ctx, notification.ChannelSend{
		Channel: ch, Document: doc, Actor: c.email, RepeatAfter: window,
	})
	if err != nil {
		return sendResult{Detail: err.Error()}, false
	}
	result := sendResult{Channel: ch.Name, Kind: ch.Kind, Queued: res.Queued, Suppressed: res.Suppressed, OptedOut: res.OptedOut, Link: doc.Link, Target: doc.Target}
	switch {
	case res.Suppressed:
		result.Detail = fmt.Sprintf("not posted: a message with key %q went to %q inside the channel's repeat window; "+
			"it was counted, and the next post with this key states how many were held back", doc.Key, ch.Name)
	case res.Queued == 0:
		// Nothing was written and nothing went wrong: the result says why,
		// and the caller is told that reason, never another (#2876).
		result.Detail = emptySendDetail(ch.Name, res)
	case res.OptedOut > 0:
		// A send that reached some of a list and not others says so, so a
		// feed that stopped reaching someone does not go unnoticed (#2743).
		result.Detail = fmt.Sprintf("accepted for %d of %d recipients of %q; %d %s opted out of email and %s not sent it",
			res.Queued, res.Queued+res.OptedOut, ch.Name, res.OptedOut, plural(res.OptedOut, "has", "have"), plural(res.OptedOut, "was", "were"))
	default:
		result.Detail = fmt.Sprintf("accepted for delivery to %q; an administrator can see the outcome "+
			"in the platform's notification history", ch.Name)
	}
	return result, true
}

// emptySendDetail says why a send queued nothing.
func emptySendDetail(channel string, res notification.ChannelResult) string {
	switch {
	case res.RateLimited:
		return "nothing was queued: this session has enqueued too many messages in the last minute"
	case res.Unavailable:
		return "nothing was queued: this deployment has no notification delivery"
	case res.OptedOut > 0 && res.Undeliverable > 0:
		return fmt.Sprintf("nothing was queued: of %q's recipients, %d opted out of email and %d have no address mail can be sent to",
			channel, res.OptedOut, res.Undeliverable)
	case res.OptedOut > 0:
		return fmt.Sprintf("nothing was queued: all %d of %q's recipients have opted out of email", res.OptedOut, channel)
	case res.Undeliverable > 0:
		return fmt.Sprintf("nothing was queued: none of %q's %d recipients has an address mail can be sent to; "+
			"an administrator replaces them under Admin > Settings > Notification Channels", channel, res.Undeliverable)
	default:
		return fmt.Sprintf("nothing was queued for %q", channel)
	}
}

// maxRepeatAfter bounds how long a sender may lengthen a key's window: a week,
// past which a monitor is not repeating so much as asleep.
const maxRepeatAfter = 7 * 24 * time.Hour

// parseRepeatAfter reads the repeat_after parameter, a Go duration string.
func parseRepeatAfter(in string) (time.Duration, error) {
	in = strings.TrimSpace(in)
	if in == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(in)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("repeat_after %q must be a positive duration such as 30m or 6h", in)
	}
	if d > maxRepeatAfter {
		return 0, fmt.Errorf("repeat_after %q is longer than the most a key may be held back, %s", in, maxRepeatAfter)
	}
	return d, nil
}

// handleSend sends a document the caller composed, to a channel or to people
// by name.
func (h *Handle) handleSend(ctx context.Context, input notifyInput) (*mcp.CallToolResult, any, error) {
	names, toPeople, err := peopleOf(input)
	if err != nil {
		return refused(err)
	}
	if toPeople {
		return h.sendToPeople(ctx, input, names)
	}
	return h.sendToChannel(ctx, input)
}

// sendToChannel posts a document the caller composed to a channel.
func (h *Handle) sendToChannel(ctx context.Context, input notifyInput) (*mcp.CallToolResult, any, error) {
	c := h.resolveCaller(ctx)
	ch, err := h.resolveChannel(ctx, input.Channel, c)
	if err != nil {
		return toolkit.ErrorResult("notify: " + err.Error()), nil, nil
	}
	target, err := h.resolveTarget(ctx, *ch, input.Target)
	if err != nil {
		return toolkit.ErrorResult("notify: " + err.Error()), nil, nil
	}
	doc := notification.Document{
		Title:   strings.TrimSpace(input.Title),
		Body:    input.Body,
		Link:    strings.TrimSpace(input.Link),
		Key:     strings.TrimSpace(input.Key),
		Target:  target.ID,
		ReplyTo: input.ReplyTo,
	}
	if err := h.attach(ctx, &doc, input.Attachments, c); err != nil {
		return toolkit.ErrorResult("notify: " + err.Error()), nil, nil
	}
	if input.Data != nil {
		data, err := wirejson.Marshal(input.Data)
		if err != nil {
			return toolkit.ErrorResult("notify: data must be JSON: " + err.Error()), nil, nil
		}
		doc.Data = data
	}
	stamp(ctx, &doc, notification.DocumentScriptFinding, notification.DocumentNotifySent)
	if err := notification.ValidateDocument(doc); err != nil {
		return toolkit.ErrorResult("notify: " + err.Error()), nil, nil
	}
	return h.enqueueSend(ctx, *ch, c, doc, input.RepeatAfter)
}

// enqueueSend enqueues a send and adds to its answer the Reply-To the email
// carries and, when the caller's reply_to was not used, why (#2903). The
// answer is read from the same settlement NotifyChannel applies, so it states
// what was queued.
func (h *Handle) enqueueSend(ctx context.Context, ch notification.Channel, c caller, doc notification.Document, repeatAfter string) (*mcp.CallToolResult, any, error) {
	result, ok := h.enqueueDocument(ctx, ch, c, doc, repeatAfter)
	if !ok {
		return toolkit.ErrorResult("notify: " + result.Detail), nil, nil
	}
	settled := notification.SettleReplyTo(doc, ch)
	result.ReplyTo, result.ReplyToFrom = settled.ReplyTo, settled.ReplyToFrom
	if note := replyToNote(doc, settled, ch); note != "" {
		result.Detail = fmt.Sprintf("%s; %s", result.Detail, note)
	}
	return toolkit.JSONResult(result), nil, nil
}

// replyToNote is the sentence an answer gains when the caller's reply_to was
// given and not used: the reason, and the Reply-To the message went with.
func replyToNote(given, settled notification.Document, ch notification.Channel) string {
	if strings.TrimSpace(given.ReplyTo) == "" {
		return ""
	}
	if ch.Kind != notification.ChannelKindEmail {
		return fmt.Sprintf("reply_to was not used: %q is a %s channel, and only an email channel has a Reply-To", ch.Name, ch.Kind)
	}
	if settled.ReplyToRefused == "" {
		return ""
	}
	fallback := "replies go to the platform's sender address"
	if settled.ReplyTo != "" {
		fallback = "sent with the channel's Reply-To, " + settled.ReplyTo
	}
	return fmt.Sprintf("reply_to %s, so it was not used; %s", settled.ReplyToRefused, fallback)
}

// stamp records what produced a document: a managed script's run, read off
// the context its calls carry, or the person calling. A JSON webhook channel
// delivers both as the envelope's type and source, so a receiver can route a
// script's finding apart from a person's message (#1997).
func stamp(ctx context.Context, doc *notification.Document, scriptType, personType string) {
	pc := middleware.GetPlatformContext(ctx)
	if pc != nil && pc.Source == middleware.SourceScript {
		src := &notification.DocumentSource{Kind: notification.DocumentSourceScript, RunID: pkgsession.AwareSessionID(ctx)}
		if p, ok := producedby.From(ctx); ok && p.Kind == producedby.KindScript {
			src.Script = knowledgepage.ScriptRef(p.ID)
		}
		doc.Type, doc.Source = scriptType, src
		return
	}
	doc.Type, doc.Source = personType, &notification.DocumentSource{Kind: notification.DocumentSourceUser}
}

// handleList answers with the channels this session can reach.
func (h *Handle) handleList(ctx context.Context) (*mcp.CallToolResult, any, error) {
	c := h.resolveCaller(ctx)
	channels, err := h.reachableChannels(ctx, c.persona, c.unrestricted)
	if err != nil {
		return toolkit.ErrorResult("notify: reading the configured channels failed"), nil, nil
	}
	out := listResult{Channels: h.summaries(ctx, channels)}
	if _, err := h.mayMessage(ctx, c); err == nil {
		out.MessagePeople, out.PeoplePerHour = true, notifypeople.PerHour(h.cfg.PeoplePerHour)
	}
	if len(out.Channels) == 0 {
		out.Note = "this session can reach no notification channels; an administrator configures them " +
			"under Admin > Settings > Notification Channels"
	}
	return toolkit.JSONResult(out), nil, nil
}

// carries states what a kind can show.
func carries(kind string) string {
	switch kind {
	case notification.ChannelKindSlack:
		return "a title, a markdown body Slack renders (headings, tables, lists, code), files and a link"
	case notification.ChannelKindMattermost:
		return "a title, a markdown body, files and a link"
	case notification.ChannelKindWebhook:
		return "a title and a text body; files and the link are appended as links"
	case notification.ChannelKindEmail:
		return "a subject, a rendered markdown body, files and a link button, in the deployment's branded template"
	default:
		return "a title, a body and a link"
	}
}

// AnswerContracts is what the notify tool always answers a send or a publish
// (#1953): the body a managed script's test is held to when it declares the
// answer platform.notify or platform.publish gets.
func AnswerContracts() []toolkit.AnswerContract {
	return []toolkit.AnswerContract{toolkit.ContractFor[sendResult](ToolName, "action", actionSend, actionPublish)}
}

// plural is one or many, by n.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
