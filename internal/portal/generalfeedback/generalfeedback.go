// Package generalfeedback decides who is told when someone posts to the
// portal's General feedback channel (#2603): a thread with no item behind it
// has no owner and no grantees, so without a list of its own a post there
// reached nobody. The list is the platform_settings section general_feedback,
// edited in Admin > Settings > General feedback, seeded from
// portal.feedback.standalone_recipients and, with neither, the administrator
// persona's people.
package generalfeedback

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/notification/notifyalert"
	"github.com/txn2/mcp-data-platform/internal/platform/settingsjson"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// SettingsSection is the platform_settings section holding Settings.
const SettingsSection = "general_feedback"

// Seed entry prefixes in portal.feedback.standalone_recipients.
const (
	prefixPersona = "persona:"
	prefixChannel = "channel:"
)

// WarningReachesNobody is the warning a list that resolves to no person and no
// channel carries.
const WarningReachesNobody = "reaches_nobody"

// Settings is who hears about a new General post.
type Settings struct {
	// Recipients is who is told (#2909): people by address, such as a team
	// list; each member of a persona (everyone in the user directory whose
	// recorded roles resolve to it); and channels a new post is also sent
	// to. Replies are not sent to channels. The list is written whole, so a
	// list left out is empty.
	Recipients notification.Routing `json:"recipients"`
	// AcknowledgeAuthor sends the person who posted an email saying their
	// post went to the people who handle feedback, without naming them.
	AcknowledgeAuthor bool `json:"acknowledge_author"`
}

// Seed is the list before an administrator saves one: the configuration's
// entries ("persona:<name>", "channel:<name>", or an address), and with none
// the administrator persona.
func Seed(entries []string, adminPersona string) Settings {
	var r notification.Routing
	for _, e := range entries {
		e = strings.TrimSpace(e)
		switch {
		case strings.HasPrefix(e, prefixPersona):
			r.Personas = append(r.Personas, strings.TrimSpace(strings.TrimPrefix(e, prefixPersona)))
		case strings.HasPrefix(e, prefixChannel):
			r.Channels = append(r.Channels, strings.TrimSpace(strings.TrimPrefix(e, prefixChannel)))
		case e != "":
			r.People = append(r.People, e)
		}
	}
	if r.Normalized().Empty() && adminPersona != "" {
		r.Personas = []string{adminPersona}
	}
	return Settings{Recipients: r}.normalized()
}

// normalized drops blanks and repeats and puts addresses in their compared
// form, so a stored list is the one the notifier reads.
func (s Settings) normalized() Settings {
	s.Recipients = s.Recipients.Normalized()
	return s
}

// Deps is what the service reads.
type Deps struct {
	// Section is the stored list; nil serves the seed and refuses a save.
	Section *settingsjson.Section[Settings]
	// Seed is the list before one is saved.
	Seed Settings
	// Members lists the people a persona reaches: the confirmed people in the
	// user directory whose recorded roles resolve to it.
	Members func(ctx context.Context, persona string) []string
	// Left reports an address whose person is set to No access; they are told
	// nothing (#3503). nil tells every address.
	Left func(email string) bool
	// Personas lists the personas the list may name, as name and display name.
	Personas func() []PersonaOption
	// Channels is the notification channel store a saved list is checked
	// against; nil refuses any channel.
	Channels notification.ChannelStore
}

// Service reads, resolves and saves the list.
type Service struct{ d Deps }

// New builds the service.
func New(d Deps) *Service { return &Service{d: d} }

// stored is the list in force and who saved it, the seed when nobody has.
func (s *Service) stored(ctx context.Context) settingsjson.Stored[Settings] {
	if s.d.Section == nil {
		return settingsjson.Stored[Settings]{Value: s.d.Seed}
	}
	got, err := s.d.Section.Get(ctx)
	if err != nil {
		return settingsjson.Stored[Settings]{Value: s.d.Seed}
	}
	return got
}

// Recipients is who a new General post reaches now: the people the personas
// resolve to with the typed addresses, deduplicated; the channels; and
// whether the author is told.
func (s *Service) Recipients(ctx context.Context) (people, channels []string, acknowledge bool) {
	set := s.stored(ctx).Value.normalized()
	return s.people(ctx, set), set.Recipients.Channels, set.AcknowledgeAuthor
}

func (s *Service) people(ctx context.Context, set Settings) []string {
	var all []string
	if s.d.Members != nil {
		for _, p := range set.Recipients.Personas {
			all = append(all, s.d.Members(ctx, p)...)
		}
	}
	all = append(all, set.Recipients.People...)
	if s.d.Left != nil {
		all = slices.DeleteFunc(all, s.d.Left)
	}
	return notification.RecipientsExcluding("", all...)
}

// ReachesSomeone reports whether a new General post is told to anyone.
func (s *Service) ReachesSomeone(ctx context.Context) bool {
	people, channels, _ := s.Recipients(ctx)
	return len(people) > 0 || len(channels) > 0
}

// ErrNoStore is a save on a deployment with no settings store.
var ErrNoStore = errors.New("this deployment has no settings store; set portal.feedback.standalone_recipients instead")

// InvalidError is a list refused, its message naming the entry.
type InvalidError struct{ Msg string }

func (e *InvalidError) Error() string { return e.Msg }

// Save checks and stores a list.
func (s *Service) Save(ctx context.Context, in Settings, author string) (View, error) {
	if s.d.Section == nil {
		return View{}, ErrNoStore
	}
	in = in.normalized()
	if err := s.validate(ctx, in); err != nil {
		return View{}, err
	}
	if err := s.d.Section.Set(ctx, in, author); err != nil {
		return View{}, fmt.Errorf("saving the general feedback list: %w", err)
	}
	return s.View(ctx), nil
}

func (s *Service) validate(ctx context.Context, in Settings) error {
	r := in.Recipients
	if _, err := (&notification.RoutingInput{People: &r.People, Personas: &r.Personas, Channels: &r.Channels}).Apply(notification.Routing{}); err != nil {
		return &InvalidError{Msg: "recipients: " + err.Error()}
	}
	if err := s.validatePersonas(r.Personas); err != nil {
		return err
	}
	err := notifyalert.Validate(ctx, s.d.Channels, r.Channels)
	if refused, ok := errors.AsType[*notifyalert.RefusedError](err); ok {
		return &InvalidError{Msg: refused.Msg}
	}
	if err != nil {
		return fmt.Errorf("checking the channels: %w", err)
	}
	return nil
}

// validatePersonas refuses a persona the registry does not hold.
func (s *Service) validatePersonas(names []string) error {
	known := map[string]bool{}
	if s.d.Personas != nil {
		for _, p := range s.d.Personas() {
			known[p.Name] = true
		}
	}
	for _, p := range names {
		if !known[p] {
			return &InvalidError{Msg: fmt.Sprintf("The persona %s was deleted, so nobody is told through it. Take it out and save again.", p)}
		}
	}
	return nil
}
