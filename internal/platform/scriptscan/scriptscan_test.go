package scriptscan

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"go.starlark.net/starlark"

	s3client "github.com/txn2/mcp-s3/pkg/client"

	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// fakeScanner finds every file that contains "bad" infected.
type fakeScanner struct {
	scanned []string
	// midway runs after each part of a stored file is read.
	midway func()
}

func (f *fakeScanner) Scan(_ context.Context, source string, data []byte) filescan.Result {
	f.scanned = append(f.scanned, source+":"+string(data))
	if strings.Contains(string(data), "bad") {
		return filescan.Result{Verdict: filescan.VerdictInfected, Signature: "Bad.File"}
	}
	return filescan.Result{Verdict: filescan.VerdictClean}
}

// ScanFile reads the file the way a scan does and scans what it read.
func (f *fakeScanner) ScanFile(ctx context.Context, source string, file filescan.File) filescan.Result {
	var data []byte
	const two = 2
	for offset := int64(0); offset < file.Size; offset += two {
		part, err := file.Part(ctx, offset, min(two, file.Size-offset))
		if err != nil {
			return filescan.Result{Verdict: filescan.VerdictError, Message: err.Error()}
		}
		data = append(data, part...)
		if f.midway != nil {
			f.midway()
		}
	}
	if err := file.Unchanged(ctx); err != nil {
		return filescan.Result{Verdict: filescan.VerdictError, Message: err.Error()}
	}
	return f.Scan(ctx, source+"/"+file.Name, data)
}

// fakeCalls answers calls by name, and keeps the arguments it was sent.
type fakeCalls struct {
	answers map[string]map[string]any
	err     error
	args    []map[string]any
}

func (f *fakeCalls) CallTool(_ context.Context, name string, args map[string]any) (map[string]any, error) {
	f.args = append(f.args, args)
	if f.err != nil {
		return nil, f.err
	}
	return f.answers[name], nil
}

// eval runs one expression with the member bound.
func eval(t *testing.T, h Host, src string) (map[string]string, error) {
	t.Helper()
	h.Ctx = t.Context()
	v, err := starlark.Eval(&starlark.Thread{}, "test", src, starlark.StringDict{"scan": starlark.NewBuiltin(Capability, h.Scan)}) //nolint:staticcheck // the test evaluates one expression
	if err != nil {
		return nil, fmt.Errorf("eval: %w", err)
	}
	out := map[string]string{}
	d, ok := v.(*starlark.Dict)
	if !ok {
		t.Fatalf("scan answered a %s", v.Type())
	}
	for _, kv := range d.Items() {
		k, _ := starlark.AsString(kv[0])
		out[k], _ = starlark.AsString(kv[1])
	}
	return out, nil
}

const (
	fileURI = "mcp://user/jane/in/drawing.bin"
	fileKey = "k/1"
)

// library is one stored file: its row by address, and its object in storage.
type library struct {
	row     *resource.Resource
	object  []byte
	etag    string
	rowErr  error
	partErr error
}

func (l *library) GetByURI(context.Context, string) (*resource.Resource, error) {
	if l.rowErr != nil {
		return nil, l.rowErr
	}
	row := *l.row
	return &row, nil
}

func (*library) GetObjectRange(context.Context, string, string, int64, int64) (body []byte, size int64, err error) {
	return nil, 0, errors.New("a scan reads parts")
}

func (l *library) GetObjectPart(_ context.Context, bucket, key string, offset, length int64) (*s3client.ObjectContent, error) {
	if l.partErr != nil {
		return nil, l.partErr
	}
	if bucket != "files" || key != fileKey {
		return nil, errors.New("no such object")
	}
	return &s3client.ObjectContent{Body: l.object[offset:min(offset+length, int64(len(l.object)))], Size: int64(len(l.object)), ETag: l.etag}, nil
}

// install keeps content as the one stored file the run can find.
func install(content string) (*library, *fakeCalls) {
	l := &library{
		row:    &resource.Resource{ID: "r1", URI: fileURI, S3Key: fileKey, SizeBytes: int64(len(content))},
		object: []byte(content), etag: "e1",
	}
	scriptsession.InstallResourceStreams(scriptsession.ResourceStreams{Store: l, Ranges: l, Bucket: "files"})
	return l, &fakeCalls{answers: map[string]map[string]any{scriptsession.ResourceRecord: {"uri": fileURI, "resource_id": "r1"}}}
}

func TestScan_InARun(t *testing.T) {
	const ref = "mcp:resource:r1"
	_, stored := install("bad")
	for name, tc := range map[string]struct {
		src, verdict, signature, scanned string
		calls                            *fakeCalls
		kept                             []string
	}{
		"bytes":    {src: `scan(b"a bad file")`, verdict: "infected", signature: "Bad.File", scanned: "script:a bad file", kept: []string{"size", "sha256"}},
		"text":     {src: `scan(content="fine")`, verdict: "clean", scanned: "script:fine", kept: []string{"size", "sha256"}},
		"resource": {src: `scan(resource=" ` + ref + ` ")`, verdict: "infected", signature: "Bad.File", scanned: "script/drawing.bin:bad", calls: stored, kept: []string{"resource"}},
	} {
		t.Run(name, func(t *testing.T) {
			scanner, calls := &fakeScanner{}, tc.calls
			if calls == nil {
				calls = &fakeCalls{}
			}
			var tool string
			var args, answer map[string]any
			got, err := eval(t, Host{Scanner: scanner, Calls: calls, Record: func(name string, a, out map[string]any, _ error) {
				tool, args, answer = name, a, out
			}}, tc.src)
			if err != nil {
				t.Fatal(err)
			}
			if want := map[string]string{"verdict": tc.verdict, "signature": tc.signature, "message": ""}; !reflect.DeepEqual(got, want) {
				t.Errorf("scan = %v, want %v", got, want)
			}
			if !reflect.DeepEqual(scanner.scanned, []string{tc.scanned}) {
				t.Errorf("scanned %q", scanner.scanned)
			}
			if tool != Capability || answer["verdict"] != tc.verdict || len(args) != len(tc.kept) {
				t.Errorf("recorded %s %v -> %v", tool, args, answer)
			}
			for _, k := range tc.kept {
				if _, ok := args[k]; !ok {
					t.Errorf("the recording keeps no %s: %v", k, args)
				}
			}
			if s := fmt.Sprint(args, answer); strings.Contains(s, "bad") || strings.Contains(s, base64.StdEncoding.EncodeToString([]byte("bad"))) {
				t.Errorf("the recording keeps the file: %s", s)
			}
		})
	}
}

// Whatever keeps a scan from a verdict is the verdict error, and the script
// goes on.
func TestScan_NeverCleanWithoutAVerdict(t *testing.T) {
	install("fine")
	for name, tc := range map[string]struct {
		h         Host
		src, want string
	}{
		"no scanner":            {Host{}, `scan(b"x")`, "no file scanner is set"},
		"an unreadable one":     {Host{Scanner: &fakeScanner{}, Calls: &fakeCalls{err: errors.New("no resource the run can read is at mcp://x")}}, `scan(resource="mcp://x")`, "no resource the run can read is at mcp://x"},
		"a record of nothing":   {Host{Scanner: &fakeScanner{}, Calls: &fakeCalls{}}, `scan(resource="mcp://x")`, "no resource the run can read is at "},
		"nothing to read it by": {Host{Scanner: &fakeScanner{}}, `scan(resource="mcp://x")`, "resources cannot be read here"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := eval(t, tc.h, tc.src)
			if err != nil || got["verdict"] != "error" || got["message"] != tc.want {
				t.Errorf("scan = %v, %v", got, err)
			}
		})
	}
}

func TestScan_Arguments(t *testing.T) {
	for _, src := range []string{`scan()`, `scan(None)`, `scan(b"x", resource="mcp://x")`, `scan(3)`, `scan(b"x", "a", "b")`} {
		if got, err := eval(t, Host{Scanner: &fakeScanner{}}, src); err == nil || !strings.Contains(err.Error(), Capability) {
			t.Errorf("%s = %v, %v", src, got, err)
		}
	}
}

func TestScan_InATest(t *testing.T) {
	answers := func(a map[string]any) *fakeCalls {
		return &fakeCalls{answers: map[string]map[string]any{Capability: a}}
	}
	scanner := &fakeScanner{}
	calls := answers(map[string]any{"verdict": "infected", "signature": "Declared"})
	got, err := eval(t, Host{Testing: true, Calls: calls, Scanner: scanner}, `scan(b"x")`)
	if err != nil || got["verdict"] != "infected" || got["signature"] != "Declared" || got["message"] != "" {
		t.Errorf("scan = %v, %v", got, err)
	}
	if len(scanner.scanned) != 0 {
		t.Error("a test reached the scanner")
	}
	if calls.args[0]["size"] != 1 {
		t.Errorf("a declared answer is matched on %v", calls.args[0])
	}
	for name, h := range map[string]Host{
		"a verdict no scan gives": {Testing: true, Calls: answers(map[string]any{"verdict": "ok"})},
		"no verdict":              {Testing: true, Calls: answers(nil)},
		"no answer":               {Testing: true, Calls: &fakeCalls{err: errors.New("nothing was recorded")}},
		"nothing to answer":       {Testing: true},
	} {
		if got, err := eval(t, h, `scan(b"x")`); err == nil {
			t.Errorf("%s: scan = %v", name, got)
		}
	}
}

// A stored file is clean only when all of it was read, of the size its record
// says, from one object that is still the file's when the scan ends.
func TestScan_AStoredFileThatChanges(t *testing.T) {
	changed := filescan.ErrChanged.Error()
	for name, tc := range map[string]struct {
		edit    func(*library)
		midway  func(*library)
		message string
	}{
		"unchanged":                  {},
		"another size than its row":  {edit: func(l *library) { l.object = append(l.object, '!') }, message: changed},
		"an object written over":     {midway: func(l *library) { l.etag = "e2" }, message: changed},
		"a new version":              {midway: func(l *library) { l.row = &resource.Resource{ID: "r1", S3Key: "k/2", SizeBytes: 4} }, message: changed},
		"another file's address now": {midway: func(l *library) { l.row = &resource.Resource{ID: "r2", S3Key: fileKey, SizeBytes: 4} }, message: changed},
		"a deleted file":             {midway: func(l *library) { l.rowErr = errors.New("gone") }, message: "reading the file's record again: gone"},
		"storage down":               {edit: func(l *library) { l.partErr = errors.New("down") }, message: "reading the stored file: down"},
		"not the file the run found": {edit: func(l *library) { l.row.ID = "r2" }, message: "no resource the run can read is at " + fileURI},
		"no row":                     {edit: func(l *library) { l.rowErr = errors.New("gone") }, message: "no resource the run can read is at " + fileURI},
	} {
		t.Run(name, func(t *testing.T) {
			l, calls := install("fine")
			if tc.edit != nil {
				tc.edit(l)
			}
			scanner := &fakeScanner{}
			if tc.midway != nil {
				scanner.midway = func() { tc.midway(l) }
			}
			got, err := eval(t, Host{Scanner: scanner, Calls: calls}, `scan(resource="mcp:resource:r1")`)
			if err != nil {
				t.Fatal(err)
			}
			if clean := tc.message == ""; (got["verdict"] == "clean") != clean || got["message"] != tc.message {
				t.Errorf("scan = %v, want message %q", got, tc.message)
			}
		})
	}
	t.Run("an empty file", func(t *testing.T) {
		_, calls := install("")
		if got, err := eval(t, Host{Scanner: &fakeScanner{}, Calls: calls}, `scan(resource="mcp:resource:r1")`); err != nil || got["verdict"] != "clean" {
			t.Errorf("scan = %v, %v", got, err)
		}
	})
	t.Run("storage that reads no parts", func(t *testing.T) {
		l, calls := install("fine")
		scriptsession.InstallResourceStreams(scriptsession.ResourceStreams{Store: l, Ranges: struct{ tablecsv.RangeGetter }{l}, Bucket: "files"})
		got, err := eval(t, Host{Scanner: &fakeScanner{}, Calls: calls}, `scan(resource="mcp:resource:r1")`)
		if err != nil || got["verdict"] != "error" || got["message"] != errNoStreams.Error() {
			t.Errorf("scan = %v, %v", got, err)
		}
	})
}
