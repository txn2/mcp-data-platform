// Package notifyrender turns queued notifications into branded multipart
// emails. It owns the embedded templates, the deployment branding they render
// with, and the Email value a sender delivers.
//
// Rendering is the only layer that decides what a message looks like: the
// worker hands it a claimed batch and passes the result to a sender unchanged,
// so every message the platform emits carries the same footer, logo and
// Reply-To treatment.
package notifyrender

import (
	"embed"
	"errors"
	"fmt"
	htmltemplate "html/template"
	"io/fs"
	"strings"
	texttemplate "text/template"

	"github.com/txn2/mcp-data-platform/internal/emailframe"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

//go:embed templates/*.tmpl
var templateFS embed.FS

// Branding carries the deployment identity emails render with. Values come
// from the same PortalConfig the portal UI uses, so emails match the portal.
// The brand name always renders as a styled wordmark linked to BaseURL; the
// portal's SVG logo is never usable here because email clients strip inline
// SVG, so LogoPNG carries a separate raster asset when the operator supplies
// one.
type Branding struct {
	// Name is the portal brand/title, e.g. "ACME Data Platform".
	Name string
	// BaseURL is the portal's public base URL used for deep links.
	BaseURL string
	// ImplementorName and ImplementorURL render in the footer when set.
	ImplementorName string
	ImplementorURL  string
	// TermsURL and PrivacyURL render as small legal links in the footer when
	// set. When the portal runs on a different domain than the mail From
	// address, they give recipients and content filters body links that
	// associate with the sending identity.
	TermsURL   string
	PrivacyURL string
	// AboutText and SupportContact render as a help/about footer block on
	// all outgoing mail when set (#1023). AboutText is a sentence or two
	// describing the platform; SupportContact is an email address or http(s)
	// URL for help. Implementor-owned YAML config (portal.about_text,
	// portal.support_contact), like the rest of the branding: in fully
	// managed deployments these are not admin-editable.
	AboutText      string
	SupportContact string
	// ReplyTo, when set, is stamped on every rendered Email so the sender
	// applies it as the Reply-To header and recipient replies reach a
	// monitored mailbox (#1023). From portal.reply_to.
	ReplyTo string
	// LogoPNG is the raster logo from portal.logo_email, resolved once at
	// startup. When non-empty it is attached to every message as an inline
	// (cid:) part and rendered above the wordmark; recipients never fetch it
	// remotely, so it survives the image blocking most clients apply by
	// default. Empty renders the wordmark alone.
	LogoPNG []byte
}

// LogoContentID is the Content-ID of the inline logo part. The HTML template
// references it as cid:<this>, so the two must stay in sync.
const LogoContentID = "logo.png"

// Email is one rendered message ready for an SMTP sender.
type Email struct {
	To      string
	Subject string
	HTML    string
	Text    string
	// LogoPNG is the inline logo the sender must attach under LogoContentID
	// when non-empty. The HTML references it but cannot carry the bytes.
	LogoPNG []byte
	// UnsubURL is the recipient's no-login unsubscribe link when the message
	// carries the footer opt-out (notifications only; transactional sends
	// leave it empty). The sender emits the RFC 8058 List-Unsubscribe headers
	// from it, so header presence tracks the footer link exactly.
	UnsubURL string
	// ReplyTo is the Reply-To address the sender must apply when non-empty
	// (#1023). Stamped from Branding.ReplyTo on every rendered message.
	ReplyTo string
	// Attachments are files the sender attaches as MIME parts: a channel
	// document's attachments, read at delivery.
	Attachments []notification.File
}

// Renderer renders queued notifications into branded multipart emails.
type Renderer struct {
	branding Branding
	html     *emailframe.Frame
	text     *texttemplate.Template
	// unsubURL builds the no-login unsubscribe link for a recipient address
	// (#1001) and the category its email is of, "" for several (#2906). nil
	// omits the footer link.
	unsubURL func(email, category string) string
}

// SetUnsubscribeURLFn installs the builder for the footer's no-login
// unsubscribe link. The composition root supplies it when it can mint the
// HMAC tokens the endpoint verifies; without it emails keep only the
// signed-in preferences link.
func (r *Renderer) SetUnsubscribeURLFn(fn func(email, category string) string) {
	r.unsubURL = fn
}

// NewRenderer parses the embedded templates for the given branding.
func NewRenderer(b Branding) (*Renderer, error) {
	return newRendererFromFS(templateFS, b)
}

// newRendererFromFS parses the templates from fsys; split from NewRenderer
// so the parse and execution failure paths are testable against a broken
// template set.
func newRendererFromFS(fsys fs.FS, b Branding) (*Renderer, error) {
	if b.Name == "" {
		b.Name = "Data Platform"
	}
	message, err := fs.ReadFile(fsys, "templates/email.html.tmpl")
	if err != nil {
		return nil, fmt.Errorf("reading html email template: %w", err)
	}
	html, err := emailframe.Parse(string(message))
	if err != nil {
		return nil, fmt.Errorf("parsing html email template: %w", err)
	}
	text, err := texttemplate.ParseFS(fsys, "templates/email.txt.tmpl")
	if err != nil {
		return nil, fmt.Errorf("parsing text email template: %w", err)
	}
	return &Renderer{branding: b, html: html, text: text}, nil
}

// Render renders one email covering the given notifications. A single
// notification renders the per-event template; multiple render the digest
// layout. All notifications must target the same recipient.
func (r *Renderer) Render(ns []notification.Notification) (*Email, error) {
	if len(ns) == 0 {
		return nil, errors.New("rendering email: no notifications")
	}
	data := r.buildData(ns)
	r.footer(&data, ns)
	email, err := r.execute(ns[0].Recipient, data)
	if err != nil {
		return nil, err
	}
	applyReplyTo(email, ns)
	return email, nil
}

// applyReplyTo gives an email the Reply-To its channel documents carry
// (#2903), in place of the deployment's portal.reply_to, when every row in
// it carries the same one: a single post, or a daily channel's bulletin whose
// posts all took the channel's default. A digest mixing two is left with the
// deployment's, since one header cannot answer two senders. The value was
// checked as one plain address when it was queued and is checked again here.
func applyReplyTo(email *Email, ns []notification.Notification) {
	replyTo := ""
	for i, n := range ns {
		doc := n.Payload.Document
		if doc == nil || doc.ReplyTo == "" || (i > 0 && doc.ReplyTo != replyTo) {
			return
		}
		replyTo = doc.ReplyTo
	}
	if addr, err := notification.ReplyTo(replyTo); err == nil && addr != "" {
		email.ReplyTo = addr
	}
}

// footer sets the preferences and unsubscribe links the message ends with,
// and so its List-Unsubscribe headers. A message made only of delivery-list
// rows (#2743) carries neither: its recipients' preferences do not apply, and
// an unsubscribe a mail client acted on would stop a data feed while the
// sender saw it accepted. A digest holding any other row keeps both.
func (r *Renderer) footer(data *emailData, ns []notification.Notification) {
	if deliveryList(ns) {
		data.PrefsURL = ""
		return
	}
	if r.unsubURL != nil {
		data.UnsubURL = r.unsubURL(ns[0].Recipient, oneCategory(ns))
	}
}

// oneCategory is the category every row is of when it is one a person
// chooses email for, so the email's unsubscribe link turns that category off;
// "" for an email of several, whose link turns off every category.
func oneCategory(ns []notification.Notification) string {
	c := ns[0].Category
	for _, n := range ns[1:] {
		if n.Category != c {
			return ""
		}
	}
	if !notification.EmailCategory(c) {
		return ""
	}
	return c
}

// deliveryList reports whether every row is a delivery-list channel's.
func deliveryList(ns []notification.Notification) bool {
	for _, n := range ns {
		if !n.Payload.DeliveryList {
			return false
		}
	}
	return len(ns) > 0
}

// execute runs both templates over data and assembles the Email. It is the
// one place the inline logo, the branding footer block, and the Reply-To are
// applied, so every message the renderer produces carries them uniformly.
func (r *Renderer) execute(to string, data emailData) (*Email, error) {
	if len(r.branding.LogoPNG) > 0 {
		data.LogoCID = LogoContentID
	}
	data.AboutText = r.branding.AboutText
	data.SupportContact = r.branding.SupportContact
	var htmlBuf, textBuf strings.Builder
	if err := r.html.Execute(&htmlBuf, data.framed()); err != nil {
		return nil, fmt.Errorf("rendering html email: %w", err)
	}
	if err := r.text.Execute(&textBuf, data); err != nil {
		return nil, fmt.Errorf("rendering text email: %w", err)
	}
	return &Email{
		To:       to,
		Subject:  data.Subject,
		HTML:     htmlBuf.String(),
		Text:     textBuf.String(),
		LogoPNG:  r.branding.LogoPNG,
		UnsubURL: data.UnsubURL,
		ReplyTo:  r.branding.ReplyTo,
	}, nil
}

// RenderGuestLink renders the one-time view link email a share recipient
// requests from the landing page (#1001). It is transactional, not a
// notification: the recipient asked for it, so it carries no unsubscribe
// footer and its delivery bypasses the queue and preference gating.
func (r *Renderer) RenderGuestLink(to, link string) (*Email, error) {
	data := emailData{
		Brand:   r.branding,
		Subject: fmt.Sprintf("%s: your one-time view link", r.branding.Name),
		Heading: "Your one-time view link",
		Items: []emailItem{{
			Message: "Use this link to open the item shared with you. " +
				"It works once and expires in 15 minutes. " +
				"You can request another from the share page whenever you need one.",
			Link:     link,
			LinkText: "Open the shared item",
		}},
	}
	return r.execute(to, data)
}

// RenderTest renders the admin "send test email" message used to verify a
// new SMTP configuration end to end.
func (r *Renderer) RenderTest(to string) (*Email, error) {
	data := emailData{
		Brand:    r.branding,
		Subject:  fmt.Sprintf("%s SMTP test", r.branding.Name),
		Heading:  "SMTP configuration test",
		PrefsURL: joinURL(r.branding.BaseURL, "/portal/settings"),
		Items: []emailItem{{
			Message: "This is a test email. Receiving it confirms the SMTP configuration works.",
		}},
	}
	return r.execute(to, data)
}

// emailData is the template context shared by the HTML and text templates.
type emailData struct {
	Brand   Branding
	Subject string
	Heading string
	Digest  bool
	Items   []emailItem
	// LogoCID is the Content-ID the HTML template points its logo <img> at.
	// Empty when no raster logo is configured, which renders the wordmark
	// alone. The text template ignores it.
	LogoCID  string
	PrefsURL string
	// UnsubURL is the no-login unsubscribe link for this recipient. Empty
	// omits the footer line; see SetUnsubscribeURLFn.
	UnsubURL string
	// AboutText and SupportContact render the branding's help/about
	// footer block (#1023); both empty omits the block entirely.
	// Stamped from Branding in execute.
	AboutText      string
	SupportContact string
}

// framed is the message in the frame every email is drawn in.
func (d emailData) framed() emailframe.Email {
	return emailframe.Email{
		Subject: d.Subject, Name: d.Brand.Name, URL: d.Brand.BaseURL, LogoCID: d.LogoCID,
		PrefsURL: d.PrefsURL, UnsubURL: d.UnsubURL, TermsURL: d.Brand.TermsURL, PrivacyURL: d.Brand.PrivacyURL,
		About: d.AboutText, Help: d.SupportContact, RunBy: d.Brand.ImplementorName, RunByURL: d.Brand.ImplementorURL,
		Body: d,
	}
}

// emailItem is one event line in an email.
type emailItem struct {
	Title  string
	Detail string
	// Body is prose the platform wrote about the event, rendered plainly.
	// Message is text a person wrote, rendered as a quotation -- an alert
	// must not appear to be quoting someone.
	Body    string
	Message string
	// BodyHTML is a channel document's markdown rendered by markdownHTML,
	// and set by nothing else. The HTML template writes it unescaped in
	// place of Body; the text template keeps Body.
	BodyHTML htmltemplate.HTML
	// MessageHTML is a comment's markdown rendered by markdownHTML (#2214),
	// set for the kinds whose Message a person wrote in a feedback thread.
	// The HTML template writes it in place of the quoted Message; the text
	// template keeps Message, whose markdown source reads as plain text.
	MessageHTML htmltemplate.HTML
	// Links are attachments named by link rather than carried.
	Links []AttachmentLink
	Link  string
	// LinkText overrides the default "Open ..." button label.
	LinkText string
}

// buildData assembles the template context for a batch of notifications.
func (r *Renderer) buildData(ns []notification.Notification) emailData {
	data := emailData{
		Brand:    r.branding,
		Digest:   len(ns) > 1,
		PrefsURL: joinURL(r.branding.BaseURL, "/portal/settings"),
	}
	for _, n := range ns {
		item := buildItem(n)
		if data.Digest && carriesDocument(n.Payload.Kind) {
			// A digest is a bulletin: each document's first paragraph,
			// with its link carrying the rest.
			item.Body = digestBody(n.Payload)
			item.BodyHTML = markdownHTML(item.Body)
		}
		data.Items = append(data.Items, item)
	}
	if data.Digest {
		data.Subject = fmt.Sprintf("%s: %d updates in your daily digest", r.branding.Name, len(ns))
		data.Heading = "Your daily digest"
	} else {
		data.Subject = subjectFor(ns[0])
		data.Heading = data.Items[0].Detail
	}
	return data
}

// buildItem converts one notification into an email line item.
func buildItem(n notification.Notification) emailItem {
	item := emailItem{
		Title:   n.Payload.ItemTitle,
		Detail:  subjectFor(n),
		Message: n.Payload.Message,
		Link:    n.Payload.Link,
	}
	switch n.Payload.Kind {
	case notification.KindComment, notification.KindFeedback, notification.KindMention:
		item.MessageHTML = markdownHTML(mentionsAsAddresses(item.Message))
	case notification.KindReviewQueue:
		item.Body = reviewQueueBody(n.Payload.Review)
		item.LinkText = reviewQueueLinkText
	case notification.KindApprovalQueue:
		item.Body = approvalQueueBody(n.Payload.Review)
		item.LinkText = approvalQueueLinkText
	case notification.KindScriptRun:
		// The failure detail moves from Message to Body: Message renders as a
		// quotation, and a backtrace is not something a colleague said.
		item.Body = scriptRunBody(n.Payload)
		item.Message = ""
	case notification.KindConnectionAuth:
		item.Body = connAuthBody(n.Payload.Connection)
		item.LinkText = connAuthLinkTextFor(n.Payload.Connection)
	case notification.KindAccessRequest:
		item.LinkText = "Approve or decline"
	case notification.KindApprovalRequest:
		item.LinkText = "Approve or deny"
	case notification.KindApprovalDecision:
		item.Body, item.Message = item.Message, ""
		if item.Link != "" {
			item.LinkText = "Open it"
		}
	case notification.KindAccessDecision:
		item.Body, item.Message = item.Message, ""
		if item.Link != "" {
			item.LinkText = "Open it"
		}
	case notification.KindVerificationExpiring:
		item.Body, item.Message = item.Message, ""
		if item.Link != "" {
			item.LinkText = "Open the asset"
		}
	case notification.KindAddressAdded:
		item.Body, item.Message = addressAddedBody(n.Payload), ""
	case notification.KindVendorLibraryUntrusted:
		item.Body, item.Message = vendorUntrustedBody(n.Payload), ""
		if item.Link != "" {
			item.LinkText = "Open the automation"
		}
	case notification.KindFeedbackReceived:
		item.Body = feedbackReceivedBody
		item.Message = ""
		if item.Link != "" {
			item.LinkText = "Open the thread"
		}
	case notification.KindThreadStatus:
		item.Message = ""
		if item.Link != "" {
			item.LinkText = "Open the thread"
		}
	case notification.KindValidationRequest:
		item.Body, item.Message = validationRequestBody, ""
		if item.Link != "" {
			item.LinkText = "Validate"
		}
	case notification.KindMessage:
		item.Body = messageBody(n.Payload, channelBody(n.Payload))
		item.BodyHTML = markdownHTML(item.Body)
		item.Message = ""
		if item.Link != "" {
			item.LinkText = messageLinkText(n.Payload)
		}
	case notification.KindChannel, notification.KindAlert:
		item.Body = channelBody(n.Payload)
		item.BodyHTML = markdownHTML(item.Body)
		item.Message = ""
		if item.Link != "" {
			item.LinkText = channelLinkText
		}
	}
	return item
}

// feedbackReceivedBody is what the author of a General post is told (#2603).
// It never names who was told.
const feedbackReceivedBody = "Your post to the General channel was sent to the people who handle feedback. " +
	"You'll get an email when someone replies."

// validationRequestBody is what the author of feedback is asked (#2908).
const validationRequestBody = "Open the thread and say whether it was resolved correctly. " +
	"Disputing it reopens the thread."

// threadStatusSubject is the line a status change is told in (#2908): the
// change, and whose feedback it was.
func threadStatusSubject(p notification.Payload) string {
	whose := "the feedback"
	if p.Yours {
		whose = "your feedback"
	}
	switch p.Status {
	case "resolved":
		return fmt.Sprintf("%s resolved %s on %q", p.Actor, whose, p.ItemTitle)
	case "open":
		return fmt.Sprintf("%s reopened %s on %q", p.Actor, whose, p.ItemTitle)
	case "wont_fix":
		return fmt.Sprintf("%s marked %s on %q Won't fix", p.Actor, whose, p.ItemTitle)
	case "answered":
		return fmt.Sprintf("%s marked %s on %q Answered", p.Actor, whose, p.ItemTitle)
	case "acknowledged":
		return fmt.Sprintf("%s marked %s on %q Acknowledged", p.Actor, whose, p.ItemTitle)
	}
	return fmt.Sprintf("%s changed the status of %s on %q", p.Actor, whose, p.ItemTitle)
}

// addressAddedBody is what a person is told when an administrator adds an
// address to their account (#2883).
func addressAddedBody(p notification.Payload) string {
	return fmt.Sprintf("%s, an administrator, added %s to your account on %s.\n\n"+
		"Signing in through that address now opens your account: everything you own, everything shared with you, and your personas.\n\n"+
		"If you don't recognize this address, tell your administrator. They can remove it from Admin > Users.",
		p.Actor, p.ItemTitle, p.Message)
}

// Subject returns the one-line summary of a single notification: the subject
// its email carries, and the same line the admin monitoring tab and a user's
// own notification history show for the row.
//
// Those surfaces read it from here rather than composing their own so a
// reader comparing a queue row against the mail they received sees one
// sentence, not two spellings of it.
func Subject(n notification.Notification) string { return subjectFor(n) }

// Excerpt returns what a person's Inbox row quotes from the email (#2906):
// the message it quotes, else the start of what it says, cut to
// maxExcerptRunes at a word.
func Excerpt(n notification.Notification) string {
	if n.Payload.Kind == notification.KindMessage {
		// The line saying who sent it is in the row's own words already.
		return cutExcerpt(strings.TrimSpace(channelBody(n.Payload)))
	}
	item := buildItem(n)
	text := item.Message
	if text == "" {
		text = item.Body
	}
	return cutExcerpt(strings.TrimSpace(text))
}

// maxExcerptRunes bounds an Inbox row's excerpt: about two lines.
const maxExcerptRunes = 240

// cutExcerpt cuts text to maxExcerptRunes, at the last space before the cut
// when there is one, and marks the cut.
func cutExcerpt(text string) string {
	runes := []rune(text)
	if len(runes) <= maxExcerptRunes {
		return text
	}
	cut := string(runes[:maxExcerptRunes])
	if i := strings.LastIndexAny(cut, " \n"); i > maxExcerptRunes/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " \n.,;:") + "…"
}

// sharedWith names who a share was addressed to: "you", or the persona the
// recipient is in (#2906).
func sharedWith(p notification.Payload) string {
	if p.Persona != "" {
		return p.Persona
	}
	return "you"
}

// subjectFor returns the single-event subject/heading line.
func subjectFor(n notification.Notification) string {
	switch n.Payload.Kind {
	case notification.KindAsset, notification.KindCollection, notification.KindPrompt:
		return fmt.Sprintf("%s shared the %s %q with %s", n.Payload.Actor, n.Payload.Kind, n.Payload.ItemTitle, sharedWith(n.Payload))
	case notification.KindResource:
		return fmt.Sprintf("%s shared the file %q with %s", n.Payload.Actor, n.Payload.ItemTitle, sharedWith(n.Payload))
	case notification.KindSite:
		return fmt.Sprintf("%s shared the site %q with %s", n.Payload.Actor, n.Payload.ItemTitle, sharedWith(n.Payload))
	case notification.KindComment:
		return fmt.Sprintf("%s commented on %q", n.Payload.Actor, n.Payload.ItemTitle)
	case notification.KindFeedback:
		return fmt.Sprintf("%s left feedback on %q", n.Payload.Actor, n.Payload.ItemTitle)
	case notification.KindMention:
		return fmt.Sprintf("%s mentioned you on %q", n.Payload.Actor, n.Payload.ItemTitle)
	case notification.KindReviewQueue:
		return reviewQueueSubject(n.Payload.Review)
	case notification.KindApprovalQueue:
		return approvalQueueSubject(n.Payload.Review)
	case notification.KindScriptRun:
		return scriptRunSubject(n.Payload)
	case notification.KindConnectionAuth:
		return connAuthSubject(n.Payload.Connection)
	case notification.KindChannel, notification.KindAlert:
		return channelSubject(n.Payload)
	case notification.KindMessage:
		return messageSubject(n.Payload)
	case notification.KindAccessRequest:
		return fmt.Sprintf("%s asked for access to %q", n.Payload.Actor, n.Payload.ItemTitle)
	case notification.KindAccessDecision:
		return fmt.Sprintf("%s answered your request for access to %q", n.Payload.Actor, n.Payload.ItemTitle)
	case notification.KindApprovalRequest:
		return fmt.Sprintf("%s asked for approval of %s", n.Payload.Actor, n.Payload.ItemTitle)
	case notification.KindApprovalDecision:
		return fmt.Sprintf("%s decided your request for approval of %s", n.Payload.Actor, n.Payload.ItemTitle)
	case notification.KindFeedbackReceived:
		return fmt.Sprintf("Your feedback was received: %q", n.Payload.ItemTitle)
	case notification.KindThreadStatus:
		return threadStatusSubject(n.Payload)
	case notification.KindValidationRequest:
		return fmt.Sprintf("%s asks you to validate your feedback on %q", n.Payload.Actor, n.Payload.ItemTitle)
	case notification.KindVerificationExpiring:
		return fmt.Sprintf("The verification of %q expires soon", n.Payload.ItemTitle)
	case notification.KindAddressAdded:
		return "An address was added to your account"
	case notification.KindVendorLibraryUntrusted:
		return fmt.Sprintf("The %s catalog is no longer trusted", n.Payload.ItemTitle)
	default:
		return neutralSubject(n.Payload)
	}
}

// vendorUntrustedBody tells an owner what an untrusted catalog means for the
// automations of theirs that load its libraries.
func vendorUntrustedBody(p notification.Payload) string {
	return fmt.Sprintf("No connection of the %s catalog is trusted now. These automations of yours load its "+
		"libraries: %s. They keep running the versions they load, and none can load a newer version until a "+
		"connection is trusted again.", p.ItemTitle, p.Message)
}

// neutralSubject is the line a kind with no sentence of its own is given
// (#2876): it names the item and the kind, and claims nothing about what
// happened. It was the comment sentence, so a site share read "alice
// commented on ...". TestSubject_EveryKindHasItsOwnSentence fails on a
// declared kind that reaches it.
func neutralSubject(p notification.Payload) string {
	if p.ItemTitle == "" {
		return fmt.Sprintf("A notification (%s)", p.Kind)
	}
	return fmt.Sprintf("A notification about %q (%s)", p.ItemTitle, p.Kind)
}

// joinURL joins a base URL and a path without doubling slashes. An empty
// base yields an empty string so templates can omit the link.
func joinURL(base, path string) string {
	if base == "" {
		return ""
	}
	return strings.TrimSuffix(base, "/") + path
}
