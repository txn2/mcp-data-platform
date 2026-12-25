package notifylayer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/notification/notifypeople"
	"github.com/txn2/mcp-data-platform/internal/platform/personfind"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// kindPeople is the kind a message to people answers with, beside the kinds
// of channel.
const kindPeople = "people"

// peopleLookups bounds the directory and access reads of one message made at
// once.
const peopleLookups = 8

// Directory is the people a message may name (#3044): the user directory,
// without anyone set to No access, where an address a person also signs in
// with finds the person.
type Directory interface {
	personfind.Directory
	Get(ctx context.Context, email string) (*user.User, error)
}

// recipientResult is one person a message reached.
type recipientResult struct {
	Person string `json:"person"`
	// Email is how they chose to be emailed messages: immediate, daily or
	// off. It is in their Inbox whichever it is.
	Email string `json:"email"`
	// Access is held when they could already open the published asset, and
	// given when this publish gave them view access.
	Access string `json:"access,omitempty"`
}

// parsePeople reads the people parameter in any of its JSON forms: one
// string, a list of strings, or a string holding a JSON list. given is false
// when the call names no people at all.
func parsePeople(raw any) (names []string, given bool, err error) {
	switch v := raw.(type) {
	case nil:
		return nil, false, nil
	case string:
		text := strings.TrimSpace(v)
		if text == "" {
			return nil, false, nil
		}
		if !strings.HasPrefix(text, "[") {
			return []string{text}, true, nil
		}
		var list []any
		if err := json.Unmarshal([]byte(text), &list); err != nil {
			return nil, true, errors.New(`people is not a JSON list; pass a list such as ["dana@example.com", "Sam Lee"]`)
		}
		return peopleList(list)
	case []any:
		return peopleList(v)
	default:
		return nil, true, errors.New("people must be one address or name, or a list of them")
	}
}

// peopleList reads a list of addresses and names.
func peopleList(list []any) (names []string, toPeople bool, err error) {
	if len(list) == 0 {
		return nil, true, errors.New("people names nobody")
	}
	if len(list) > notifypeople.MaxPerMessage {
		return nil, true, fmt.Errorf("a message names at most %d people, not %d", notifypeople.MaxPerMessage, len(list))
	}
	names = make([]string, 0, len(list))
	for i, entry := range list {
		name, ok := entry.(string)
		if name = strings.TrimSpace(name); !ok || name == "" {
			return nil, true, fmt.Errorf("entry %d of people is not an address or a name", i+1)
		}
		names = append(names, name)
	}
	return names, true, nil
}

// peopleOf reads who a send or a publish is to. toPeople reports a call that
// names people, which names no channel.
func peopleOf(input notifyInput) (names []string, toPeople bool, err error) {
	names, toPeople, err = parsePeople(input.People)
	if err != nil {
		return nil, toPeople, err
	}
	if toPeople && strings.TrimSpace(input.Channel) != "" {
		return nil, true, errors.New("name a channel or people, not both")
	}
	if !toPeople && strings.TrimSpace(input.Channel) == "" {
		return nil, false, errors.New("name a channel, as action=list reports it, or people, by address or name")
	}
	return names, toPeople, nil
}

// refuseChannelFields refuses the parameters only a channel reads, so a
// caller is never left thinking one of them did something.
func refuseChannelFields(input notifyInput) error {
	for _, f := range []struct {
		name string
		set  bool
	}{
		{"target", strings.TrimSpace(input.Target) != ""},
		{"data", input.Data != nil},
		{"reply_to", strings.TrimSpace(input.ReplyTo) != ""},
		{"expires_in", strings.TrimSpace(input.ExpiresIn) != ""},
	} {
		if f.set {
			return fmt.Errorf("remove %s: it applies to a channel, not to people", f.name)
		}
	}
	return nil
}

// sender is who a message to people is from.
type sender struct {
	address, name string
	// script and automation are the sending automation's id and name, empty
	// for a message sent from a session.
	script, automation string
}

// mayMessage refuses a caller who may not message people, and answers who the
// message is from.
func (h *Handle) mayMessage(ctx context.Context, c caller) (sender, error) {
	if h.cfg.Directory == nil {
		return sender{}, errors.New("this deployment has no user directory to find people in")
	}
	if !c.unrestricted && (h.cfg.MessagingAllowed == nil || !h.cfg.MessagingAllowed(c.persona)) {
		return sender{}, errors.New("messaging people is not available to your persona; " +
			"an administrator turns on Messages to people for it under Admin > Personas")
	}
	return h.senderOf(ctx, c)
}

// senderOf is the person a message is from: the one signed in, or the one an
// automation acts for, so a message never arrives without somebody's name.
func (h *Handle) senderOf(ctx context.Context, c caller) (sender, error) {
	from := sender{address: notification.NormalizeAddress(c.ownerEmail())}
	if !strings.Contains(from.address, "@") || !notification.Deliverable(from.address) {
		return sender{}, errors.New("a message to people is from a person, and this session is not signed in as one")
	}
	if p, err := h.cfg.Directory.Get(ctx, from.address); err == nil && p != nil {
		from.address = notification.NormalizeAddress(p.Email)
		if name := personfind.Name(*p); name != p.Email {
			from.name = name
		}
	}
	if p, ok := producedby.From(ctx); ok && p.Kind == producedby.KindScript {
		from.script, from.automation = p.ID, p.Label
	}
	return from, nil
}

// resolvePeople turns what the caller typed into people of the directory. One
// entry that is nobody, or could be several people, refuses the whole call,
// so a message reaches everyone it names or no one.
func (h *Handle) resolvePeople(ctx context.Context, names []string, from sender) ([]string, error) {
	found := make([]string, len(names))
	err := each(ctx, len(names), func(ctx context.Context, i int) error {
		addr, err := h.resolvePerson(ctx, names[i], from)
		found[i] = addr
		return err
	})
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(found))
	for _, addr := range found {
		if !seen[addr] {
			seen[addr] = true
			out = append(out, addr)
		}
	}
	return out, nil
}

// resolvePerson finds one person by address or by name. The sender is always
// somebody, whether or not the directory has recorded them yet.
func (h *Handle) resolvePerson(ctx context.Context, name string, from sender) (string, error) {
	addr, err := portaldomain.ParseEmail(name)
	if err != nil {
		return h.personNamed(ctx, name)
	}
	if notification.NormalizeAddress(addr) == from.address {
		return from.address, nil
	}
	p, err := h.cfg.Directory.Get(ctx, addr)
	if errors.Is(err, user.ErrNotFound) || (err == nil && p == nil) {
		return "", nobodyNamed(name)
	}
	if err != nil {
		return "", fmt.Errorf("looking up %q in the user directory failed; nobody was sent this", name)
	}
	return mailbox(p.Email, name)
}

// personNamed finds the one person a name matches.
func (h *Handle) personNamed(ctx context.Context, name string) (string, error) {
	p, err := personfind.One(ctx, h.cfg.Directory, name)
	var unclear *personfind.UnclearError
	switch {
	case err == nil:
		return mailbox(p.Email, name)
	case errors.Is(err, personfind.ErrNobody):
		return "", nobodyNamed(name)
	case errors.As(err, &unclear):
		return "", fmt.Errorf("nobody was sent this: %w", unclear)
	default:
		return "", fmt.Errorf("looking up %q in the user directory failed; nobody was sent this", name)
	}
}

// mailbox is a person's address, refused when mail cannot be sent to it.
func mailbox(addr, name string) (string, error) {
	if addr = notification.NormalizeAddress(addr); !notification.Deliverable(addr) {
		return "", nobodyNamed(name)
	}
	return addr, nil
}

// nobodyNamed is the refusal for an entry that is no one a message can be
// sent to. A person set to No access is refused in the same words, so the
// answer does not say who is.
//
// It names where each kind of mail goes (#3576): an application's or a site's
// own users through that application's email service, and a fixed list of
// people who run the work through an email channel.
func nobodyNamed(name string) error {
	return notAPlatformUserError{fmt.Sprintf("nobody in the user directory matches %q, so nobody was sent this. "+
		"notify reaches people who use this platform; it does not send to an application's or a site's own users. "+
		"Send those through an api connection to the application's email service: %s shows how. "+
		"For a fixed list of people who run the work and have no account here, such as a site's owner, "+
		"an administrator can add an email channel", name, customerMailPage)}
}

// customerMailPage is the built-in page that shows how an application mails
// its own users.
const customerMailPage = refscheme.KnowledgePage + "platform-application-email"

// notAPlatformUserError is a message to someone who does not use this
// platform, refused under a code the feedback prompts leave alone.
type notAPlatformUserError struct{ msg string }

func (e notAPlatformUserError) Error() string { return e.msg }

// each runs fn for 0..n-1, a few at a time, and returns the first failure.
func each(ctx context.Context, n int, fn func(ctx context.Context, i int) error) error {
	group, gctx := errgroup.WithContext(ctx)
	group.SetLimit(peopleLookups)
	for i := range n {
		group.Go(func() error { return fn(gctx, i) })
	}
	return group.Wait() //nolint:wrapcheck // fn's own message is the caller's answer
}

// sendToPeople sends a message the caller composed to people by name.
func (h *Handle) sendToPeople(ctx context.Context, input notifyInput, names []string) (*mcp.CallToolResult, any, error) {
	c := h.resolveCaller(ctx)
	from, err := h.mayMessage(ctx, c)
	if err != nil {
		return refused(err)
	}
	if err := refuseChannelFields(input); err != nil {
		return refused(err)
	}
	if strings.TrimSpace(input.Access) != "" {
		return refused(errors.New("access applies to action=publish"))
	}
	doc := notification.Document{
		Title: strings.TrimSpace(input.Title),
		Body:  input.Body,
		Link:  strings.TrimSpace(input.Link),
		Key:   strings.TrimSpace(input.Key),
	}
	if len(input.Attachments) > 0 && !h.sharingAllowed(c) {
		return refused(errors.New("sharing is not available to your persona, so a message to people cannot carry a file"))
	}
	if err := h.attach(ctx, &doc, input.Attachments, c); err != nil {
		return refused(err)
	}
	stamp(ctx, &doc, notification.DocumentScriptFinding, notification.DocumentNotifySent)
	people, err := h.resolvePeople(ctx, names, from)
	if err != nil {
		return refused(err)
	}
	send := notifypeople.Send{Document: doc}
	for _, addr := range people {
		send.To = append(send.To, notifypeople.To{Address: addr})
	}
	result, err := h.enqueuePeople(ctx, send, from, input.RepeatAfter)
	if err != nil {
		return refused(err)
	}
	return toolkit.JSONResult(result), nil, nil
}

// enqueuePeople writes the message's rows and says what became of it.
func (h *Handle) enqueuePeople(ctx context.Context, send notifypeople.Send, from sender, repeatAfter string) (sendResult, error) {
	window, err := parseRepeatAfter(repeatAfter)
	if err != nil {
		return sendResult{}, err
	}
	send.Sender, send.SenderName = from.address, from.name
	send.Script, send.Automation = from.script, from.automation
	send.RepeatAfter, send.PerHour = window, h.cfg.PeoplePerHour
	res, err := notifypeople.Notify(ctx, h.cfg.Enqueuer, send)
	if err != nil {
		return sendResult{}, err
	}
	out := sendResult{
		Kind: kindPeople, Queued: len(res.Sent), Suppressed: res.Suppressed, Link: send.Document.Link,
		NotSent: res.NotSent, Detail: peopleDetail(send.Document.Key, res),
	}
	for _, p := range res.Sent {
		out.Recipients = append(out.Recipients, recipientResult{Person: p.Person, Email: p.Email, Access: p.Access})
	}
	return out, nil
}

// peopleDetail says what became of a message to people.
func peopleDetail(key string, res notifypeople.Result) string {
	var detail string
	switch {
	case res.Suppressed:
		return fmt.Sprintf("not sent: a message with key %q went out inside its repeat window; "+
			"it was counted, and the next one with this key states how many were held back", key)
	case res.RateLimited:
		return "nobody was sent this: this session has sent too many messages in the last minute"
	case res.Unavailable:
		return "nobody was sent this: this deployment has no notification delivery"
	case len(res.Sent) == 0:
		detail = "nobody was sent this"
	default:
		detail = fmt.Sprintf("sent to %d %s: it is in each one's Inbox, and emailed as each chose",
			len(res.Sent), plural(len(res.Sent), "person", "people"))
	}
	parts := []string{detail}
	for _, n := range res.NotSent {
		parts = append(parts, fmt.Sprintf("not sent to %s: %s", n.Person, n.Reason))
	}
	return strings.Join(parts, "; ")
}

// refused answers a call with why it was refused.
func refused(err error) (*mcp.CallToolResult, any, error) {
	if _, ok := errors.AsType[notAPlatformUserError](err); ok {
		return middleware.BuildErrorResult(middleware.NewToolError(
			notifypeople.CodeNotAPlatformUser, middleware.ErrCategoryToolError, "notify: "+err.Error(), "")), nil, nil
	}
	return toolkit.ErrorResult("notify: " + err.Error()), nil, nil
}
