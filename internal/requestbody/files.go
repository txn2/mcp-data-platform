package requestbody

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/internal/storedfile"
	"github.com/txn2/mcp-data-platform/pkg/observability"
)

// AtOnce is how many calls of one replica send stored files at the same time.
// The others wait inside their own time limit.
const AtOnce = 2

// Files is where a replica's calls find the stored files they send, and the
// places they send them from.
type Files struct {
	finder storedfile.Finder
	places chan struct{}
}

// NewFiles is the files finder opens, sent atOnce calls at a time.
func NewFiles(finder storedfile.Finder, atOnce int) *Files {
	return &Files{finder: finder, places: make(chan struct{}, atOnce)}
}

// Sent is one stored file a call sent: which part of the body it was, "" for
// the whole of it, and the version. It is what the answer, the audit row, the
// call record and a run's recording keep.
type Sent struct {
	Part string `json:"part,omitempty" example:"document"`
	storedfile.Pin
}

// call is what one call sends, carried on its context.
type call struct {
	files *Files
	// refused is why this call sends no stored file, "" when it may.
	refused  string
	versions map[string]int
	// silent is a call whose arguments are not kept (#3183): what it sent is
	// named nowhere.
	silent bool

	mu sync.Mutex
	// limit is the call's time limit, and deadline when it runs out: it starts
	// at the first file, so what the call waits for its place is inside it.
	limit    time.Duration
	deadline time.Time
	found    map[string]*storedfile.File
	sent     []Sent
	leave    func()
	cancel   context.CancelFunc
}

type callKey struct{}

func callOf(ctx context.Context) *call {
	c, _ := ctx.Value(callKey{}).(*call)
	return c
}

// With prepares ctx for one call: the files its body may name, at the versions
// meta, the call's _meta, names. files may be nil, and then a body that names
// one is refused. done is called when the call has ended.
func With(ctx context.Context, files *Files, meta map[string]any) (prepared context.Context, done func()) {
	c := &call{
		files: files, versions: storedfile.Versions(meta), silent: callargs.From(ctx) != nil,
		found: map[string]*storedfile.File{},
	}
	return context.WithValue(ctx, callKey{}, c), c.done
}

// Without is ctx for a call that may send no stored file, and why.
func Without(ctx context.Context, why string) context.Context {
	return context.WithValue(ctx, callKey{}, &call{refused: why})
}

// Limit is the time the call on ctx has once it opens its first file.
func Limit(ctx context.Context, d time.Duration) {
	if c := callOf(ctx); c != nil {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.limit = d
	}
}

// opener opens the files of one body: found as the caller, held to maxMB, and
// read from one of the replica's places.
func opener(ctx context.Context, maxMB int64) func(part, ref string) (*storedfile.File, error) {
	return func(part, ref string) (*storedfile.File, error) {
		c := callOf(ctx)
		switch {
		case c == nil || (c.files == nil && c.refused == ""):
			return nil, errors.New("this deployment keeps no stored files a call can send")
		case c.refused != "":
			return nil, errors.New(c.refused)
		}
		return c.open(ctx, part, ref, cmp.Or(maxMB, DefaultMaxFileMB)*bytesPerMB)
	}
}

// open finds a file, once however many parts name it, and records it as sent.
func (c *call) open(ctx context.Context, part, ref string, maxBytes int64) (*storedfile.File, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.deadline.IsZero() && c.limit > 0 {
		c.deadline = time.Now().Add(c.limit)
	}
	ctx, cancel := c.within(ctx)
	defer cancel()
	name := refscheme.Canon(strings.TrimSpace(ref))
	file, ok := c.found[name]
	if !ok {
		var err error
		if file, err = c.find(ctx, name, maxBytes); err != nil {
			return nil, err
		}
		c.found[name] = file
	}
	c.sent = append(c.sent, Sent{Part: part, Pin: file.Pin})
	return file, nil
}

// find is the file as the caller may read it, with its place to be sent from
// taken and its digest known.
func (c *call) find(ctx context.Context, name string, maxBytes int64) (*storedfile.File, error) {
	file, err := c.files.finder.Find(ctx, name, storedfile.Want{Version: c.versions[name], MaxBytes: maxBytes})
	if err != nil {
		return nil, explained(err)
	}
	if err := c.take(ctx); err != nil {
		return nil, err
	}
	if err := file.Digest(ctx); err != nil {
		return nil, fmt.Errorf("the file could not be read, and nothing was sent: %w", err)
	}
	return file, nil
}

// within is ctx held to the call's time limit.
func (c *call) within(ctx context.Context) (context.Context, context.CancelFunc) {
	if c.deadline.IsZero() {
		return context.WithCancel(ctx)
	}
	return context.WithDeadline(ctx, c.deadline)
}

// sending is the context a request holding stored files is sent on: the call's
// time limit, until the call has ended.
func sending(ctx context.Context) context.Context {
	c := callOf(ctx)
	if c == nil {
		return ctx
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	limited, cancel := c.within(ctx)
	c.cancel = cancel
	return limited
}

// explained adds to a file past the connection's limit the setting that raises
// it.
func explained(err error) error {
	if large, ok := errors.AsType[*storedfile.TooLargeError](err); ok {
		return fmt.Errorf("the file %s is %d bytes, and this connection sends files of at most %d MB (%s); nothing was sent",
			large.Reference, large.Size, large.Limit/bytesPerMB, KeyMaxFileMB)
	}
	return err
}

// take waits for a place to send from, until ctx ends. A call takes one place
// whatever it sends, so a body of several files cannot wait on itself.
func (c *call) take(ctx context.Context) error {
	if c.leave != nil {
		return nil
	}
	select {
	case c.files.places <- struct{}{}:
	case <-ctx.Done():
		return fmt.Errorf("the platform's %d other calls were sending stored files for all of this call's time limit, and nothing was sent; send it again: %w",
			cap(c.files.places), ctx.Err())
	}
	c.leave = sync.OnceFunc(func() { <-c.files.places })
	return nil
}

// left gives up the call's place, if it holds one.
func (c *call) left() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.leave != nil {
		c.leave()
		c.leave = nil
	}
}

func (c *call) done() {
	c.left()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil {
		c.cancel()
	}
}

// Answered gives up the place req's stored files were read from, once the
// upstream has answered or the sending has failed: reading the answer waits for
// nobody's file.
func Answered(req *http.Request) {
	if c := callOf(req.Context()); c != nil {
		c.left()
	}
}

// SentBy is what the call on ctx sent, nil for none and for a call whose
// arguments are not kept.
func SentBy(ctx context.Context) []Sent {
	c := callOf(ctx)
	if c == nil || c.silent {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.sent)
}

// Record puts what the call on ctx sent on its result's _meta: for the audit
// row, beside whatever facts are there, and for a host that will make the call
// again, the versions.
func Record(ctx context.Context, result *mcp.CallToolResult) {
	c := callOf(ctx)
	if c == nil || result == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.found) == 0 {
		return
	}
	if result.Meta == nil {
		result.Meta = mcp.Meta{}
	}
	versions := make(map[string]int, len(c.found))
	for name, file := range c.found {
		versions[name] = file.Version
	}
	result.Meta[storedfile.MetaVersions] = versions
	if c.silent {
		return
	}
	facts, _ := result.Meta[observability.MetaAuditResult].(map[string]any)
	facts = maps.Clone(facts)
	if facts == nil {
		facts = map[string]any{}
	}
	facts[AuditKey] = slices.Clone(c.sent)
	result.Meta[observability.MetaAuditResult] = facts
}

// AuditKey names the files a call sent among the facts its audit row records
// (parameters.result), which is where the call record reads them from.
const AuditKey = "files_sent"
