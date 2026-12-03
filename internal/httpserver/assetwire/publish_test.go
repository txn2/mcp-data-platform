package assetwire

import (
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// The publisher the routes and manage_asset share marks a new or draft asset
// Published when a version is published (#2510).
func TestPublisher_SetsTheStatusOnPublish(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	svc := Publisher(db)
	if !svc.SetsStatus || svc.Status == nil || svc.Store == nil {
		t.Fatalf("publisher = %+v, want a store and the status hook on", svc)
	}
	// A platform with no toolkits binds nothing and does not fail.
	bindPublishTool(&platform.Platform{}, svc)
}
