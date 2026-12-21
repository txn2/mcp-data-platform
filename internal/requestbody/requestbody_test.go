package requestbody

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/formdata"
	"github.com/txn2/mcp-data-platform/internal/storedfile"
	"github.com/txn2/mcp-data-platform/pkg/observability"
)

const contractRef = "mcp:resource:contract"

// shelf is the stored files a test's caller may read, by reference and
// version.
type shelf struct {
	mu    sync.Mutex
	files map[string][]string
	asked []string
	reads int
}

func (s *shelf) Find(_ context.Context, ref string, want storedfile.Want) (*storedfile.File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, ref)
	versions, ok := s.files[ref]
	if !ok {
		return nil, storedfile.ErrNotFound
	}
	v := want.Version
	if v == 0 {
		v = len(versions)
	}
	held := versions[v-1]
	if int64(len(held)) > want.MaxBytes {
		return nil, &storedfile.TooLargeError{Reference: ref, Size: int64(len(held)), Limit: want.MaxBytes}
	}
	return &storedfile.File{
		Reference: ref, Version: v, Size: int64(len(held)),
		Name: "contract.pdf", ContentType: "application/pdf",
		Bytes: func(context.Context) io.Reader {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.reads++
			return strings.NewReader(held)
		},
	}, nil
}

func sum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// received is a request as the upstream got it.
type received struct {
	length      int64
	contentType string
	body        []byte
}

// upstream answers every request, keeping what it was sent.
func upstream(t *testing.T) (*httptest.Server, *received) {
	t.Helper()
	got := &received{}
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*got = received{length: r.ContentLength, contentType: r.Header.Get("Content-Type"), body: body}
	}))
	t.Cleanup(srv.Close)
	return srv, got
}

// send encodes in, sends it, and returns what the upstream got.
func send(ctx context.Context, t *testing.T, in Input) *received {
	t.Helper()
	srv, got := upstream(t)
	body, err := Encode(ctx, in)
	require.NoError(t, err)
	req, err := body.Request(ctx, in.Method, srv.URL)
	require.NoError(t, err)
	req.Header.Set("Content-Type", body.ContentType)
	resp, err := srv.Client().Do(req)
	Answered(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	return got
}

func TestAStoredFileAsTheWholeBody(t *testing.T) {
	s := &shelf{files: map[string][]string{contractRef: {"%PDF-1", "%PDF-2 longer"}}}
	ctx, done := With(context.Background(), NewFiles(s, AtOnce), nil)
	defer done()
	got := send(ctx, t, Input{Method: http.MethodPut, Ref: " " + contractRef + " "})

	assert.Equal(t, "%PDF-2 longer", string(got.body))
	assert.Equal(t, int64(len("%PDF-2 longer")), got.length, "the request declares the file's size")
	assert.Equal(t, "application/pdf", got.contentType, "the file's own type")
	pin := storedfile.Pin{Reference: contractRef, Version: 2, Size: 13, SHA256: sum("%PDF-2 longer")}
	assert.Equal(t, []Sent{{Pin: pin}}, SentBy(ctx))
}

func TestAnEmptyStoredFileIsSent(t *testing.T) {
	s := &shelf{files: map[string][]string{contractRef: {""}}}
	ctx, done := With(context.Background(), NewFiles(s, AtOnce), nil)
	defer done()
	got := send(ctx, t, Input{Method: http.MethodPut, Ref: contractRef, Headers: map[string]string{"content-type": "text/csv"}})
	assert.Empty(t, got.body)
	assert.Equal(t, int64(0), got.length)
	assert.Equal(t, "text/csv", got.contentType, "the caller's type wins over the file's")
}

func TestAStoredFileAsAPart(t *testing.T) {
	s := &shelf{files: map[string][]string{contractRef: {"%PDF"}}}
	for name, value := range map[string]any{
		"object": map[string]any{
			"subject": "Contract", "document": map[string]any{"content_ref": contractRef},
			"copy": map[string]any{"content_ref": contractRef, "filename": "copy.pdf"},
		},
		"string of JSON": `{"subject": "Contract", "document": {"content_ref": "` + contractRef + `"},
			"copy": {"content_ref": "` + contractRef + `", "filename": "copy.pdf"}}`,
	} {
		for declared, headers := range map[string]map[string]string{
			formdata.MediaType: nil, "": {"Content-Type": formdata.MediaType},
		} {
			t.Run(name+" "+declared, func(t *testing.T) {
				s.asked = nil
				ctx, done := With(context.Background(), NewFiles(s, AtOnce), nil)
				defer done()
				got := send(ctx, t, Input{Method: http.MethodPost, Value: value, Declared: declared, Headers: headers})
				assert.Equal(t, int64(len(got.body)), got.length)
				assert.Equal(t, map[string]string{"subject": "|Contract", "document": "contract.pdf|%PDF", "copy": "copy.pdf|%PDF"}, parts(t, got))
				assert.Len(t, s.asked, 1, "a file two parts name is found once")
				assert.Equal(t, []string{"copy", "document"}, []string{SentBy(ctx)[0].Part, SentBy(ctx)[1].Part})
			})
		}
	}
}

// parts is a multipart body as an upstream reads it: filename|content by field.
func parts(t *testing.T, got *received) map[string]string {
	t.Helper()
	_, params, err := mime.ParseMediaType(got.contentType)
	require.NoError(t, err)
	r := multipart.NewReader(bytes.NewReader(got.body), params["boundary"])
	out := map[string]string{}
	for {
		p, err := r.NextPart()
		if errors.Is(err, io.EOF) {
			return out
		}
		require.NoError(t, err)
		held, err := io.ReadAll(p)
		require.NoError(t, err)
		out[p.FormName()] = p.FileName() + "|" + string(held)
	}
}

func TestWhatRefusesAStoredFile(t *testing.T) {
	s := &shelf{files: map[string][]string{contractRef: {strings.Repeat("x", 2<<20)}}}
	files := NewFiles(s, AtOnce)
	with := func() context.Context {
		ctx, done := With(context.Background(), files, nil)
		t.Cleanup(done)
		return ctx
	}
	noFiles, done := With(context.Background(), nil, nil)
	defer done()
	for name, tc := range map[string]struct {
		ctx  context.Context
		in   Input
		want string
	}{
		"body beside body_ref":     {with(), Input{Method: "POST", Value: "x", Ref: contractRef}, "both body and body_ref"},
		"an empty body beside it":  {with(), Input{Method: "POST", Value: "", Ref: contractRef}, "both body and body_ref"},
		"a method with no body":    {with(), Input{Method: "GET", Ref: contractRef}, "GET request sends no body"},
		"a multipart operation":    {with(), Input{Method: "POST", Ref: contractRef, Declared: formdata.MediaType}, "content_ref"},
		"no such file":             {with(), Input{Method: "POST", Ref: "mcp:resource:none"}, storedfile.ErrNotFound.Error()},
		"past the connection's MB": {with(), Input{Method: "POST", Ref: contractRef, MaxFileMB: 1}, "at most 1 MB (max_file_mb); nothing was sent"},
		"a deployment with none":   {noFiles, Input{Method: "POST", Ref: contractRef}, "keeps no stored files"},
		"no call prepared":         {context.Background(), Input{Method: "POST", Ref: contractRef}, "keeps no stored files"},
		"a call that may not":      {Without(with(), "a walk sends none"), Input{Method: "POST", Ref: contractRef}, "a walk sends none"},
		"a part of such a call": {Without(with(), "a walk sends none"), Input{
			Method: "POST", Declared: formdata.MediaType, Value: map[string]any{"f": map[string]any{"content_ref": contractRef}},
		}, "a walk sends none"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Encode(tc.ctx, tc.in)
			require.ErrorContains(t, err, tc.want)
			assert.Empty(t, SentBy(tc.ctx))
		})
	}
	assert.Zero(t, s.reads, "a refused file is not read")
	assert.Empty(t, files.places, "a refused call holds no place")
}

// The version a call was first answered is the version every later attempt
// sends, whatever has been saved since.
func TestACallMadeAgainSendsTheSameVersion(t *testing.T) {
	s := &shelf{files: map[string][]string{contractRef: {"first"}}}
	files := NewFiles(s, AtOnce)
	first, done := With(context.Background(), files, nil)
	assert.Equal(t, "first", string(send(first, t, Input{Method: "PUT", Ref: contractRef}).body))
	res := &mcp.CallToolResult{Meta: mcp.Meta{observability.MetaAuditResult: map[string]any{"pages_fetched": 1}}}
	Record(first, res)
	done()

	s.files[contractRef] = append(s.files[contractRef], "second")
	again, done := With(context.Background(), files, res.Meta)
	defer done()
	assert.Equal(t, "first", string(send(again, t, Input{Method: "PUT", Ref: contractRef}).body))

	assert.Equal(t, map[string]any{
		"pages_fetched": 1,
		AuditKey:        []Sent{{Reference: contractRef, Version: 1, Size: 5, SHA256: sum("first")}},
	}, res.Meta[observability.MetaAuditResult], "the audit facts keep what was there")
}

func TestACallWhoseArgumentsAreNotKeptNamesNoFile(t *testing.T) {
	s := &shelf{files: map[string][]string{contractRef: {"x"}}}
	ctx, done := With(callargs.With(context.Background(), callargs.Unreadable()), NewFiles(s, AtOnce), nil)
	defer done()
	send(ctx, t, Input{Method: "PUT", Ref: contractRef})
	assert.Nil(t, SentBy(ctx))
	res := &mcp.CallToolResult{}
	Record(ctx, res)
	assert.NotContains(t, res.Meta, observability.MetaAuditResult)
	assert.Equal(t, map[string]int{contractRef: 1}, res.Meta[storedfile.MetaVersions])
}

func TestRecordWithNothingSent(t *testing.T) {
	ctx, done := With(context.Background(), nil, nil)
	defer done()
	res := &mcp.CallToolResult{}
	Record(ctx, res)
	Record(context.Background(), res)
	Record(ctx, nil)
	assert.Nil(t, res.Meta)
	assert.Nil(t, SentBy(context.Background()))
}

// A call past the replica's places waits for one inside its own time limit,
// and takes it when a call before it has been answered.
func TestCallsWaitForAPlace(t *testing.T) {
	s := &shelf{files: map[string][]string{contractRef: {"x"}}}
	files := NewFiles(s, 1)
	first, done := With(context.Background(), files, nil)
	_, err := Encode(first, Input{Method: "PUT", Ref: contractRef})
	require.NoError(t, err)

	late, lateDone := With(context.Background(), files, nil)
	defer lateDone()
	Limit(late, time.Millisecond)
	_, err = Encode(late, Input{Method: "PUT", Ref: contractRef})
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.ErrorContains(t, err, "nothing was sent")

	waiting, waitingDone := With(context.Background(), files, nil)
	defer waitingDone()
	Limit(waiting, time.Hour)
	ended := make(chan error, 1)
	go func() {
		_, err := Encode(waiting, Input{Method: "PUT", Ref: contractRef})
		ended <- err
	}()
	done()
	require.NoError(t, <-ended)
}

// The place is given up once the upstream has answered, before the answer is
// read, and the call's time limit covers the request.
func TestTheAnswerFreesThePlace(t *testing.T) {
	s := &shelf{files: map[string][]string{contractRef: {"x"}}}
	files := NewFiles(s, 1)
	ctx, done := With(context.Background(), files, nil)
	defer done()
	Limit(ctx, time.Hour)
	srv, _ := upstream(t)
	body, err := Encode(ctx, Input{Method: "PUT", Ref: contractRef})
	require.NoError(t, err)
	assert.Len(t, files.places, 1)
	req, err := body.Request(ctx, "PUT", srv.URL)
	require.NoError(t, err)
	_, limited := req.Context().Deadline()
	assert.True(t, limited)
	resp, err := srv.Client().Do(req)
	Answered(req)
	require.NoError(t, err)
	assert.Empty(t, files.places)
	require.NoError(t, req.Context().Err(), "the answer can still be read")
	require.NoError(t, resp.Body.Close())
	done()
	require.ErrorIs(t, req.Context().Err(), context.Canceled)
}

// A request signed or sent again reads the file from its start.
func TestTheBodyIsReadAgain(t *testing.T) {
	s := &shelf{files: map[string][]string{contractRef: {"whole"}}}
	ctx, done := With(context.Background(), NewFiles(s, 1), nil)
	defer done()
	body, err := Encode(ctx, Input{Method: "PUT", Ref: contractRef})
	require.NoError(t, err)
	req, err := body.Request(ctx, "PUT", "https://api.example.com/")
	require.NoError(t, err)
	for range 2 {
		again, err := req.GetBody()
		require.NoError(t, err)
		held, err := io.ReadAll(again)
		require.NoError(t, err)
		assert.Equal(t, "whole", string(held))
		require.NoError(t, again.Close())
	}
	held, err := io.ReadAll(req.Body)
	require.NoError(t, err)
	assert.Equal(t, "whole", string(held))
}

func TestARequestThatCannotBeBuiltOrSent(t *testing.T) {
	_, err := Bytes([]byte("x"), "text/plain").Request(context.Background(), "PUT", "://")
	require.ErrorContains(t, err, "building request")
	req, err := Bytes([]byte("x"), "text/plain").Request(context.Background(), "PUT", "http://127.0.0.1:1/")
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	Answered(req)
	if err == nil {
		_ = resp.Body.Close()
	}
	require.Error(t, err)
}

func TestCallerContentType(t *testing.T) {
	for _, name := range []string{"Content-Type", "content-type", "CONTENT-TYPE"} {
		got, ok := CallerContentType(map[string]string{name: applicationJSON})
		assert.True(t, ok)
		assert.Equal(t, applicationJSON, got)
	}
	for _, h := range []map[string]string{nil, {"Accept-Language": "en"}} {
		_, ok := CallerContentType(h)
		assert.False(t, ok)
	}
}

func TestEncodeWithoutAFile(t *testing.T) {
	for name, tc := range map[string]struct {
		in          Input
		data, ctype string
	}{
		"nothing":                        {Input{Method: "POST"}, "", ""},
		"a method that sends none":       {Input{Method: "GET", Value: "x"}, "", ""},
		"text":                           {Input{Method: "POST", Value: "x"}, "x", textPlainUTF8},
		"an object":                      {Input{Method: "POST", Value: map[string]any{"a": 1}}, `{"a":1}`, applicationJSON},
		"JSON text for a JSON operation": {Input{Method: "POST", Value: `{"a":1}`, Declared: applicationJSON}, `{"a":1}`, applicationJSON},
		"plain text for one":             {Input{Method: "POST", Value: "x", Declared: applicationJSON}, "x", textPlainUTF8},
		"an object for one":              {Input{Method: "POST", Value: []any{1}, Declared: applicationJSON}, "[1]", applicationJSON},
		"text for another type":          {Input{Method: "POST", Value: "<a/>", Declared: "application/xml"}, "<a/>", "application/xml"},
		"an object for another type":     {Input{Method: "POST", Value: []any{1}, Declared: "application/xml"}, "[1]", applicationJSON},
		"the caller's type":              {Input{Method: "POST", Value: "x", Declared: applicationJSON, Headers: map[string]string{"Content-Type": "a/b"}}, "x", textPlainUTF8},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := Encode(context.Background(), tc.in)
			require.NoError(t, err)
			assert.Equal(t, tc.data, string(got.Data()))
			assert.Equal(t, tc.ctype, got.ContentType)
		})
	}
	_, err := Encode(context.Background(), Input{Method: "POST", Value: make(chan int)})
	require.ErrorContains(t, err, "encoding body as JSON")
}

func TestMaxFileMB(t *testing.T) {
	for name, tc := range map[string]struct {
		raw  any
		want int64
	}{
		"unset": {nil, 100}, "cleared in a form": {"", 100}, "the least": {float64(1), 1}, "the most": {2048, 2048}, "text": {"250", 250},
		"zero": {0, -1}, "past the most": {float64(9000), -1}, "a fraction": {1.5, -1}, "not a number": {"lots", -1},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := MaxFileMB(map[string]any{KeyMaxFileMB: tc.raw})
			if tc.want < 0 {
				require.ErrorContains(t, err, "max_file_mb must be a whole number from 1 to 2048")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
	got, err := MaxFileMB(map[string]any{})
	require.NoError(t, err)
	assert.Equal(t, int64(DefaultMaxFileMB), got)
}
