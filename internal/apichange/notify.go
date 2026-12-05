package apichange

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/settingsjson"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// SettingsSection is the platform_settings section holding where change
// reports and upstream warnings are sent.
const SettingsSection = "api_changes"

// Settings is who change reports and warnings go to (#2909): people, each
// member of a persona, and notification channels; nobody by default.
type Settings struct {
	Recipients notification.Routing `json:"recipients"`
}

// SettingsInput is the write shape. A list left out keeps the stored one;
// an empty list clears it.
type SettingsInput struct {
	Recipients *notification.RoutingInput `json:"recipients,omitempty"`
}

// Apply returns stored with in written over it, or the reason in is
// invalid. Whether each persona and channel exists is checked by the route.
func (in SettingsInput) Apply(stored Settings) (Settings, error) {
	recipients, err := in.Recipients.Apply(stored.Recipients)
	if err != nil {
		return stored, err //nolint:wrapcheck // the message is the refusal the route answers with
	}
	return Settings{Recipients: recipients}, nil
}

// Sender posts a document to named channels and tells people
// (notifyalert.Sender).
type Sender interface {
	Send(ctx context.Context, names []string, key string, p notification.Payload) int
	Tell(ctx context.Context, to notification.Routing, p notification.Payload) int
}

// ChannelNotifier sends change reports and new warnings to the people,
// personas and channels the api_changes settings name. Nothing is sent while
// none are named.
type ChannelNotifier struct {
	Settings *settingsjson.Section[Settings]
	Sender   Sender
	// PortalBase is the portal's public address, for the link back.
	PortalBase string
}

// NewSettings is the api_changes section over db.
func NewSettings(db *sql.DB) *settingsjson.Section[Settings] {
	return settingsjson.New[Settings](db, SettingsSection)
}

// ReadSettings returns the stored settings, the defaults when none are.
func ReadSettings(ctx context.Context, s *settingsjson.Section[Settings]) (Settings, error) {
	stored, err := s.Get(ctx)
	if errors.Is(err, settingsjson.ErrNotFound) {
		return Settings{Recipients: notification.Routing{}.Normalized()}, nil
	}
	if err != nil {
		return Settings{}, fmt.Errorf("reading the api change settings: %w", err)
	}
	stored.Value.Recipients = stored.Value.Recipients.Normalized()
	return stored.Value, nil
}

// recipients is who the settings send to, and false when nobody is named or
// they cannot be read.
func (n *ChannelNotifier) recipients(ctx context.Context) (notification.Routing, bool) {
	if n == nil || n.Sender == nil || n.Settings == nil {
		return notification.Routing{}, false
	}
	s, err := ReadSettings(ctx, n.Settings)
	if err != nil {
		slog.WarnContext(ctx, "api changes: reading where to send", "error", logsan.SanitizeForLog(err.Error()))
		return notification.Routing{}, false
	}
	return s.Recipients, !s.Recipients.Empty()
}

// send posts p to to's channels under key and tells its people.
func (n *ChannelNotifier) send(ctx context.Context, to notification.Routing, key string, p notification.Payload) {
	n.Sender.Send(ctx, to.Channels, key, p)
	n.Sender.Tell(ctx, to, p)
}

// space separates the words of an operation line.
const space = " "

// maxNotified bounds the operations one message lists per section.
const maxNotified = 50

// Changed sends a change report.
func (n *ChannelNotifier) Changed(ctx context.Context, c Change) {
	to, ok := n.recipients(ctx)
	if !ok {
		return
	}
	title := changeTitle(c.Status) + c.CatalogID + "/" + c.SpecName
	link := n.portalLink("/portal/admin/api-catalogs")
	n.send(ctx, to, "api_change:"+c.ID, document(title, ChangeBody(c), link, notification.DocumentAPIChange))
}

// Warned sends a new upstream warning.
func (n *ChannelNotifier) Warned(ctx context.Context, w Warning) {
	to, ok := n.recipients(ctx)
	if !ok {
		return
	}
	title := "API upstream warning: " + w.Connection + " " + warningLabel(w.Kind)
	paragraphs := []string{fmt.Sprintf("%s on connection %s: %s", warningLabel(w.Kind), code(w.Connection), code(w.Operation))}
	if w.Detail != "" {
		paragraphs = append(paragraphs, code(w.Detail))
	}
	body := strings.Join(paragraphs, "\n\n")
	link := n.portalLink("/portal/admin/connections")
	n.send(ctx, to, "api_warning:"+w.Connection+":"+w.Operation+":"+w.Kind, document(title, body, link, notification.DocumentAPIWarning))
}

// Knowledge sends what a catalog's vendor knowledge check did (#2880): an
// update applied or waiting for review, or the catalog no longer trusted.
func (n *ChannelNotifier) Knowledge(ctx context.Context, key, catalogID, title, body string) {
	to, ok := n.recipients(ctx)
	if !ok {
		return
	}
	link := n.portalLink("/portal/admin/api-catalogs?catalog=" + url.QueryEscape(catalogID))
	n.send(ctx, to, key, document(title, body, link, notification.DocumentAPIChange))
}

// portalLink is the portal page at path on this deployment.
func (n *ChannelNotifier) portalLink(path string) string {
	return strings.TrimRight(n.PortalBase, "/") + path
}

func document(title, body, link, typ string) notification.Payload {
	return notification.Payload{
		Kind: notification.KindChannel, ItemTitle: title, Link: link,
		Document: &notification.Document{Title: title, Body: body, Link: link, Type: typ},
	}
}

// changeTitle opens a change report's title with what happened to the spec
// in use (#2876): every report read "API spec changed" although a held or
// reported change left the copy in use as it was.
func changeTitle(status string) string {
	switch status {
	case StatusApplied:
		return "API spec changed: "
	case StatusPending:
		return "API spec change waiting for review: "
	case StatusReported:
		return "API spec differs upstream, not applied: "
	default:
		return "API spec change (" + statusLabel(status) + "): "
	}
}

// warningLabel is a warning kind as a person reads it.
func warningLabel(kind string) string {
	switch kind {
	case WarningDeprecation:
		return "Deprecation"
	case WarningSunset:
		return "Sunset"
	case WarningRemoved:
		return "Removed"
	default:
		// A kind this build does not name is shown as it is, never as
		// another kind (#2876).
		return kind
	}
}

// statusLabel is a change status as a person reads it.
func statusLabel(status string) string {
	switch status {
	case StatusPending:
		return "Waiting for review"
	case StatusReported:
		return "Reported (the spec in use was not changed)"
	case StatusDiscarded:
		return "Discarded"
	case StatusApplied:
		return "Applied"
	case StatusSuperseded:
		return "Replaced by a newer change"
	default:
		return status
	}
}

// ChangeBody is a change report as markdown. Every value read from the spec
// or a caller is a code span, so none of it is read as markup.
func ChangeBody(c Change) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n%s\n", c.Report.Counts(), statusLabel(c.Status))
	section := func(name string, ops []Op) {
		if len(ops) == 0 {
			return
		}
		fmt.Fprintf(&b, "\n**%s**\n\n", name)
		for i, op := range ops {
			if i == maxNotified {
				fmt.Fprintf(&b, "- and %d more\n", len(ops)-maxNotified)
				break
			}
			fmt.Fprintf(&b, "- %s\n", opLine(op))
		}
	}
	section("Removed", c.Report.Removed)
	changed := make([]Op, 0, len(c.Report.Changed))
	for _, ch := range c.Report.Changed {
		op := ch.Op
		op.Summary = strings.Join(ch.Parts, ", ")
		changed = append(changed, op)
	}
	section("Changed", changed)
	section("Deprecated", c.Report.Deprecated)
	section("Added", c.Report.Added)
	return b.String()
}

// opLine is one operation, what changed in it, and what uses it.
func opLine(op Op) string {
	parts := []string{code(op.ID)}
	if addr := op.Method + space + op.Path; op.Method != "" && op.ID != addr {
		parts = append(parts, space, code(addr))
	}
	if op.Summary != "" {
		parts = append(parts, ": ", code(op.Summary))
	}
	if names := callerNames(op.UsedBy); len(names) > 0 {
		parts = append(parts, "; used by ", strings.Join(names, ", "))
	}
	return strings.Join(parts, "")
}

// callerNames is each caller once, as "kind `name`".
func callerNames(callers []Caller) []string {
	names := make([]string, 0, len(callers))
	seen := map[string]bool{}
	for _, c := range callers {
		key := c.Kind + space + c.Name
		if !seen[key] {
			seen[key] = true
			names = append(names, c.Kind+space+code(c.Name))
		}
	}
	return names
}

// code is s as a markdown code span with no backtick of its own.
func code(s string) string {
	return "`" + strings.ReplaceAll(s, "`", "'") + "`"
}
