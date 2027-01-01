package desktop

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// Device is one computer on which a person is signed in to the desktop app.
type Device struct {
	ID string `json:"id" example:"q1ZxS0f3m9Vb2LrT8uYw4A"`
	// Name is the computer's own name for itself, which comes from outside.
	Name string `json:"name" example:"Sarah-MacBook-Pro"`
	// System is macOS, Windows or Linux, and empty when the app did not say.
	System     string    `json:"system" example:"macOS"`
	SignedInAt time.Time `json:"signed_in_at"`
	LastUsedAt time.Time `json:"last_used_at"`
}

// ErrGone is a computer that is not signed in, or not as this person.
var ErrGone = errors.New("desktop: the computer is not signed in")

// Devices are the computers of a person, the one used last first. A person may
// have several addresses.
func (s *Service) Devices(ctx context.Context, emails ...string) ([]Device, error) {
	found, err := s.store.of(ctx, emails)
	if err != nil {
		return nil, err
	}
	list := make([]Device, 0, len(found))
	for _, x := range found {
		if s.now().Before(s.ends(x)) {
			list = append(list, x.device())
		}
	}
	return list, nil
}

func (x session) device() Device {
	return Device{ID: x.ID, Name: x.Device, System: x.System, SignedInAt: x.SignedIn.UTC(), LastUsedAt: x.LastUsed.UTC()}
}

// Remove signs a person's computer out, and answers which one it was.
func (s *Service) Remove(ctx context.Context, id string, emails ...string) (Device, error) {
	x, err := s.store.endOf(ctx, id, emails)
	if errors.Is(err, errNone) {
		return Device{}, ErrGone
	}
	if err != nil {
		return Device{}, err
	}
	s.seen.ended(id, s.now())
	slog.InfoContext(ctx, "desktop app: a computer was removed", "device_id", x.ID)
	return x.device(), nil
}

// signOut signs a computer out. One that was signed out before stays so.
func (s *Service) signOut(ctx context.Context, id, why string) error {
	ended, err := s.store.end(ctx, id)
	if err != nil {
		return err
	}
	s.seen.ended(id, s.now())
	if ended {
		slog.InfoContext(ctx, "desktop app: a computer was signed out", "device_id", logsan.SanitizeForLog(id), "why", why)
	}
	return nil
}

// Sweep deletes the sign-ins nobody finished and the sessions that ended.
func (s *Service) Sweep(ctx context.Context) (int64, error) {
	now := s.now()
	return s.store.sweep(ctx, now, limits{
		signedIn: now.Add(-s.cfg.Max), lastUsed: now.Add(-s.cfg.Idle), answered: now.Add(-s.cfg.Flow.SessionTTL()),
	})
}

// seenTime is how long a computer is taken to be signed in after the database
// said so: a computer removed on another replica is out after this time.
const seenTime = 30 * time.Second

// signedIn reports whether a computer is still signed in. The portal's
// authentication asks it for each request of the app, and the database is
// asked at most every seenTime for one computer.
func (s *Service) signedIn(ctx context.Context, id string) bool {
	if !s.cfg.Enabled {
		return false
	}
	d := s.seen.of(id, s.now())
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ended || s.now().Before(d.asked.Add(seenTime)) {
		return !d.ended
	}
	_, err := s.store.byID(ctx, id)
	if err != nil && !errors.Is(err, errNone) {
		// The cookie names the time it ends by, so a request is not refused for
		// a database that does not answer.
		slog.WarnContext(ctx, "desktop app: whether a computer is signed in could not be read", "error", logsan.SanitizeForLog(err.Error()))
		return true
	}
	d.asked, d.ended = s.now(), err != nil
	return !d.ended
}

// devices is what this replica knows of the computers that sent requests.
type devices struct {
	mu    sync.Mutex
	known map[string]*known
	swept time.Time
}

type known struct {
	mu    sync.Mutex
	asked time.Time
	// ended never goes back: a computer signs in again as another one.
	ended bool
	used  time.Time // under devices.mu
}

// of is what is known of a computer. A computer that was not heard of for as
// long as a cookie lasts is forgotten.
func (d *devices) of(id string, now time.Time) *known {
	d.mu.Lock()
	defer d.mu.Unlock()
	if now.Sub(d.swept) >= cookieTime {
		maps.DeleteFunc(d.known, func(_ string, k *known) bool { return now.Sub(k.used) > cookieTime })
		d.swept = now
	}
	k := d.known[id]
	if k == nil {
		if d.known == nil {
			d.known = map[string]*known{}
		}
		k = &known{}
		d.known[id] = k
	}
	k.used = now
	return k
}

func (d *devices) ended(id string, now time.Time) {
	k := d.of(id, now)
	k.mu.Lock()
	defer k.mu.Unlock()
	k.ended = true
}
