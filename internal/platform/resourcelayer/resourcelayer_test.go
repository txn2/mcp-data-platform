package resourcelayer

import (
	"context"
	"errors"
	"strings"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/platform/resourceindex"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

func TestNewNilDB(t *testing.T) {
	h, err := New(nil, Config{})
	if err != nil {
		t.Fatalf("New(nil db) error = %v, want nil", err)
	}
	if h != nil {
		t.Fatalf("New(nil db) handle = %v, want nil", h)
	}
	// A nil handle must be safe for every accessor and mutation.
	if h.Store() != nil {
		t.Error("nil handle Store() should be nil")
	}
	if h.S3Client() != nil {
		t.Error("nil handle S3Client() should be nil")
	}
	if h.URIScheme() != "" {
		t.Error("nil handle URIScheme() should be empty")
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	h.Register(server, &resource.Resource{URI: "mcp://x"}) // no panic
	h.Unregister(server, "mcp://x")                        // no panic
	h.LoadAll(server)                                      // no panic
}

func TestNewWithDB(t *testing.T) {
	t.Run("store-only when no S3 connection resolves", func(t *testing.T) {
		db, _, err := sqlmock.New()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = db.Close() }()

		h, err := New(db, Config{URIScheme: "res"})
		if err != nil {
			t.Fatalf("New = %v, want nil error", err)
		}
		if h == nil || h.Store() == nil {
			t.Fatal("expected a store-backed handle")
		}
		if h.S3Client() != nil {
			t.Error("S3Client should be nil when no connection resolves")
		}
		if h.URIScheme() != "res" {
			t.Errorf("URIScheme() = %q, want res", h.URIScheme())
		}
	})

	t.Run("builds the S3 client when a connection resolves", func(t *testing.T) {
		db, _, err := sqlmock.New()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = db.Close() }()

		h, err := New(db, Config{
			S3Bucket: "resources",
			Toolkits: map[string]any{
				"s3": map[string]any{
					"instances": map[string]any{
						"acme": map[string]any{
							"endpoint":      "http://localhost:9000",
							"access_key_id": "key",
							"secret_key":    "secret",
						},
					},
				},
			},
		})
		if err != nil {
			t.Fatalf("New = %v, want nil error", err)
		}
		if h == nil || h.S3Client() == nil {
			t.Fatal("expected an S3-backed handle")
		}
	})

	t.Run("errors when the referenced S3 connection is missing", func(t *testing.T) {
		db, _, err := sqlmock.New()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = db.Close() }()

		_, err = New(db, Config{S3Connection: "ghost"})
		if err == nil {
			t.Fatal("expected an error for a missing S3 connection")
		}
	})
}

func TestAccessors(t *testing.T) {
	h := &Handle{
		store:     &countingStore{},
		uriScheme: "mcp",
	}
	if h.Store() == nil {
		t.Error("Store() should be non-nil")
	}
	if h.S3Client() != nil {
		t.Error("S3Client() should be nil when unset")
	}
	if h.URIScheme() != "mcp" {
		t.Errorf("URIScheme() = %q, want mcp", h.URIScheme())
	}
}

func TestS3Connection(t *testing.T) {
	t.Run("explicit connection returned", func(t *testing.T) {
		got := s3Connection(Config{S3Connection: "my-s3"})
		if got != "my-s3" {
			t.Errorf("got %q, want my-s3", got)
		}
	})

	t.Run("falls back to default S3 instance", func(t *testing.T) {
		got := s3Connection(Config{Toolkits: map[string]any{
			"s3": map[string]any{
				"instances": map[string]any{
					"acme": map[string]any{
						"endpoint":      "http://localhost:9000",
						"access_key_id": "key",
						"secret_key":    "secret",
					},
				},
			},
		}})
		if got != "acme" {
			t.Errorf("got %q, want acme", got)
		}
	})

	t.Run("empty when no S3 toolkit", func(t *testing.T) {
		if got := s3Connection(Config{}); got != "" {
			t.Errorf("got %q, want empty", got)
		}
	})
}

func TestResolveDefaultS3Instance(t *testing.T) {
	t.Run("returns instance name", func(t *testing.T) {
		got := resolveDefaultS3Instance(map[string]any{
			"s3": map[string]any{
				"instances": map[string]any{
					"mys3": map[string]any{"endpoint": "http://localhost:9000"},
				},
			},
		})
		if got != "mys3" {
			t.Errorf("got %q, want mys3", got)
		}
	})

	t.Run("returns configured default", func(t *testing.T) {
		got := resolveDefaultS3Instance(map[string]any{
			"s3": map[string]any{
				"default": "second",
				"instances": map[string]any{
					"first":  map[string]any{"endpoint": "http://a:9000"},
					"second": map[string]any{"endpoint": "http://b:9000"},
				},
			},
		})
		if got != "second" {
			t.Errorf("got %q, want second", got)
		}
	})

	t.Run("empty when no S3 toolkit", func(t *testing.T) {
		if got := resolveDefaultS3Instance(map[string]any{}); got != "" {
			t.Errorf("got %q, want empty", got)
		}
	})

	t.Run("empty when instances not a map", func(t *testing.T) {
		got := resolveDefaultS3Instance(map[string]any{
			"s3": map[string]any{"instances": "invalid"},
		})
		if got != "" {
			t.Errorf("got %q, want empty", got)
		}
	})

	t.Run("empty when kind config not a map", func(t *testing.T) {
		got := resolveDefaultS3Instance(map[string]any{"s3": "invalid"})
		if got != "" {
			t.Errorf("got %q, want empty", got)
		}
	})
}

func TestURIScheme(t *testing.T) {
	if got := uriScheme(Config{URIScheme: "custom"}); got != "custom" {
		t.Errorf("got %q, want custom", got)
	}
	if got := uriScheme(Config{}); got != resource.DefaultURIScheme {
		t.Errorf("got %q, want default %q", got, resource.DefaultURIScheme)
	}
}

// newTestHandle builds a store-only handle without a database, so registration
// behavior can be exercised in isolation. The MCP server is passed per call.
func newTestHandle(store resource.Store) *Handle {
	return &Handle{store: store, uriScheme: resource.DefaultURIScheme}
}

func TestRegisterUnregister(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1.0"}, nil)
	h := newTestHandle(&countingStore{})

	t.Run("nil resource is a no-op", func(_ *testing.T) {
		h.Register(server, nil) // no panic
	})

	t.Run("registers and unregisters with the server", func(_ *testing.T) {
		h.Register(server, &resource.Resource{
			URI:         "mcp://global/test/file.txt",
			DisplayName: "Test File",
			Description: "A test resource",
			MIMEType:    "text/plain",
		})
		h.Unregister(server, "mcp://global/test/file.txt")
	})

	t.Run("nil server is a no-op", func(_ *testing.T) {
		h.Register(nil, &resource.Resource{URI: "mcp://x"})
		h.Unregister(nil, "mcp://x")
	})
}

func TestLoadAll(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"}, nil)

	t.Run("no store is a no-op", func(_ *testing.T) {
		(&Handle{}).LoadAll(server)
	})

	t.Run("nil server is a no-op", func(_ *testing.T) {
		newTestHandle(&countingStore{}).LoadAll(nil)
	})

	t.Run("registers each global resource from the store", func(t *testing.T) {
		store := &countingStore{list: []resource.Resource{
			{URI: "mcp://global/a.txt", DisplayName: "A"},
			{URI: "mcp://global/b.txt", DisplayName: "B"},
		}}
		newTestHandle(store).LoadAll(server)
		if store.listCalls != 1 {
			t.Errorf("List called %d times, want 1", store.listCalls)
		}
	})
}

// countingStore is a resource.Store that records List calls and returns a fixed
// slice, enough to exercise LoadAll without a database.
type countingStore struct {
	list      []resource.Resource
	listCalls int
}

func (s *countingStore) List(_ context.Context, _ resource.Filter) ([]resource.Resource, int, error) {
	s.listCalls++
	return s.list, len(s.list), nil
}
func (*countingStore) Insert(_ context.Context, _ resource.Resource) error { return nil }
func (*countingStore) Get(_ context.Context, _ string) (*resource.Resource, error) {
	return &resource.Resource{}, nil
}

func (*countingStore) GetByIDs(_ context.Context, _ []string) (map[string]*resource.Resource, error) {
	return map[string]*resource.Resource{}, nil
}

func (*countingStore) GetByURI(_ context.Context, _ string) (*resource.Resource, error) {
	return &resource.Resource{}, nil
}
func (*countingStore) Update(_ context.Context, _ string, _ resource.Update) error { return nil }

// Move is refused rather than silently accepted: nothing in this package
// refiles a resource, so a test that reached it would be testing a lie.
func (*countingStore) Move(_ context.Context, _ []resource.Move) error {
	return errors.New("countingStore does not move resources")
}
func (*countingStore) Delete(_ context.Context, _ string) error { return nil }

// fakeNotifier records Notify calls. Satisfies ListChangedNotifier.
type fakeNotifier struct{ calls int }

func (f *fakeNotifier) Notify() { f.calls++ }

// TestNotifyListChanged proves the bound notifier fires and that a nil handle or
// an unbound notifier is a safe no-op — the runtime create/delete paths call
// this; a no-database (nil handle) deployment must not panic.
func TestNotifyListChanged(t *testing.T) {
	// Nil handle: no-op.
	var nilH *Handle
	nilH.SetListChangedNotifier(&fakeNotifier{}) // no panic
	nilH.NotifyListChanged()                     // no panic

	// Bound notifier fires.
	h := &Handle{}
	f := &fakeNotifier{}
	h.SetListChangedNotifier(f)
	h.NotifyListChanged()
	h.NotifyListChanged()
	if f.calls != 2 {
		t.Errorf("notifier fired %d times, want 2", f.calls)
	}

	// Unbound notifier: no-op, no panic.
	h2 := &Handle{}
	h2.NotifyListChanged()
}

var _ ListChangedNotifier = (*fakeNotifier)(nil)

// stubReadRecorder stands in for the audit-backed recorder.
type stubReadRecorder struct{}

func (stubReadRecorder) RecordRead(_ context.Context, _ resource.ReadEvent) {}

func TestReadRecorderBinding(t *testing.T) {
	t.Run("nil handle is safe", func(t *testing.T) {
		var h *Handle
		h.SetReadRecorder(stubReadRecorder{}) // no panic
		if h.ReadRecorder() != nil {
			t.Error("nil handle must expose no recorder")
		}
	})

	t.Run("unbound handle exposes no recorder", func(t *testing.T) {
		h := &Handle{}
		if h.ReadRecorder() != nil {
			t.Error("an unbound handle must expose no recorder; audit-disabled deployments rely on it")
		}
	})

	t.Run("bound recorder is returned", func(t *testing.T) {
		h := &Handle{}
		rec := stubReadRecorder{}
		h.SetReadRecorder(rec)
		if h.ReadRecorder() != resource.ReadRecorder(rec) {
			t.Error("ReadRecorder did not return the bound recorder")
		}
	})
}

func TestStoreCapabilities(t *testing.T) {
	t.Run("nil handle has neither capability", func(t *testing.T) {
		var h *Handle
		if h.VersionStore() != nil || h.ReadTracker() != nil {
			t.Error("a nil handle must expose no store capabilities")
		}
	})

	t.Run("a store without the capabilities yields nil", func(t *testing.T) {
		h := &Handle{store: &countingStore{}}
		if h.VersionStore() != nil {
			t.Error("a metadata-only store must not be reported as versioning-capable")
		}
		if h.ReadTracker() != nil {
			t.Error("a metadata-only store must not be reported as read-tracking")
		}
	})

	t.Run("the postgres store carries both", func(t *testing.T) {
		db, _, err := sqlmock.New()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = db.Close() }()

		h, err := New(db, Config{})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		if h.VersionStore() == nil {
			t.Error("the postgres store implements VersionStore; the revision routes depend on this assertion")
		}
		if h.ReadTracker() == nil {
			t.Error("the postgres store implements ReadTracker; last-read sorting depends on this assertion")
		}
	})
}

// TestIndexProducer covers the write-path index-job seam the queue binds
// (#1256): the resource store carries a producer for the resources kind, and a
// nil handle (no database) exposes nothing to bind.
func TestIndexProducer(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	h, err := New(db, Config{})
	if err != nil {
		t.Fatalf("New = %v, want nil error", err)
	}
	producers := h.IndexProducers()
	if len(producers) != 2 || producers[0].Kind() != resourceindex.SourceKind || producers[1].Kind() != resourceindex.FolderKind {
		t.Errorf("IndexProducers() = %v, want the %s and %s producers", producers, resourceindex.SourceKind, resourceindex.FolderKind)
	}

	var nilHandle *Handle
	if got := nilHandle.IndexProducers(); len(got) != 0 {
		t.Errorf("nil handle IndexProducers() = %v, want none", got)
	}
}

// Folders is not exercised here: this fake stands in for the read paths a
// countingStore uses, and none of them lists a library's folders.
func (*countingStore) Folders(_ context.Context, _ resource.Filter) ([]resource.Folder, error) {
	return nil, nil
}

// Tags is not exercised here: this fake stands in for the read paths a
// countingStore uses, and none of them lists a library's tags.
func (*countingStore) Tags(_ context.Context, _ resource.Filter) ([]string, error) {
	return nil, nil
}

// The capture routes are not exercised here: this fake stands in for the read
// paths a countingStore uses, and none of them captures or lists a thumbnail.
func (*countingStore) SetThumbnail(_ context.Context, _ string, _ resource.ThumbnailCapture) error {
	return nil
}

func (*countingStore) ClearThumbnail(_ context.Context, _, _ string) error { return nil }

// The layer builds one document reader and hands the same one to both surfaces
// that read a managed resource -- search `fetch` and the content index -- so a
// file they both see reads the same way (#1657).
func TestDocumentReader(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	h, err := New(db, Config{})
	if err != nil {
		t.Fatalf("New = %v, want nil error", err)
	}
	reader := h.DocumentReader()
	if reader == nil {
		t.Fatal("DocumentReader() is nil; both read surfaces would fall back to metadata")
	}
	if h.DocumentReader() != reader {
		t.Error("DocumentReader() returned a different reader on a second call")
	}

	var absent *Handle
	if absent.DocumentReader() != nil {
		t.Error("a nil handle produced a reader")
	}
}

// Close releases the PDF extractor's instance pool. It has to be safe on a
// handle whose extractor never compiled its module -- which is every handle in
// a deployment that was never asked to read a PDF -- and on a nil one.
func TestClose(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	h, err := New(db, Config{})
	if err != nil {
		t.Fatalf("New = %v, want nil error", err)
	}
	if err := h.Close(); err != nil {
		t.Fatalf("Close on an unused extractor = %v, want nil", err)
	}
	if err := h.Close(); err != nil {
		t.Fatalf("Close twice = %v, want nil", err)
	}

	var absent *Handle
	if err := absent.Close(); err != nil {
		t.Errorf("Close on a nil handle = %v, want nil", err)
	}
}

func TestOpenS3(t *testing.T) {
	c, err := OpenS3(Config{})
	if err != nil || c != nil {
		t.Fatalf("no connection configured: got %v, %v; want nil, nil", c, err)
	}
	if _, err := OpenS3(Config{S3Connection: "missing"}); err == nil {
		t.Fatal("a named connection that is not configured is an error")
	}
}

// TestRegisterSkipsURIThatWouldPanicTheSDK verifies that a resource filed under
// an address the MCP SDK refuses cannot take a replica down, by asserting that
// registering it returns without panicking.
//
// This covers the registration step of the managed-resources layer. Webhook
// sources file mailbox attachments under the name the message carried, and a
// name such as "Top 10% on FB.png" makes an address url.Parse rejects. The SDK
// panics on it inside AddResource, in the goroutine that filed the resource, so
// the process exits instead of the one resource being left out.
//
// The test registers a resource whose address carries an invalid escape and
// expects a plain return; before the guard this call panicked.
func TestRegisterSkipsURIThatWouldPanicTheSDK(t *testing.T) {
	h := &Handle{}
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "v0"}, nil)
	res := &resource.Resource{
		URI:         "mcp://persona/p/webhooks/mail/attachments/2019-07-04/h/Top 10% on FB.png",
		DisplayName: "Top 10% on FB.png",
		MIMEType:    "image/png",
	}
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Register panicked on an unparseable URI: %v", r)
		}
	}()
	h.Register(server, res)
}

// TestRegisterKeepsParseableURI verifies that the guard does not change what is
// registered for an ordinary address, so the native resource list still carries
// every resource the store holds.
func TestRegisterKeepsParseableURI(t *testing.T) {
	h := &Handle{}
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "v0"}, nil)
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Register panicked on a parseable URI: %v", r)
		}
	}()
	h.Register(server, &resource.Resource{
		URI:         "mcp://persona/p/webhooks/mail/attachments/2019-07-04/h/top-10-on-fb.png",
		DisplayName: "top-10-on-fb.png",
		MIMEType:    "image/png",
	})
}

// TestLoggableURI verifies that a URI carrying a name an outside sender chose is
// logged in a bounded, single-line form, so a log line stays readable and cannot
// be split by control characters from the name.
func TestLoggableURI(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"plain address kept", "mcp://persona/p/a.png", "mcp://persona/p/a.png"},
		{"control characters dropped", "mcp://persona/p/a\x00\nb.png", "mcp://persona/p/ab.png"},
		{"long address bounded", "mcp://persona/" + strings.Repeat("x", 300), "mcp://persona/" + strings.Repeat("x", 186) + "..."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := loggableURI(tt.in); got != tt.want {
				t.Fatalf("loggableURI(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}
