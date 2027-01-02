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
	"io/fs"
	"strings"
	texttemplate "text/template"
	"time"
	"unicode"

	"github.com/txn2/mcp-data-platform/internal/emailframe"
	"github.com/txn2/mcp-data-platform/internal/timewords"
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
	// Zone is the time zone times are written in; nil is UTC. Daily is when the
	// daily emails are sent.
	Zone  *time.Location
	Daily notification.DailyAt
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
	To string
	// Person is the name of whoever did what the email is about, "" for one
	// nobody did or without a name, and Brand the deployment's. See SenderName.
	Person, Brand string
	Subject       string
	HTML          string
	Text          string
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
	branding  Branding
	directory Directory
	html      *emailframe.Frame
	text      *texttemplate.Template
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

// Directory is what an email looks up when it is written, once for a batch.
type Directory struct {
	// People gives the name of each address that has an account, "" for one
	// without a name, and leaves out an address that has none. Nil when they
	// could not be read.
	People func(addresses []string) map[string]string
	// Gone lists which of the items were deleted, by kind and id.
	Gone func(items []notification.About) []notification.About
}

// SetDirectory installs the lookups. Without them an email names people by
// their addresses.
func (r *Renderer) SetDirectory(d Directory) { r.directory = d }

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

// now is the clock an email's "today" is read from.
var now = time.Now

// Render renders one email covering the given notifications: one as its own
// email, several as the daily email. All of them must have one recipient.
func (r *Renderer) Render(ns []notification.Notification) (*Email, error) {
	if len(ns) == 0 {
		return nil, errors.New("rendering email: no notifications")
	}
	var l letter
	if len(ns) == 1 && !ns[0].Digest {
		l = r.single(ns[0])
	} else {
		l = dailyLetter(ns, r.factsOf(ns), joinURL(r.branding.BaseURL, inboxPath))
	}
	email, err := r.execute(l, r.closing(ns))
	if err != nil {
		return nil, err
	}
	applyReplyTo(email, ns)
	return email, nil
}

// single is the letter of one notification, with its link and its sender.
func (r *Renderer) single(n notification.Notification) letter {
	f := r.factsOf([]notification.Notification{n})
	l := compose(n, f)
	l.Link = n.Payload.Link
	if l.From == "" {
		l.From = f.name(l.Person)
	}
	l.shorten()
	return l
}

// factsOf looks up what a batch's words depend on.
func (r *Renderer) factsOf(ns []notification.Notification) facts {
	f := facts{zone: r.branding.Zone, now: now(), help: r.branding.SupportContact}
	if r.directory.People != nil {
		f.people = r.directory.People(people(ns))
	}
	if about := items(ns); r.directory.Gone != nil && len(ns) > 1 && len(about) > 0 {
		f.gone = map[string]bool{}
		for _, a := range r.directory.Gone(about) {
			f.gone[a.Kind+":"+a.ID] = true
		}
	}
	return f
}

// The portal pages an email leads to.
const (
	inboxPath    = "/portal/feedback#notifications"
	settingsPath = "/portal/settings"
)

// closing is how an email ends: to whom it goes, why it came, and where its
// reader stops it. An email made only of delivery-list rows (#2743) has no
// link that stops it, and so no List-Unsubscribe headers: its recipients'
// preferences do not apply, and an unsubscribe that a mail program acted on
// would stop a data feed while the sender saw it accepted.
type closing struct {
	To, Why            string
	PrefsURL, UnsubURL string
	// StopWords are the words of UnsubURL's link, when it stands alone.
	StopWords string
}

func (r *Renderer) closing(ns []notification.Notification) closing {
	c := closing{To: ns[0].Recipient}
	f := facts{}
	if r.directory.People != nil {
		f.people = r.directory.People([]string{c.To})
	}
	stranger := f.stranger(c.To)
	c.Why = r.why(ns, stranger)
	if deliveryList(ns) || ns[0].Category == notification.CategoryAccount {
		return c
	}
	if !stranger {
		c.PrefsURL = joinURL(r.branding.BaseURL, settingsPath)
	}
	if r.unsubURL != nil {
		c.UnsubURL = r.unsubURL(c.To, oneCategory(ns))
	}
	return c
}

// settingNames are what the notification settings call each category.
var settingNames = map[string]string{
	notification.CategoryShare: "Shares", notification.CategoryComment: "Feedback", notification.CategoryMention: "Mentions",
	notification.CategoryChat:     "Chats",
	notification.CategoryAssigned: "Assigned to you", notification.CategoryBudget: "Budgets and goals",
	notification.CategoryApproval: "Approvals", notification.CategoryAlert: "Alerts", notification.CategoryScriptRun: "Automations",
	notification.CategoryConnectionAuth: "Connections", notification.CategoryReviewQueue: "Knowledge review",
	notification.CategoryVerification: "Verification", notification.CategoryChannel: "Channels", notification.CategoryMessage: "Messages",
}

// why says why the reader gets this email.
func (r *Renderer) why(ns []notification.Notification, stranger bool) string {
	n := ns[0]
	switch {
	case deliveryList(ns):
		tell := "To be removed from the list, contact the organization that sends it."
		if r.branding.SupportContact != "" {
			tell = "To be removed from the list, write to " + r.branding.SupportContact + "."
		}
		return "You are receiving this email because your address is on the distribution list of this report. " + tell
	case n.Category == notification.CategoryAccount:
		return "Emails about your account security cannot be turned off."
	case oneChannel(ns) != "":
		return "You are receiving this email because an administrator added your address to the channel " + n.Channel + "."
	case len(ns) > 1 || n.Digest:
		why := "You are receiving this daily summary at about " + r.dailyHour() + " because you selected daily emails"
		if stranger {
			return why + "."
		}
		return why + " in your notification settings."
	case stranger:
		return "You are receiving this email because someone shared an item with this address."
	}
	name := settingNames[n.Category]
	if name == "" {
		return "You are receiving this email because of your notification settings."
	}
	return "You are receiving this email because " + quoted(name) + " is turned on in your notification settings."
}

// dailyHour is the hour daily emails are sent, on the clock of the emails.
func (r *Renderer) dailyHour() string {
	return timewords.Clock(r.branding.Daily.Next(now()), r.branding.Zone)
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

// execute writes both parts of an email. It is the one place the logo, the
// branding and the Reply-To are applied, so every email carries them alike.
func (r *Renderer) execute(l letter, c closing) (*Email, error) {
	b := r.branding
	if l.Link == "" {
		l.Button = ""
	}
	logo := ""
	if len(b.LogoPNG) > 0 {
		logo = LogoContentID
	}
	framed := emailframe.Email{
		Subject: l.Subject, Pre: cut(l.Pre, preLength), Name: b.Name, URL: b.BaseURL, LogoCID: logo,
		Why: c.Why, PrefsURL: c.PrefsURL, UnsubURL: c.UnsubURL, StopWords: c.StopWords,
		TermsURL: b.TermsURL, PrivacyURL: b.PrivacyURL,
		About: b.AboutText, Help: b.SupportContact, RunBy: b.ImplementorName, RunByURL: b.ImplementorURL, Body: l,
	}
	var htmlBuf, textBuf strings.Builder
	if err := r.html.Execute(&htmlBuf, framed); err != nil {
		return nil, fmt.Errorf("rendering html email: %w", err)
	}
	if err := r.text.Execute(&textBuf, framed); err != nil {
		return nil, fmt.Errorf("rendering text email: %w", err)
	}
	// The link that stops other emails from a one-time link's is for a person
	// to press. A mail program is not told of it.
	unsub := c.UnsubURL
	if c.StopWords != "" {
		unsub = ""
	}
	return &Email{
		To: c.To, Person: l.From, Brand: b.Name, Subject: l.Subject, HTML: htmlBuf.String(), Text: strings.TrimSpace(textBuf.String()) + "\n",
		LogoPNG: b.LogoPNG, UnsubURL: unsub, ReplyTo: b.ReplyTo,
	}, nil
}

// senderName is how much of a person's name the sender's carries.
const senderName = 80

// SenderName is the name an email is from: "Lena Fischer via Data Platform",
// or the deployment's alone. configured is the name an administrator set for
// the mail server, in place of the deployment's. A person writes their own
// name, so what could end the name in the header, or look like another address,
// is taken out.
func (e Email) SenderName(configured string) string {
	return sender(e.Person, firstOf(configured, e.Brand))
}

func sender(person, brand string) string {
	person = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`"\<>@,;:`, r) {
			return ' '
		}
		return r
	}, person)
	person = cut(oneLine(person), senderName)
	switch {
	case person == "":
		return brand
	case brand == "":
		return person
	}
	return person + " via " + brand
}

// RenderTest renders the email an administrator checks the mail settings
// with.
func (r *Renderer) RenderTest(to string) (*Email, error) {
	const works = "Your email settings are working"
	return r.execute(letter{
		Subject: "Test email from " + cut(r.branding.Name, shorterName), Pre: works + ".", Heading: works,
		Paras: []para{say("This is a test email sent by an administrator. No action is needed.")},
	}, closing{To: to, Why: "You are receiving this email because an administrator sent a test to this address."})
}

// writers are the words of each kind.
var writers = map[string]func(notification.Notification, facts) letter{
	notification.KindAsset: shareLetter, notification.KindCollection: shareLetter, notification.KindPrompt: shareLetter,
	notification.KindResource: shareLetter, notification.KindSite: shareLetter,
	notification.KindComment: writtenLetter, notification.KindFeedback: writtenLetter, notification.KindMention: writtenLetter,
	notification.KindFeedbackReceived: receivedLetter, notification.KindThreadStatus: statusLetter,
	notification.KindValidationRequest: checkLetter, notification.KindValidationAnswer: checkedLetter,
	notification.KindApprovalRequest: approvalLetter, notification.KindApprovalDecision: approvedLetter,
	notification.KindRequestHanded: handedLetter, notification.KindRequestReminder: reminderLetter,
	notification.KindApprovalQueue: approvalsLetter, notification.KindReviewQueue: insightsLetter,
	notification.KindAccessRequest: accessLetter, notification.KindAccessDecision: admittedLetter,
	notification.KindInsightDecision: insightLetter, notification.KindVerificationExpiring: verifyLetter,
	notification.KindAssetGone: goneLetter, notification.KindAddressAdded: addressLetter, notification.KindBudget: budgetLetter,
	notification.KindAssigned:               assignedLetter,
	notification.KindChat:                   chatLetter,
	notification.KindVendorLibraryUntrusted: libraryLetter, notification.KindScriptRun: runLetter,
	notification.KindConnectionAuth: connectionLetter, notification.KindMessage: messageLetter,
	notification.KindChannel: documentLetter, notification.KindAlert: documentLetter,
}

// compose writes the letter of one notification.
func compose(n notification.Notification, f facts) letter {
	write, known := writers[n.Payload.Kind]
	if !known {
		write = neutralLetter
	}
	return write(n, f)
}

// neutralLetter is a kind this build does not know, from a newer one (#2876).
// It names the item and claims nothing about what happened.
// TestSubject_EveryKindHasItsOwnSentence fails on a declared kind that
// reaches it.
func neutralLetter(n notification.Notification, _ facts) letter {
	p := n.Payload
	subject := "Update: " + titled(p.ItemTitle, subjectName)
	if p.ItemTitle == "" {
		subject = "Portal update"
	}
	l := letter{Subject: subject, Heading: subject, Button: openIt}
	if p.Message != "" {
		l.Paras = []para{say(p.Message)}
	}
	return l
}

// Subject returns the one line a notification is told in: the subject of its
// email, with the address of whoever did it in place of their name. The
// administrator's list of deliveries and the Inbox show the same line, so that
// a reader comparing them with the email they got sees one sentence.
func Subject(n notification.Notification) string { return subjectOf(n, facts{now: now()}) }

func subjectOf(n notification.Notification, f facts) string {
	l := compose(n, f)
	if n.Payload.Kind == notification.KindMessage {
		return l.Line
	}
	return l.Subject
}

// Excerpt returns what a person's Inbox row quotes from the email (#2906):
// what a person wrote, else the start of what it says.
func Excerpt(n notification.Notification) string { return excerptOf(n, facts{now: now()}) }

func excerptOf(n notification.Notification, f facts) string {
	l := compose(n, f)
	text := firstOf(l.Quote, l.Body)
	if n.Payload.Kind == notification.KindAssigned {
		text = l.Extra
	}
	if n.Payload.Kind == notification.KindChat {
		return howManyIn(n.Payload.Chat)
	}
	if text == "" && !written(n.Payload.Kind) && !shares(n.Payload.Kind) {
		text = l.plainWords()
	}
	return cut(strings.TrimSpace(text), quoteLength)
}

// howManyIn is how many messages a notification of a chat is about, where it is more
// than the one it names. That they are not read is true in an email and not in a list,
// which keeps the row once they are (#3768).
func howManyIn(c *notification.ChatNews) string {
	if c == nil || c.Messages < 2 {
		return ""
	}
	return count(c.Messages, "message")
}

// Alert is how a computer shows a notification (#3752): the line the Inbox tells it
// in, with the name of who did it, and what it quotes. Without the message it is
// only who wrote, or for what nobody did what the settings call its type: the name
// of an item says as much as a message can. The app shows alertTitle characters of a
// title and more of a text than an excerpt has.
func Alert(n notification.Notification, names map[string]string, message bool) (title, body string) {
	f := facts{now: now(), people: names}
	switch {
	case message:
		title, body = subjectOf(n, f), oneLine(excerptOf(n, f))
	case n.Payload.Actor == "":
		title = settingNames[n.Category]
	default:
		title = f.who(n.Payload.Actor)
	}
	return cut(oneLine(title), alertTitle-1), body
}

func shares(kind string) bool { return nouns[kind] != "" }

// joinURL joins a base URL and a path without doubling slashes. An empty
// base yields an empty string so templates can omit the link.
func joinURL(base, path string) string {
	if base == "" {
		return ""
	}
	return strings.TrimSuffix(base, "/") + path
}
