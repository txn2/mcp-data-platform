package notifyattach

import (
	"errors"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/filescan/filescantest"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

func refusedBy(err error) string {
	if refusal, ok := errors.AsType[*filescan.RefusedError](err); ok {
		return refusal.Error()
	}
	return ""
}

func TestScan(t *testing.T) {
	clean := filescantest.Start(t, filescantest.Detecting)
	infected := filescantest.Start(t, filescantest.Says(filescantest.Infected))
	const (
		found      = "the file is infected: Test.File"
		oversize   = "the file was not scanned: the file is larger than the file scanner takes"
		unreadable = "the file was not scanned: the file could not be read"
	)
	for name, tc := range map[string]struct {
		addr string
		att  notification.Attachment
		// load is the refusal at delivery, check the one a sender is given.
		load, check string
		read        bool
	}{
		"clean":                      {clean, notification.Attachment{AssetID: "a1", Scan: true}, "", "", true},
		"infected":                   {infected, notification.Attachment{AssetID: "a1", Scan: true}, found, found, false},
		"an infected resource":       {infected, notification.Attachment{ResourceID: "r1", Scan: true}, found, found, false},
		"infected, no scan asked":    {infected, notification.Attachment{AssetID: "a1"}, "", "", true},
		"no scanner set":             {"", notification.Attachment{AssetID: "a1", Scan: true}, "", "", true},
		"too large to read":          {clean, notification.Attachment{AssetID: "big", Scan: true}, oversize, oversize, false},
		"too large, no scanner set":  {"", notification.Attachment{AssetID: "big", Scan: true}, "", "", false},
		"deleted":                    {clean, notification.Attachment{AssetID: "gone", Scan: true}, "", unreadable, false},
		"deleted, and no scanner":    {"", notification.Attachment{AssetID: "gone", Scan: true}, "", "", false},
		"an unscanned deleted asset": {clean, notification.Attachment{AssetID: "gone"}, "", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			l, _, _ := fixture()
			l.Scanner = filescan.New(nil, filescan.Config{Address: tc.addr})
			f, err := l.Load(t.Context(), tc.att)
			if got := refusedBy(err); got != tc.load {
				t.Errorf("Load = %v, want the refusal %q", err, tc.load)
			}
			if (len(f.Data) > 0) != tc.read {
				t.Errorf("Load read %d bytes, %v", len(f.Data), err)
			}
			if !tc.att.Scan {
				return
			}
			if got := refusedBy(l.Check(t.Context(), tc.att)); got != tc.check {
				t.Errorf("Check = %q, want %q", got, tc.check)
			}
		})
	}
	if _, err := (*Loader)(nil).Load(t.Context(), notification.Attachment{AssetID: "a1", Scan: true}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("a nil loader: %v", err)
	}
}
