package apigateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/requestbody"
	"github.com/txn2/mcp-data-platform/internal/storedfile"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/observability"
)

const (
	contractRef  = "mcp:resource:r1"
	contractText = "%PDF {{secret:portal_password}} mcp:resource:r2"
)

// cabinet holds one stored file, counts who asks for it, and says there is
// nothing at any other reference.
type cabinet struct {
	mu    sync.Mutex
	asked []string
}

func (c *cabinet) Find(_ context.Context, ref string, want storedfile.Want) (*storedfile.File, error) {
	c.mu.Lock()
	c.asked = append(c.asked, fmt.Sprintf("%s@%d", ref, want.Version))
	c.mu.Unlock()
	if ref != contractRef {
		return nil, fmt.Errorf("reading %q: %w", ref, storedfile.ErrNotFound)
	}
	size := int64(len(contractText))
	if want.MaxBytes < size {
		return nil, &storedfile.TooLargeError{Reference: ref, Size: size, Limit: want.MaxBytes}
	}
	digest := sha256.Sum256([]byte(contractText))
	return &storedfile.File{
		Reference: contractRef, Version: 3, Size: size, SHA256: hex.EncodeToString(digest[:]),
		Name: "contract.pdf", ContentType: "application/pdf",
		Bytes: func(context.Context) io.Reader { return strings.NewReader(contractText) },
	}, nil
}

func (c *cabinet) opened() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.asked...)
}

// filesToolkit is a gateway over one upstream that echoes what it is sent, and
// a cabinet its calls send from.
func filesToolkit(t *testing.T) (*Toolkit, *echoUpstream, *cabinet) {
	t.Helper()
	tk, up := secretsToolkit(t, fakeSecrets{})
	files := &cabinet{}
	tk.SetFiles(requestbody.NewFiles(files, requestbody.AtOnce))
	return tk, up, files
}

func sentContract(part string) requestbody.Sent {
	digest := sha256.Sum256([]byte(contractText))
	return requestbody.Sent{
		Part:      part,
		Reference: contractRef, Version: 3, Size: int64(len(contractText)), SHA256: hex.EncodeToString(digest[:]),
	}
}

// TestInvokeSendsAStoredFile: the whole body or one part of a form is the
// file's bytes, with a placeholder and a reference inside it sent as written;
// the answer and the audit facts name the version and never the bytes.
func TestInvokeSendsAStoredFile(t *testing.T) {
	form := map[string]any{"subject": "Contract", "document": map[string]any{"content_ref": contractRef}}
	asText, err := json.Marshal(form)
	require.NoError(t, err)
	multipartHeader := map[string]string{"Content-Type": "multipart/form-data"}
	for name, tc := range map[string]struct {
		in   InvokeInput
		part string
	}{
		"whole body":                {InvokeInput{BodyRef: contractRef}, ""},
		"one part, an object":       {InvokeInput{Body: form, Headers: multipartHeader}, "document"},
		"one part, a JSON string":   {InvokeInput{Body: string(asText), Headers: multipartHeader}, "document"},
		"the reference with spaces": {InvokeInput{BodyRef: " " + contractRef + " "}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			tk, up, files := filesToolkit(t)
			tc.in.Connection, tc.in.Method, tc.in.Path = "grid", "PUT", "/files/contract.pdf"
			ctx := mcpcontext.WithPersona(context.Background(), "analyst")
			res, payload, err := tk.handleInvoke(ctx, nil, tc.in)
			require.NoError(t, err)
			require.False(t, res.IsError, textOf(res))
			out, _ := payload.(InvokeOutput)
			want := []requestbody.Sent{sentContract(tc.part)}
			assert.Equal(t, want, out.FilesSent)
			require.Len(t, up.requests(), 1)
			assert.Contains(t, up.requests()[0], contractText)
			assert.Equal(t, []string{contractRef + "@0"}, files.opened(), "the file is resolved once, and nothing inside it is")
			facts, _ := res.Meta[observability.MetaAuditResult].(map[string]any)
			assert.Equal(t, want, facts[requestbody.AuditKey])
			raw, err := json.Marshal(res.Meta)
			require.NoError(t, err)
			assert.NotContains(t, string(raw), "PDF", "what is recorded holds no byte of the file")
		})
	}
}

// TestInvokeRefusesAStoredFile: each refusal comes before the upstream is
// contacted, and one that the policy makes comes before the file is looked
// for.
func TestInvokeRefusesAStoredFile(t *testing.T) {
	multipartHeader := map[string]string{"Content-Type": "multipart/form-data"}
	part := func(spec map[string]any) map[string]any { return map[string]any{"document": spec} }
	for name, tc := range map[string]struct {
		in     InvokeInput
		denied bool
		says   []string
		asked  int
	}{
		"a file the caller cannot open": {
			in: InvokeInput{BodyRef: "mcp:resource:nobody"}, asked: 1,
			says: []string{`mcp:resource:nobody`, "there is no stored file you can read at that reference"},
		},
		"the policy first": {
			in: InvokeInput{BodyRef: "mcp:resource:nobody"}, denied: true, says: []string{"not authorized"},
		},
		"body and body_ref": {
			in: InvokeInput{Body: "x", BodyRef: contractRef}, says: []string{"both body and body_ref"},
		},
		"content and content_ref": {
			in:   InvokeInput{Body: part(map[string]any{"content": "x", "content_ref": contractRef}), Headers: multipartHeader},
			says: []string{"sets both content and content_ref"},
		},
		"a page walk": {
			in:   InvokeInput{BodyRef: contractRef, Paginate: &PaginateInput{Items: "data", CursorParam: "cursor", In: "query"}},
			says: []string{"a page walk (paginate) sends no stored file"},
		},
		"a method with no body": {
			in: InvokeInput{Method: "GET", BodyRef: contractRef}, says: []string{"a GET request sends no body"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			tk, up, files := filesToolkit(t)
			if tc.denied {
				tk.SetRoutePolicy(denyAllRoutePolicy{})
			}
			tc.in.Connection, tc.in.Path = "grid", "/files/contract.pdf"
			if tc.in.Method == "" {
				tc.in.Method = "PUT"
			}
			_, refusal := invokeOut(context.Background(), t, tk, tc.in)
			for _, says := range tc.says {
				assert.Contains(t, refusal, says)
			}
			assert.Empty(t, up.requests(), "nothing is sent")
			assert.Len(t, files.opened(), tc.asked)
		})
	}
}

// TestInvokeDoesNotQuoteASecretNamedAsAFile: a placeholder where a reference
// belongs is filled like any other part of the body, and the refusal that
// follows does not give its value.
func TestInvokeDoesNotQuoteASecretNamedAsAFile(t *testing.T) {
	tk, _, _ := filesToolkit(t)
	ctx := mcpcontext.WithPersona(context.Background(), "analyst")
	_, refusal := invokeOut(ctx, t, tk, InvokeInput{
		Connection: "grid", Method: "POST", Path: "/envelopes", Headers: map[string]string{"Content-Type": "multipart/form-data"},
		Body: map[string]any{"document": map[string]any{"content_ref": "{{secret:portal_password}}"}},
	})
	assert.Contains(t, refusal, "there is no stored file")
	for _, value := range []string{`s3cr"et/pw`, `s3cr\"et/pw`, `s3cr\\\"et/pw`, `s3cr%22et%2Fpw`} {
		assert.NotContains(t, refusal, value)
	}
}

// TestInvokeHoldsAFileToTheConnectionsSetting names the setting that raises
// the limit.
func TestInvokeHoldsAFileToTheConnectionsSetting(t *testing.T) {
	tk, up, _ := filesToolkit(t)
	large := &largeCabinet{size: 2<<20 + 1}
	tk.SetFiles(requestbody.NewFiles(large, 1))
	require.NoError(t, tk.AddConnection("small", map[string]any{"base_url": up.url, "max_file_mb": 2}))
	_, refusal := invokeOut(context.Background(), t, tk, InvokeInput{Connection: "small", Method: "PUT", Path: "/f", BodyRef: contractRef})
	assert.Contains(t, refusal, "2097153 bytes")
	assert.Contains(t, refusal, "at most 2 MB (max_file_mb)")
	assert.Empty(t, up.requests())
	_, err := ParseConfig(map[string]any{"base_url": up.url, "max_file_mb": 9000})
	assert.ErrorContains(t, err, "1 to 2048")
}

// largeCabinet holds a file of a size it is never read to.
type largeCabinet struct{ size int64 }

func (l *largeCabinet) Find(_ context.Context, ref string, want storedfile.Want) (*storedfile.File, error) {
	if l.size > want.MaxBytes {
		return nil, &storedfile.TooLargeError{Reference: ref, Size: l.size, Limit: want.MaxBytes}
	}
	return nil, storedfile.ErrNotFound
}

// TestRawPassthroughSendsAStoredFile: a call whose answer is streamed to a
// client sends its file as any other does.
func TestRawPassthroughSendsAStoredFile(t *testing.T) {
	tk, up, _ := filesToolkit(t)
	sink := newCaptureSink()
	ctx := WithRawPassthrough(context.Background(), &RawPassthrough{Sink: sink})
	res, _, err := tk.handleInvoke(ctx, nil, InvokeInput{Connection: "grid", Method: "PUT", Path: "/f", BodyRef: contractRef})
	require.NoError(t, err)
	require.False(t, res.IsError, textOf(res))
	require.Len(t, up.requests(), 1)
	assert.Contains(t, up.requests()[0], contractText)
	facts, _ := res.Meta[observability.MetaAuditResult].(map[string]any)
	assert.Equal(t, []requestbody.Sent{sentContract("")}, facts[requestbody.AuditKey])
}

// TestExportSendsAStoredFile: an export sends one at the version its _meta
// names, answers with it, and its provenance names the reference.
func TestExportSendsAStoredFile(t *testing.T) {
	up := &echoUpstream{}
	srv := httptest.NewServer(http.HandlerFunc(up.serve))
	t.Cleanup(srv.Close)
	store := &fakeExportAssetStore{}
	deps := defaultExportDeps(store, &fakeExportVersionStore{}, &fakeExportS3Client{})
	tk := buildExportTestToolkit(t, srv.URL, &deps)
	files := &cabinet{}
	tk.SetFiles(requestbody.NewFiles(files, 1))
	req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Meta: mcp.Meta{storedfile.MetaVersions: map[string]any{contractRef: float64(3)}}}}
	res, payload, err := tk.handleExport(context.Background(), req, exportInput{
		Connection: "crm", Method: "PUT", Path: "/files/contract.pdf", BodyRef: contractRef, Name: "Receipt",
	})
	require.NoError(t, err)
	require.False(t, res.IsError, textOf(res))
	assert.Equal(t, []string{contractRef + "@3"}, files.opened())
	require.Len(t, up.requests(), 1)
	assert.Contains(t, up.requests()[0], contractText)
	out, _ := payload.(*exportOutput)
	require.NotNil(t, out)
	assert.Equal(t, []requestbody.Sent{sentContract("")}, out.FilesSent)
	facts, _ := res.Meta[observability.MetaAuditResult].(map[string]any)
	assert.Equal(t, []requestbody.Sent{sentContract("")}, facts[requestbody.AuditKey])
}

// TestASessionThatEndedSendsTheSameFileAgain: the upstream refuses the first
// session, and the call is made again after a new sign-in with the whole file,
// resolved once.
func TestASessionThatEndedSendsTheSameFileAgain(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	signIns := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/signin" {
			signIns++
			_, _ = fmt.Fprintf(w, `{"credentials":{"token":"tok%d"}}`, signIns)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(raw))
		if r.Header.Get("X-Auth") == "tok1" {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	t.Cleanup(srv.Close)
	tk, _, files := filesToolkit(t)
	require.NoError(t, tk.AddConnection("vendor", map[string]any{
		"base_url": srv.URL, "auth_mode": "session_login", "session_login_url": "/signin",
		"session_login_body": `{"secret":"{{secret}}"}`, "session_login_secret": "pat-secret",
		"session_token_source": "body:credentials.token", "session_token_header": "X-Auth",
	}))
	out, refusal := invokeOut(context.Background(), t, tk, InvokeInput{Connection: "vendor", Method: "PUT", Path: "/f", BodyRef: contractRef})
	require.Empty(t, refusal)
	assert.Equal(t, http.StatusOK, out.Status)
	assert.Equal(t, []string{contractText, contractText}, bodies)
	assert.Len(t, files.opened(), 1)
}

// TestAStoredEnvelopeIsSentAsTheOperationsMedia: a stored file named as a SOAP
// operation's body is the envelope as it is, sent as the operation's own media
// type and action rather than the file's, and one that is not there is refused.
func TestAStoredEnvelopeIsSentAsTheOperationsMedia(t *testing.T) {
	sop := resolveSOAPOperation(soapSpecFor(t, soapFixtureWSDL), http.MethodPost, soapDocumentPath)
	require.NotNil(t, sop)
	ctx, done := requestbody.With(context.Background(), requestbody.NewFiles(&cabinet{}, requestbody.AtOnce), nil)
	defer done()

	enc, headers, err := encodeFor(ctx, sop, requestbody.Input{Method: http.MethodPost, Ref: contractRef, Declared: "application/json"})
	require.NoError(t, err)
	assert.Equal(t, sop.contentType(), enc.ContentType)
	assert.NotContains(t, enc.ContentType, "pdf")
	assert.Contains(t, fmt.Sprint(headers), "urn:acme:orders/GetOrder")

	_, _, err = encodeFor(ctx, sop, requestbody.Input{Method: http.MethodPost, Ref: "mcp:resource:gone"})
	assert.Error(t, err)
}
