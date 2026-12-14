// Package scriptnotify reads a managed script's platform.notify and
// platform.publish arguments into the notify tool call each one issues.
//
// It holds only the reading: what each argument may be, and the payload it
// becomes. Issuing the call -- admission, the write barrier in a draft, the
// funnel every host call goes through, recording what was posted -- stays in
// internal/platform/scriptrun with the rest of the host. The two bindings'
// arguments grew past what that package's size budget had room for, and
// nothing in them needs a run.
package scriptnotify

import (
	"fmt"
	"strings"

	"go.starlark.net/starlark"

	"github.com/txn2/mcp-data-platform/internal/platform/starlarkconv"
)

// Tool is the platform tool both bindings issue. It is named here rather than
// imported from internal/platform/notifylayer because the host reaches every
// tool by name through one funnel and imports none of them.
const Tool = "notify"

// notify actions, as the tool's schema names them.
const (
	actionSend = "send"
	// ActionPublish posts an asset.
	ActionPublish = "publish"
)

// keyChannel and keyPeople are the payload keys naming who a message is for,
// in both actions: a channel, or people by address or name (#3044).
const (
	keyChannel = "channel"
	keyPeople  = "people"
)

// addressee puts who a message is for on a payload: the channel, or the
// people, exactly one of them. example is the call the refusal shows.
func addressee(b *starlark.Builtin, payload map[string]any, channel string, people starlark.Value, example string) error {
	if !named(people) {
		if channel == "" {
			return fmt.Errorf("in %s: channel is empty; name the channel, as %s(channel=\"ops\", %s), or people=[...] to reach people by address or name",
				b.Name(), b.Name(), example)
		}
		payload[keyChannel] = channel
		return nil
	}
	if channel != "" {
		return fmt.Errorf("in %s: name a channel or people, not both", b.Name())
	}
	switch people.(type) {
	case starlark.String, *starlark.List, starlark.Tuple:
	default:
		return fmt.Errorf("in %s: people must be one address or name, or a list of them, not %s", b.Name(), people.Type())
	}
	value, err := starlarkconv.FromStarlark(people)
	if err != nil {
		return fmt.Errorf("in %s: people must be strings: %w", b.Name(), err)
	}
	payload[keyPeople] = value
	return nil
}

// named reports whether a script passed people at all. An empty list is
// passed on, for the tool to refuse: a script whose list came out empty has
// to hear that nobody was told.
func named(people starlark.Value) bool {
	return people != nil && people != starlark.None
}

// To says who a notify payload is for, for a run's log and a comparison of
// two versions: the channel's name, or the people it names.
func To(payload map[string]any) string {
	if channel, _ := payload[keyChannel].(string); channel != "" {
		return channel
	}
	switch people := payload[keyPeople].(type) {
	case string:
		return people
	case []any:
		names := make([]string, 0, len(people))
		for _, p := range people {
			names = append(names, fmt.Sprint(p))
		}
		return strings.Join(names, ", ")
	}
	return ""
}

// options are the arguments the two bindings share: the suppression key, the
// window it is held for, and the chat channel of a bot channel a post goes to
// (#2241).
type options struct {
	key         string
	repeatAfter string
	target      string
}

// apply writes the shared arguments onto a payload, leaving out the ones the
// script did not give so the tool applies its defaults.
func (o options) apply(payload map[string]any) {
	if o.key != "" {
		payload["key"] = o.key
	}
	if o.repeatAfter != "" {
		payload["repeat_after"] = o.repeatAfter
	}
	if o.target != "" {
		payload["target"] = o.target
	}
}

// Send reads platform.notify(channel, title, body="", link=<the run's page>,
// data=None, key="", repeat_after="", attachments=None, target="",
// reply_to="", people=None) into a notify action=send call. people names the
// recipients in place of channel.
//
// reply_to is passed as the script gave it (#2903): the tool decides whether
// it is one plain address, so the recording a test asserts on holds the value
// the script sent, and a value a form visitor made unusable leaves the message
// sent with the reason in the answer rather than failing the run.
//
// runLink is the run's own page. It is the link when the script names none,
// so every post from a scheduled script leads back to the run that produced
// it: a monitor that posts a number without saying where the number came from
// is the thing people mute. link=None or link="" sends no link (#2743): an
// email read by people with no account, such as a data file sent to a
// client's own mailboxes, has nothing to open. A message to people carries no
// link unless the script names one: the run's page opens for the script's
// owner, not for the people it writes to.
func Send(b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple, runLink string) (map[string]any, error) {
	var (
		channel, title, body string
		replyTo              string
		linkArg              starlark.Value
		opts                 options
		data                 starlark.Value = starlark.None
		attachments          starlark.Value = starlark.None
		people               starlark.Value = starlark.None
	)
	if err := starlark.UnpackArgs(b.Name(), args, kwargs,
		"channel?", &channel, "title?", &title, "body?", &body, "link?", &linkArg, "data?", &data,
		"key?", &opts.key, "repeat_after?", &opts.repeatAfter, "attachments?", &attachments,
		"target?", &opts.target, "reply_to?", &replyTo, "people?", &people); err != nil {
		return nil, fmt.Errorf("in %s: %w", b.Name(), err)
	}
	payload := map[string]any{"action": actionSend}
	if err := addressee(b, payload, channel, people, `title="...", body="..."`); err != nil {
		return nil, err
	}
	if title == "" {
		return nil, fmt.Errorf("in %s: title is empty; a message needs a title", b.Name())
	}
	if named(people) {
		runLink = ""
	}
	link, err := linkOf(b, linkArg, runLink)
	if err != nil {
		return nil, err
	}
	payload["title"], payload["body"], payload["link"] = title, body, link
	opts.apply(payload)
	if replyTo != "" {
		payload["reply_to"] = replyTo
	}
	if err := applyFiles(b, payload, data, attachments); err != nil {
		return nil, err
	}
	return payload, nil
}

// applyFiles writes what a message carries beside its words: the data a
// webhook delivers, and the attachments.
func applyFiles(b *starlark.Builtin, payload map[string]any, data, attachments starlark.Value) error {
	if data != starlark.None {
		goData, err := starlarkconv.FromStarlark(data)
		if err != nil {
			return fmt.Errorf("in %s: data must be JSON-shaped (dicts, lists, strings, numbers, booleans, None): %w", b.Name(), err)
		}
		payload["data"] = goData
	}
	if attachments != starlark.None {
		list, err := attachmentList(b, attachments)
		if err != nil {
			return err
		}
		payload["attachments"] = list
	}
	return nil
}

// linkOf is the link a post carries: the run's page when the script names
// none, nothing for None or "", and the string it names otherwise.
func linkOf(b *starlark.Builtin, v starlark.Value, runLink string) (string, error) {
	switch v := v.(type) {
	case nil:
		return runLink, nil
	case starlark.NoneType:
		return "", nil
	case starlark.String:
		return string(v), nil
	default:
		return "", fmt.Errorf("in %s: link must be a string, or None to send no link; got %s", b.Name(), v.Type())
	}
}

// attachmentList reads the attachments argument: a list whose entries are
// strings (an asset id or a resource reference) or dicts naming asset_id or
// resource_id. The tool checks each entry; this checks only that the shape is
// a list the tool can be handed.
func attachmentList(b *starlark.Builtin, v starlark.Value) ([]any, error) {
	if _, ok := v.(*starlark.List); !ok {
		return nil, fmt.Errorf("in %s: attachments must be a list of asset ids, resource references, or dicts naming asset_id or resource_id, not %s", b.Name(), v.Type())
	}
	goValue, err := starlarkconv.FromStarlark(v)
	if err != nil {
		return nil, fmt.Errorf("in %s: attachments must be strings and dicts: %w", b.Name(), err)
	}
	list, _ := goValue.([]any)
	return list, nil
}

// Publish reads platform.publish(channel, name, message="", key="",
// repeat_after="", access="", expires_in="", target="", people=None) into a
// notify action=publish call. people names the recipients in place of channel.
//
// The asset is named the way platform.export named it when it wrote it, so a
// script that builds a report and publishes it says the same name twice rather
// than carrying an id between the two calls. access is who the posted link
// opens for (#2088); left out, the tool's default applies: signed_in for a
// channel, share for people.
func Publish(b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (map[string]any, error) {
	var (
		channel, name, message, access, expiresIn string
		opts                                      options
		people                                    starlark.Value = starlark.None
	)
	if err := starlark.UnpackArgs(b.Name(), args, kwargs,
		"channel?", &channel, "name?", &name, "message?", &message,
		"key?", &opts.key, "repeat_after?", &opts.repeatAfter,
		"access?", &access, "expires_in?", &expiresIn, "target?", &opts.target,
		"people?", &people); err != nil {
		return nil, fmt.Errorf("in %s: %w", b.Name(), err)
	}
	payload := map[string]any{"action": ActionPublish}
	if err := addressee(b, payload, channel, people, `name="Weekly report"`); err != nil {
		return nil, err
	}
	if name == "" {
		return nil, fmt.Errorf("in %s: name is empty; name the asset to publish, as the name platform.export saved it under", b.Name())
	}
	payload["asset"], payload["message"] = name, message
	if access != "" {
		payload["access"] = access
	}
	if expiresIn != "" {
		payload["expires_in"] = expiresIn
	}
	opts.apply(payload)
	return payload, nil
}
