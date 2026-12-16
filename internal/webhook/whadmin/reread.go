package whadmin

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/webhook/whimap"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
)

// ErrRereadRunning refuses a re-read of a source that has one waiting or
// running (#3096).
var ErrRereadRunning = whimap.ErrRereadRunning

// RereadRequest is an administrator's re-read of one folder of an imap
// source from a day.
type RereadRequest struct {
	Folder string
	// Since is the day read from; only its date counts, in UTC.
	Since time.Time
	// By is the administrator asking.
	By string
}

// Reread records a re-read of a folder of the source name from a day, for the
// poller of whichever replica locks the source to take up (#3096). It is
// refused for a source that is not a mailbox or is turned off, a folder the
// source does not read, a day after today or more than MaxRereadDays back,
// and while the source has a re-read waiting or running (ErrRereadRunning).
func (s *Service) Reread(ctx context.Context, name string, req RereadRequest) (whimap.Reread, error) {
	src, err := s.deps.Sources.Get(ctx, name)
	if err != nil {
		return whimap.Reread{}, err //nolint:wrapcheck // ErrNotFound is what a surface renders
	}
	src = src.WithDefaults()
	day, err := s.rereadable(src, req)
	if err != nil {
		return whimap.Reread{}, err
	}
	if s.deps.Mailbox == nil {
		return whimap.Reread{}, whsource.Refusal("this deployment has no mailbox input") //nolint:wrapcheck // ErrInvalid is what a surface renders
	}
	r, err := s.deps.Mailbox.StartReread(ctx, whimap.Reread{
		Source: src.Name, Folder: req.Folder, Since: day.Format(time.DateOnly), StartedBy: req.By,
	})
	if err != nil {
		return whimap.Reread{}, fmt.Errorf("starting the re-read of %s: %w", src.Name, err)
	}
	return r, nil
}

// rereadable is the day a re-read of src reads from, or why it is refused.
func (s *Service) rereadable(src whsource.Source, req RereadRequest) (time.Time, error) {
	if !src.IsIMAP() {
		return time.Time{}, whsource.Refusal("only a mailbox source's folder is re-read") //nolint:wrapcheck // ErrInvalid is what a surface renders
	}
	if !src.Enabled {
		return time.Time{}, whsource.Refusal("the source is turned off; turn it on to re-read a folder") //nolint:wrapcheck // ErrInvalid is what a surface renders
	}
	if !slices.Contains(src.Config.IMAP.Folders, req.Folder) {
		return time.Time{}, whsource.Refusal("folder is one of the folders the source reads: %s", //nolint:wrapcheck // ErrInvalid is what a surface renders
			strings.Join(src.Config.IMAP.Folders, ", "))
	}
	today := s.deps.Now().UTC().Truncate(24 * time.Hour)
	day := req.Since.UTC().Truncate(24 * time.Hour)
	if req.Since.IsZero() || day.After(today) || day.Before(today.AddDate(0, 0, -whimap.MaxRereadDays)) {
		return time.Time{}, whsource.Refusal("since is a day within the last %d days", whimap.MaxRereadDays) //nolint:wrapcheck // ErrInvalid is what a surface renders
	}
	return day, nil
}

// LatestReread is the latest re-read of the source name, nil when it has had
// none or the deployment has no mailbox input.
func (s *Service) LatestReread(ctx context.Context, name string) (*whimap.Reread, error) {
	if s.deps.Mailbox == nil {
		return nil, nil //nolint:nilnil // no mailbox input, no re-read
	}
	return s.deps.Mailbox.LatestReread(ctx, name) //nolint:wrapcheck // the store names itself
}
