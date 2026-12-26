package settingswire

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/admin/settingfacts"
	"github.com/txn2/mcp-data-platform/internal/appdbwatch"
	"github.com/txn2/mcp-data-platform/internal/platform/levelalert"
	"github.com/txn2/mcp-data-platform/internal/platform/settingsjson"
	"github.com/txn2/mcp-data-platform/internal/platform/storagecap"
	"github.com/txn2/mcp-data-platform/internal/portal/generalfeedback"
	"github.com/txn2/mcp-data-platform/internal/webhook/whalert"
)

// sampleAge is how old a reading of a database may be to be called now. It is
// the longest interval the readings can be set to.
const sampleAge = time.Duration(appdbwatch.MaxIntervalSeconds) * time.Second

// Levels is what a leveled alert is about now.
type Levels struct {
	// Now is the worst value of each condition, by the name its levels have in
	// the settings. A condition that was not read is not in it.
	Now levelalert.Readings `json:"now"`
	// Over is what is over a level, and since when.
	Over []settingfacts.OverLevel `json:"over"`
}

// Storage is the storage alert's levels, and the limits it came with.
type Storage struct {
	Levels
	// Installed are the limits of buckets that whoever installed the platform
	// set, in bytes. One set here counts instead.
	Installed map[string]int64 `json:"installed"`
}

// Webhooks is the webhook alert's levels, and what each source received.
type Webhooks struct {
	whalert.State
	Over []settingfacts.OverLevel `json:"over"`
}

// Channels is what each channel did lately.
type Channels struct {
	Channels []settingfacts.Channel `json:"channels"`
	// EmailOff are the people who turned every email off.
	EmailOff []string `json:"email_off"`
}

// AccessRequests is how many requests wait now.
type AccessRequests struct {
	Waiting int `json:"waiting" example:"4"`
}

// both reads what an alert is about now and what it has reported side by side.
func both[T any](ctx context.Context, f settingfacts.Facts, family string, now func(ctx context.Context) (T, error)) (got T, over []settingfacts.OverLevel, err error) {
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		got, err = now(gctx)
		return err
	})
	g.Go(func() (err error) {
		over, err = f.Over(gctx, family)
		return err
	})
	if err := g.Wait(); err != nil {
		return got, nil, fmt.Errorf("the levels: %w", err)
	}
	return got, over, nil
}

func (w *wire) databases(ctx context.Context) (Levels, error) {
	points, over, err := both(ctx, w.facts, appdbwatch.AlertFamily, func(ctx context.Context) ([]appdbwatch.Point, error) {
		return appdbwatch.Newest(ctx, w.p.DB(), time.Now().Add(-sampleAge))
	})
	return Levels{Now: appdbwatch.Worst(points), Over: over}, err
}

func (w *wire) storage(ctx context.Context) (Storage, error) {
	if w.Storage == nil {
		return Storage{}, errors.New("the storage is not watched")
	}
	report, over, err := both(ctx, w.facts, storagecap.AlertFamily, w.Storage.Report)
	return Storage{Now: storagecap.Worst(report), Over: over, Installed: w.Storage.Installed()}, err
}

func (w *wire) webhooks(ctx context.Context) (*Webhooks, error) {
	state, on, err := w.Webhooks(ctx)
	if err != nil || !on {
		return nil, err
	}
	over, err := w.facts.Over(ctx, whalert.AlertFamily)
	if err != nil {
		return nil, fmt.Errorf("the levels of the webhooks: %w", err)
	}
	return &Webhooks{State: state, Over: over}, nil
}

func (w *wire) channels(ctx context.Context) (Channels, error) {
	var out Channels
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		out.Channels, err = w.facts.Channels(gctx)
		return err
	})
	g.Go(func() (err error) {
		out.EmailOff, err = w.facts.EmailOff(gctx)
		return err
	})
	if err := g.Wait(); err != nil {
		return Channels{}, fmt.Errorf("the channels: %w", err)
	}
	return out, nil
}

func (w *wire) accessRequests(ctx context.Context) (AccessRequests, error) {
	n, err := w.facts.AccessRequests(ctx)
	return AccessRequests{Waiting: n}, err
}

// notSent says that the newest emails did not go out.
func (w *wire) notSent(ctx context.Context) (string, error) {
	mail, err := w.facts.Email(ctx)
	if err != nil || mail.NotSentInARow == 0 {
		return "", err
	}
	if mail.NotSentInARow == 1 {
		return "The last email could not be sent", nil
	}
	return fmt.Sprintf("The last %d emails could not be sent", mail.NotSentInARow), nil
}

// notFetched says that regions of the maps could not be fetched.
func (w *wire) notFetched(ctx context.Context) (string, error) {
	n, err := w.facts.RegionsNotFetched(ctx)
	switch {
	case err != nil || n == 0:
		return "", err
	case n == 1:
		return "1 region could not be downloaded", nil
	case n == 2:
		return "2 regions could not be downloaded", nil
	default:
		return fmt.Sprintf("%d regions could not be downloaded", n), nil
	}
}

// cleanup says that the last cleanup of old releases left something.
func (w *wire) cleanup(ctx context.Context) (string, error) {
	sites, err := w.facts.Sites(ctx)
	if err != nil || sites.LastCleanup == nil || sites.LastCleanup.Failed == 0 {
		return "", err
	}
	return "The last cleanup was not completed", nil
}

// feedbackSeed is who hears of a new post before an administrator chose
// anybody: the configuration file's list, or the administrators.
func (w *wire) feedbackSeed(file bool) generalfeedback.Settings {
	cfg := w.p.Config()
	var entries []string
	if file {
		entries = cfg.Portal.Feedback.StandaloneRecipients
	}
	return generalfeedback.Seed(entries, cmp.Or(cfg.Admin.Persona, "admin"))
}

// reachesNobody says that a new post of General feedback is told to nobody.
func (w *wire) reachesNobody(ctx context.Context) (string, error) {
	alerts := w.Notify.AlertChannels()
	if alerts == nil {
		return "", nil
	}
	list := w.feedbackSeed(true)
	saved, err := settingsjson.New[generalfeedback.Settings](w.p.DB(), generalfeedback.SettingsSection).Get(ctx)
	switch {
	case err == nil:
		list = saved.Value
	case !errors.Is(err, settingsjson.ErrNotFound):
		return "", fmt.Errorf("who hears of a post: %w", err)
	}
	if len(list.Recipients.Channels) > 0 || len(alerts.Told(ctx, list.Recipients)) > 0 {
		return "", nil
	}
	return "New posts have no recipients", nil
}
