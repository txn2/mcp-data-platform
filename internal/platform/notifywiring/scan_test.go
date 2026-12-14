package notifywiring

import (
	"context"
	"database/sql/driver"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"

	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/filescan/filescantest"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// epoch is when the settings were saved.
var epoch = time.Unix(1, 0)

// oneResource is a resource store holding r1, and its stored content.
type oneResource struct{ resource.Store }

func (oneResource) Get(context.Context, string) (*resource.Resource, error) {
	return &resource.Resource{ID: "r1", S3Key: "r1/report.txt", SizeBytes: 4}, nil
}

type content string

func (c content) GetObject(_ context.Context, bucket, key string) (data []byte, contentType string, err error) {
	return []byte(bucket + "/" + key + string(c)), "text/plain", nil
}

// The wired check reads the attachment and asks the configured scanner, the
// file's or the one an administrator saved.
func TestScanOf_AsksTheScannerInForce(t *testing.T) {
	addr := filescantest.Start(t, filescantest.Detecting)
	for name, tc := range map[string]struct {
		file    string
		saved   string
		content content
		refused bool
	}{
		"infected, by the file's scanner": {file: addr, content: filescantest.Marker, refused: true},
		"infected, by a saved one":        {saved: `{"address":"` + addr + `"}`, content: filescantest.Marker, refused: true},
		"clean":                           {file: addr, content: "fine"},
		"turned off by an administrator":  {file: addr, saved: `{"address":""}`, content: filescantest.Marker},
	} {
		t.Run(name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			rows := sqlmock.NewRows([]string{"value", "updated_by", "updated_at"})
			if tc.saved != "" {
				rows.AddRow([]driver.Value{[]byte(tc.saved), "admin@example.com", epoch}...)
			}
			mock.ExpectQuery("FROM platform_settings").WithArgs(filescan.SettingsSection).WillReturnRows(rows)
			check := scanOf(Deps{DB: db, Resources: oneResource{}, ResourceBlobs: tc.content, ResourceBucket: "b", FileScan: filescan.Config{Address: tc.file}})
			if err := check(t.Context(), notification.Attachment{ResourceID: "r1", Scan: true}); (err != nil) != tc.refused {
				t.Errorf("check = %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Error(err)
			}
		})
	}
}
