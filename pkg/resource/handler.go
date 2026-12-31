package resource

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"

	"github.com/txn2/mcp-data-platform/internal/indexpolicy"
	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/pkg/blobserve"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
)

// maxFormFieldBytes bounds one metadata field of an upload form.
//
// Every field the create route reads is validated far under this -- the
// longest is a 2000-rune description -- so the bound is not the validator. It
// is what keeps a part labeled "description" from being a file in disguise,
// now that the form is walked part by part and no longer has a parser holding
// a total in front of it.
const maxFormFieldBytes = 64 << 10

// filePartName is the form field the uploaded file arrives under, on both
// write routes.
const filePartName = "file"

// msgFilePartLast is what a caller is told when the form put a part behind the
// file. It names the order to send rather than the mechanism, which is that
// the file part is handed to the uploader where it is found.
const msgFilePartLast = "the file part must be the last part of the form; " +
	"send every other field before it"

// multipartFramingBytes is the headroom the request body is allowed over the
// upload ceiling, for what multipart encoding adds around the file: the
// boundary and part headers, and the metadata parts beside it (a display name,
// a description, a path and tags, each bounded by its own validator well under
// this). Without it a file of exactly the ceiling overruns the body bound and
// is refused as a malformed form, which names neither the size nor the limit
// -- so the file-size check below is what refuses an oversize upload, and this
// bound is only the backstop against a body with no end.
const multipartFramingBytes = 64 << 10

// Common response message constants.
const (
	msgError          = "error"
	msgUnauthorized   = "unauthorized"
	msgNotFound       = "not found"
	pathParamID       = "id"
	headerContentType = "Content-Type"
	// mimeTypeOctetStream is the MIME type used as a fallback when an
	// upload omits Content-Type and as a sentinel in tests.
	mimeTypeOctetStream = "application/octet-stream"
)

// Deps holds the dependencies for the resource HTTP handler.
type Deps struct {
	Store     Store
	S3Client  S3Client
	S3Bucket  string
	URIScheme string          // defaults to "mcp" if empty
	OnCreate  func(*Resource) // called after successful create to register with MCP
	OnDelete  func(string)    // called after successful delete with URI to unregister
	// OnDeleteID is called after a successful delete with the resource's ID,
	// so a consumer keyed on the record rather than on its MCP URI can clean
	// up after it -- the tables registered over its file (#1327). Separate
	// from OnDelete because that one exists to unregister an MCP resource and
	// is keyed on the URI it was registered under.
	OnDeleteID func(context.Context, string)
	// OnRevised is called after a revision moves the resource's head -- a
	// replacement or a restore -- with the version number it was recorded as,
	// so the tables registered over the file follow it (#1536). It returns
	// what happened to each table, which the response carries; the revision
	// is never failed by it. Nil on a deployment that cannot register tables.
	OnRevised func(ctx context.Context, id string, version int) []string

	// Folders stores folders as rows of their own (#1872). Absent on a store
	// that does not implement FolderStore, which leaves the folder create and
	// delete routes answering 503 and a folder move rewriting resources alone.
	Folders FolderStore
	// People lists every person's library, for an administrator's People
	// folder. Absent answers 503 on that route.
	People PeopleLister

	// Versions records content revisions. Absent on a deployment whose store
	// does not implement VersionStore, which disables the revision and version
	// routes (503) and leaves create, metadata edits, and reads unaffected.
	Versions VersionStore
	// MaxVersions is the retention cap; non-positive selects DefaultMaxVersions.
	MaxVersions int
	// IndexPolicy decides how a written file is indexed for search from the
	// writer's request and the operator's resources.index rules (#2111). Nil
	// applies the built-in rules alone.
	IndexPolicy *indexpolicy.Resolver
	// MaxUploadBytes is the largest file the write routes accept, from
	// resources.managed.max_upload_bytes; non-positive selects MaxUploadBytes
	// (#1628). It bounds the bytes a write will stream, not the bytes it
	// holds: the file goes from the request into the multipart uploader
	// without being assembled anywhere (#1631).
	MaxUploadBytes int64
	// UploadLimit is the limit in force where one can be saved over
	// MaxUploadBytes, read for each upload (#3572); nil is MaxUploadBytes.
	UploadLimit func(ctx context.Context) int64
	// ReadRecorder audits served content reads. Absent when audit is disabled,
	// which silences read events without affecting the reads themselves.
	ReadRecorder ReadRecorder
	// Usage supplies audit-derived read counts for the detail read. Absent when
	// audit is disabled, which leaves the usage field off the response.
	Usage UsageReader
	// OnSites is the sites that make pages from a file (#3253), nil when none
	// does, naming only the ones the caller can open. Absent on a deployment
	// with no sites, which leaves the field off the detail read.
	OnSites func(ctx context.Context, claims *Claims, res *Resource) (names []string, others bool, err error)
	// MoveRecorder audits a resource refiled into another library. Absent when
	// audit is disabled, which silences the event without affecting the move.
	MoveRecorder MoveRecorder
	// DeleteRecorder audits a resource deleted, one event per file (#3081).
	// Absent when audit is disabled, which silences the event and not the
	// delete.
	DeleteRecorder deleteRecorder
	// Trash keeps a deleted file; nil deletes it for good.
	Trash trash
	// Discussion is where a file named filename goes that is uploaded into the
	// discussion of a project's page (#3595): its library, folder and filename,
	// and what admits it. An error with a Refused method is what the caller is
	// answered with. Nil answers such an upload 503.
	Discussion func(ctx context.Context, claims *Claims, pageID, filename string) (*NewResource, error)
	// AdmitRevision judges the stored content of a file's next version before
	// it is recorded, as NewResource.Admit does a new file (#3595): an error
	// deletes the content and is the revision's. Nil judges nothing.
	AdmitRevision func(ctx context.Context, res *Resource) error
	// Producers records what wrote each resource (#1569): the script, session
	// or person behind the create and behind every content revision since.
	// Absent on a deployment with no database, which records nothing and
	// leaves the writes themselves unaffected.
	Producers producedby.Store
	// DownloadLink mints the short-lived link anybody holding it downloads a
	// file from (#2847), the portal's Copy link: its URL and expiry, of the
	// kind expires names (single_download or 6h; empty is single_download).
	// Nil on a deployment that cannot sign or name one, which answers 503.
	DownloadLink func(res *Resource, expires string) (url string, expiresAt time.Time, err error)
	// ZipLink mints one link to a zip of several files (#3089), the portal's
	// Download and Copy link for a selection: named name, with each file's
	// entry its path below folder's path in the folder library, and kept
	// with by, who minted it. Nil answers 503, as DownloadLink's absence does.
	// whole marks a selection holding folders, whose files are bounded by
	// bytes rather than count (#3153).
	ZipLink func(ctx context.Context, by, name string, folder ScopeFilter, path string, files []*Resource, whole bool, expires string) (url string, expiresAt time.Time, err error)
}

// refusedUpload is an upload turned away, with the status it is answered with.
type refusedUpload interface {
	error
	Refused() (status int, msg string)
}

// ClaimsExtractor extracts resource Claims from an HTTP request.
// Provided by the platform auth middleware.
type ClaimsExtractor func(r *http.Request) (*Claims, error)

// ErrForbidden signals that authentication succeeded at the credential level
// but the request is refused for a policy reason the client can recover from
// without re-authenticating — specifically a CSRF-token failure on a
// cookie-authenticated mutation. A ClaimsExtractor returns it so the handler
// responds 403 (not 401), matching the admin/portal surfaces and preventing
// the SPA from force-logging-out the user on a recoverable CSRF error.
var ErrForbidden = errors.New("forbidden")

// refusal is an error a ClaimsExtractor returns for what the caller's persona
// allows, answered 403 with Refusal's words (#2744): what is turned off and
// where it is turned on.
type refusal interface{ Refusal() string }

// Handler provides HTTP endpoints for resource CRUD.
type Handler struct {
	mux       *http.ServeMux
	deps      Deps
	extractFn ClaimsExtractor
}

// authenticate resolves the caller's claims, writing the appropriate HTTP
// error and returning ok=false when authentication fails. A refusal for the
// caller's persona settings (an error with a Refusal method) is 403 with its
// own words; a CSRF
// rejection (ErrForbidden) maps to 403 so the SPA surfaces a recoverable error
// rather than force-logging-out the user; every other failure maps to 401.
func (h *Handler) authenticate(w http.ResponseWriter, r *http.Request) (*Claims, bool) {
	return Authenticate(w, r, h.extractFn)
}

// Authenticate is authenticate for a resources route served beside the handler.
func Authenticate(w http.ResponseWriter, r *http.Request, extract ClaimsExtractor) (*Claims, bool) {
	claims, err := extract(r)
	if err != nil {
		var refused refusal
		if errors.As(err, &refused) {
			writeError(w, http.StatusForbidden, refused.Refusal())
			return nil, false
		}
		if errors.Is(err, ErrForbidden) {
			writeError(w, http.StatusForbidden, "invalid or missing CSRF token")
			return nil, false
		}
		if errors.Is(err, httpjson.ErrSignInUnavailable) {
			writeError(w, http.StatusServiceUnavailable, err.Error())
			return nil, false
		}
		writeError(w, http.StatusUnauthorized, msgUnauthorized)
		return nil, false
	}
	if claims == nil {
		writeError(w, http.StatusUnauthorized, msgUnauthorized)
		return nil, false
	}
	return claims, true
}

// notifyCreate registers a newly created resource with MCP clients.
func (h *Handler) notifyCreate(res *Resource) {
	if h.deps.OnCreate != nil {
		slog.Debug("resource handler: notifying create", "resource_id", res.ID) // #nosec G706 -- ID is server-generated, not user input
		h.deps.OnCreate(res)
	}
}

// notifyDelete unregisters a deleted resource from MCP clients.
func (h *Handler) notifyDelete(uri string) {
	if h.deps.OnDelete != nil {
		slog.Debug("resource handler: notifying delete")
		h.deps.OnDelete(uri)
	}
}

// notifyDeleteID reports a deleted resource to the consumers keyed on its ID.
func (h *Handler) notifyDeleteID(ctx context.Context, id string) {
	if h.deps.OnDeleteID != nil {
		h.deps.OnDeleteID(ctx, id)
	}
}

// NewHandler creates a resource handler with auth middleware.
func NewHandler(deps Deps, extractFn ClaimsExtractor, authMiddle func(http.Handler) http.Handler) *Handler {
	inner := http.NewServeMux()
	h := &Handler{
		mux:       inner,
		deps:      deps,
		extractFn: extractFn,
	}
	h.registerRoutesOn(inner)
	if authMiddle != nil {
		outer := http.NewServeMux()
		outer.Handle("/", authMiddle(inner))
		h.mux = outer
	}
	return h
}

func (h *Handler) registerRoutesOn(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/resources", h.handleCreate)
	mux.HandleFunc("GET /api/v1/resources/facets", h.handleFacets)
	mux.HandleFunc("GET /api/v1/resources/{id}/thumbnail", h.handleGetThumbnail)
	mux.HandleFunc("DELETE /api/v1/resources/{id}/thumbnail", h.handleClearThumbnail)
	mux.HandleFunc("POST /api/v1/resources/folders", h.handleFolderCreate)
	mux.HandleFunc("DELETE /api/v1/resources/folders", h.handleFolderDelete)
	mux.HandleFunc("GET /api/v1/resources/folders/description", h.handleFolderDescription)
	mux.HandleFunc("PUT /api/v1/resources/folders/description", h.handleFolderDescribe)
	mux.HandleFunc("GET /api/v1/resources/people", h.handlePeople)
	mux.HandleFunc("POST /api/v1/resources/zip-links", h.handleZipLink)
	mux.HandleFunc("GET /api/v1/resources/folder-grants/mine", h.handleMyGrants)
	mux.HandleFunc("GET /api/v1/resources", h.handleList)
	mux.HandleFunc("GET /api/v1/resources/{id}", h.handleGet)
	mux.HandleFunc("GET /api/v1/resources/{id}/content", h.handleGetContent)
	mux.HandleFunc("GET /api/v1/resources/{id}/download-link", h.handleDownloadLink)
	mux.HandleFunc("PATCH /api/v1/resources/{id}", h.handleUpdate)
	mux.HandleFunc("DELETE /api/v1/resources/{id}", h.handleDelete)
	h.registerContentRoutes(mux)
}

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

// createInput holds the validated fields from a resource creation request.
type createInput struct {
	scope       Scope
	scopeID     string
	path        string
	displayName string
	description string
	tags        []string
	// skipUnchanged is if_exists=skip_unchanged: an address that already
	// holds a resource takes these bytes as its next version, or nothing when
	// they are the bytes it holds.
	skipUnchanged bool
	// index is how the uploader asks search to index the file (#2111); empty
	// leaves it to the operator's rules.
	index string
	// times is when sites show the file (#3253).
	times siteTimes
}

// validateCreateInput parses and validates the form fields for resource creation.
func validateCreateInput(fields url.Values) (*createInput, error) {
	scope := Scope(fields.Get("scope"))
	scopeID := fields.Get("scope_id")
	path := libscope.FilePath(fields.Get("path"))
	displayName := fields.Get("display_name")
	description := fields.Get("description")
	tags := fields["tags"]

	if err := ValidateScope(scope, scopeID); err != nil {
		return nil, err
	}
	if err := libscope.CheckFilePath(path, ValidatePath); err != nil {
		return nil, err
	}
	if err := ValidateDisplayName(displayName); err != nil {
		return nil, err
	}
	if err := ValidateDescription(description); err != nil {
		return nil, err
	}
	if err := ValidateTags(tags); err != nil {
		return nil, err
	}
	if tags == nil {
		tags = []string{}
	}
	skipUnchanged, err := parseIfExists(fields.Get(ifExistsField))
	if err != nil {
		return nil, err
	}
	index := fields.Get("index")
	if index != "" {
		if _, err := indexpolicy.Parse(index); err != nil {
			return nil, err
		}
	}

	times := formTimes(fields)
	if _, err := parseTimes(nil, times); err != nil {
		return nil, err
	}

	return &createInput{
		scope:       scope,
		scopeID:     scopeID,
		path:        path,
		displayName: displayName,
		description: description,
		tags:        tags,

		skipUnchanged: skipUnchanged,
		index:         index,
		times:         times,
	}, nil
}

// uploadStream is the file part of an upload form: what it is called, the type
// it will be stored under, and the bytes themselves, positioned at the first
// one and never assembled anywhere (#1631).
type uploadStream struct {
	filename string
	// given is the part's file name as the browser sent it, recorded beside
	// the address as the name the file was given (#3026).
	given string
	// mimeType is the type the resource is stored under: the multipart part's
	// declaration when it was specific, otherwise the type detected from the
	// bytes.
	mimeType string
	// declaredMIMEType is the multipart part's own declaration, kept so the
	// caller can tell whether detection replaced it.
	declaredMIMEType string
	// body is the file, bounded at the deployment's ceiling. Reading it is
	// what uploads it, so it is read exactly once, by the write.
	body io.Reader
}

// errUploadTooLarge reports that a body passed the deployment's upload
// ceiling.
//
// It is a sentinel rather than a message because the ceiling is reached deep
// inside a streamed write -- past the route, past the record, in the reader
// the uploader is being drawn through -- and the route above has to tell it
// apart from storage refusing the object before it can answer with the number
// instead of with "try again".
var errUploadTooLarge = errors.New("upload exceeds the ceiling")

// errFilePartLast reports a form that carried a part behind the file.
var errFilePartLast = errors.New("the file part is not the last part of the form")

// openUpload bounds the request body and opens the multipart form for a walk
// over its parts, returning the deployment's upload ceiling beside it. It
// writes the refusal itself and reports ok=false when there is nothing to
// read.
//
// The form is walked rather than parsed. ParseMultipartForm reads every part
// up front and spools anything past its memory budget to a temporary file,
// which makes an upload depend on the process having somewhere to write -- and
// the published image is built FROM scratch, so it has no /tmp and every
// upload above that budget failed on it before blob storage was reached at all
// (#1631). A walk spools nothing and needs no such directory.
//
// The body bound stays what it was: a backstop against a request with no end,
// set a little above the ceiling so the multipart framing around a file of
// exactly the ceiling still fits (#1628). The ceiling itself is enforced on
// the file's own bytes, below.
func (h *Handler) openUpload(w http.ResponseWriter, r *http.Request, what string) (*multipart.Reader, int64, bool) {
	limit := h.maxUploadBytes(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, limit+multipartFramingBytes)
	mr, err := r.MultipartReader()
	if err != nil {
		slog.Warn(what+": multipart form not readable", msgError, logsan.SanitizeForLog(err.Error()))
		writeError(w, http.StatusBadRequest, "invalid multipart form")
		return nil, 0, false
	}
	return mr, limit, true
}

// walkUpload walks the form's parts, reading each metadata field into fields,
// and stops at the file part, which it returns unread.
//
// It stops there because that part is the content: handing it to the uploader
// is what keeps the file out of the platform's memory, and reading past it to
// see what else the form carries would mean holding it. So every field that
// decides where the file goes has to arrive before the file does. That is the
// order the portal sends, and the order the routes document; a form that puts
// a part behind the file is refused by the read of the file itself, so no
// object and no record survive it.
func walkUpload(mr *multipart.Reader, limit int64, fields url.Values) (*uploadStream, error) {
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return nil, errors.New("file is required")
		}
		if err != nil {
			return nil, fmt.Errorf("reading the form: %w", err)
		}
		if part.FormName() == filePartName {
			return openUploadStream(part, mr, limit)
		}
		if err := readFormField(part, fields); err != nil {
			return nil, err
		}
	}
}

// readFormField reads one metadata part into fields, bounded so a part
// labeled as a field cannot be a file.
func readFormField(part *multipart.Part, fields url.Values) error {
	defer func() { _ = part.Close() }()
	name := part.FormName()
	if name == "" {
		// Every part these routes read is addressed by name, so a part
		// carrying none is one the route has nowhere to put. It is refused
		// rather than read, because reading it would mean drawing a part of
		// unknown size to find out it was never wanted.
		return errors.New("every part of the form must carry a name")
	}
	value, err := io.ReadAll(io.LimitReader(part, maxFormFieldBytes+1))
	if err != nil {
		return fmt.Errorf("reading the form: %w", err)
	}
	if len(value) > maxFormFieldBytes {
		return fmt.Errorf("the %s field is too long", name)
	}
	fields[name] = append(fields[name], string(value))
	return nil
}

// openUploadStream reads only as much of the file part as content detection
// needs, then puts it back in front of the rest.
//
// Detection reads at most contenttype.StructuredSniffLen bytes, so that is the
// length of the prefix rather than the length of the file: a part is not
// seekable, and buffering a whole object to look at its first page is the
// shape this path exists to end. io.MultiReader re-prepends what was read, so
// the uploader still receives the file from its first byte and a type detected
// off a stream is the type detected off the bytes.
func openUploadStream(part *multipart.Part, rest *multipart.Reader, limit int64) (*uploadStream, error) {
	declared := part.Header.Get(headerContentType)
	// The declaration is checked against the deny list before the body is read
	// so a rejected type costs nothing, and the detected type is checked again
	// below: detection must not be able to route around the deny list.
	if err := ValidateMIMEType(declared); err != nil {
		return nil, err
	}
	filename, err := SanitizeFilename(part.FileName())
	if err != nil {
		return nil, fmt.Errorf("invalid filename: %w", err)
	}

	prefix := make([]byte, contenttype.StructuredSniffLen)
	read, err := io.ReadFull(part, prefix)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, fmt.Errorf("reading file: %w", err)
	}
	prefix = prefix[:read]

	// Browsers send application/octet-stream for any extension they do not
	// recognize, and non-browser clients often send nothing at all, so the
	// declaration alone would leave most uploads without a usable preview.
	//
	// The filename goes in with the bytes because a declaration can also be
	// specific and wrong: a machine with Excel installed sends
	// application/vnd.ms-excel for a .csv, and a resource stored under that
	// type is not a CSV to the portal's table panel, to a thumbnail, or to
	// manage_table. Detection prefers the name only where the content agrees
	// with it (#1438).
	// The prefix form: this is the head of a stream, not the whole file, so
	// the Parquet magic at the start of it is all there is to read. Handing a
	// prefix to the whole-payload form named every Parquet upload over 8 KiB
	// -- which is every real one -- application/octet-stream, and the viewer,
	// the badge and the tile are all keyed on the stored type (#1833).
	mimeType := contenttype.DetectFile(declared, filename, prefix)
	if err := ValidateMIMEType(mimeType); err != nil {
		return nil, err
	}

	body := io.MultiReader(bytes.NewReader(prefix), &lastPart{part: part, rest: rest})
	return &uploadStream{
		filename:         filename,
		given:            part.FileName(),
		mimeType:         mimeType,
		declaredMIMEType: declared,
		body:             boundUpload(body, limit),
	}, nil
}

// lastPart reads the file part and refuses a form that carries another part
// behind it.
//
// A part behind the file is metadata the route will never read, because the
// walk stopped at the file. Rather than store the file and drop the field
// silently, the read fails where the extra part appears: the uploader aborts
// the object it had begun, no record is written, and the caller is told the
// order to send.
type lastPart struct {
	part io.Reader
	rest *multipart.Reader
	done bool
}

func (l *lastPart) Read(p []byte) (int, error) {
	if l.done {
		return 0, io.EOF
	}
	n, err := l.part.Read(p)
	if !errors.Is(err, io.EOF) {
		return n, err //nolint:wrapcheck // transparent pass-through of the part's error
	}
	l.done = true
	next, nextErr := l.rest.NextPart()
	switch {
	case nextErr == nil:
		_ = next.Close()
		return n, errFilePartLast
	case errors.Is(nextErr, io.EOF):
		return n, io.EOF
	default:
		return n, fmt.Errorf("reading the rest of the form: %w", nextErr)
	}
}

// boundUpload bounds a body at the deployment's ceiling, reporting
// errUploadTooLarge on the read that passes it.
//
// A streamed part declares no length, so there is nothing to check before the
// bytes arrive: the ceiling is enforced on what has been read, which is the
// only measure of a body that has not finished arriving.
func boundUpload(r io.Reader, limit int64) io.Reader {
	return &boundedUpload{r: r, limit: limit}
}

// boundedUpload is the reader boundUpload returns.
type boundedUpload struct {
	r     io.Reader
	limit int64
	read  int64
}

func (b *boundedUpload) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	b.read += int64(n)
	if b.read > b.limit {
		return n, fmt.Errorf("reading the upload: %w: %w", &UploadLimitError{Max: b.limit}, errUploadTooLarge)
	}
	return n, err //nolint:wrapcheck // transparent pass-through of the wrapped reader's error
}

// uploadRefusal renders the 400 a failed write earns when the request is what
// failed, and reports false when the failure was the platform's.
//
// Three request failures reach here from inside a streamed write, and all
// three are the caller's to act on: the file passed the deployment's ceiling,
// the whole body passed the backstop above it, or the form put a part behind
// the file. The first two are one answer, because to the person uploading they
// are the same fact -- the file is bigger than this deployment accepts -- and
// the number is the deployment's own.
// refusalFor is uploadRefusal for a failure that is already known to be the
// caller's, which is every way the walk itself ends: the message the walk
// wrote, unless the body ran past its bound before the file part was even
// reached, which reads as the size it is rather than as a form that would not
// parse.
func refusalFor(err error, limit int64) string {
	if refusal, ok := uploadRefusal(err, limit); ok {
		return refusal
	}
	return err.Error()
}

func uploadRefusal(err error, limit int64) (string, bool) {
	var tooLarge *http.MaxBytesError
	if errors.Is(err, errUploadTooLarge) || errors.As(err, &tooLarge) {
		return (&UploadLimitError{Max: limit}).Error(), true
	}
	if errors.Is(err, errFilePartLast) {
		return msgFilePartLast, true
	}
	return "", false
}

// errorResponse is the JSON error envelope returned by all error responses.
// Used by swagger annotations only.
type errorResponse struct { //nolint:unused // swagger model
	Error string `json:"error" example:"descriptive error message"`
}

// listResponse is the JSON envelope returned by the list endpoint.
// Used by swagger annotations only.
type listResponse struct { //nolint:unused // swagger model
	Resources []Resource `json:"resources"`
	Total     int        `json:"total" example:"42"`
}

// facetsResponse is the JSON envelope returned by the facets endpoint: what a
// library holds, for the controls that narrow it.
// Used by swagger annotations only.
type facetsResponse struct { //nolint:unused // swagger model
	Folders []Folder `json:"folders"`
	Tags    []string `json:"tags"`
}

// --- Create ---

// handleCreate handles POST /api/v1/resources.
//
// @Summary      Create resource
// @Description  Upload a new managed resource with metadata and file content. A file for a discussion is scanned, and one the scanner refuses answers 422 and is not kept. The file part must be the last part of the multipart form: it is streamed to blob storage where the walk finds it, so every metadata field has to arrive before it.
// @Tags         Resources
// @Accept       multipart/form-data
// @Produce      json
// @Param        file         formData  file    true   "File to upload; at most the upload limit set in Admin > Settings > Resources, else resources.managed.max_upload_bytes (default 1 GiB)"
// @Param        discussion   formData  string  false  "Attach the file to a comment: the id of the project's epic, work item or page it is about. The file goes in that discussion's folder of the project's library, discussions/<reference>, whoever in the project adds it; it takes no scope, scope_id, path or if_exists, and display_name is the file's own name when absent. It is deleted after a day unless a comment is posted with it"
// @Param        display_name formData  string  false  "Human-readable display name; required without discussion"
// @Param        scope        formData  string  false  "Visibility scope; required without discussion"  Enums(global, persona, user, project)
// @Param        scope_id     formData  string  false  "Persona name or user sub (required for persona/user scopes)"
// @Param        path         formData  string  false  "Folder path inside the library (e.g. runbooks, datasets/media-manager)"
// @Param        description  formData  string  false  "Optional description"
// @Param        tags         formData  []string false  "Optional tags" collectionFormat(multi)
// @Param        if_exists    formData  string  false  "What happens when this library, folder and filename already hold a resource: fail (the default) answers 409; skip_unchanged answers 200 with outcome unchanged when the bytes are the ones stored (nothing is written) and otherwise records them as that resource's next version (outcome revised), leaving its name, description and tags as they are"  Enums(fail, skip_unchanged)
// @Param        index        formData  string  false  "How search indexes the file: full (its metadata and a prefix of its content), metadata (name, description, folder, filename and tags), or none (not in ranked search; listed in its folder and found through the folder's own entry). Absent applies the operator's resources.index rules. A rule's ceiling lowers a request above it"  Enums(full, metadata, none)
// @Param        visible_from formData  string  false  "When a file a site makes a page from starts showing there, RFC 3339 with a zone; absent shows it at once"
// @Param        visible_until formData string  false  "When it stops showing there, RFC 3339 with a zone, later than visible_from; absent never stops"
// @Success      201  {object}  resource.createdResource
// @Success      200  {object}  resource.createdResource
// @Failure      400  {object}  resource.errorResponse
// @Failure      401  {object}  resource.errorResponse
// @Failure      403  {object}  resource.errorResponse
// @Failure      409  {object}  resource.errorResponse
// @Failure      422  {object}  resource.errorResponse
// @Failure      500  {object}  resource.errorResponse
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /resources [post]
func (h *Handler) handleCreate(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.authenticate(w, r)
	if !ok {
		return
	}

	mr, limit, ok := h.openUpload(w, r, "resource upload")
	if !ok {
		return
	}

	fields := url.Values{}
	file, err := walkUpload(mr, limit, fields)
	if err != nil {
		writeError(w, http.StatusBadRequest, refusalFor(err, limit))
		return
	}

	// Both checks run before a byte is stored, which is why the fields have to
	// precede the file part: the walk stopped at the file, so everything the
	// route validates is already in hand, and a create that was never going to
	// be allowed is refused without carrying the file anywhere.
	input, to, err := h.filing(r.Context(), claims, fields, file)
	if err != nil {
		writeUploadError(w, err, limit)
		return
	}
	if input.skipUnchanged {
		uri := BuildURI(schemeOf(h.deps), input.scope, input.scopeID, input.path, file.filename)
		if h.reviseOccupant(w, r, claims, occupantUpload{uri: uri, file: file, limit: limit, index: input.index, times: input.times}) {
			return
		}
	}

	res, err := CreateResource(r.Context(), h.deps, claims, NewResource{
		Admit: to.Admit, NextName: to.NextName,
		Scope: input.scope, ScopeID: input.scopeID,
		Path: input.path, Filename: file.filename, OriginalFilename: file.given,
		DisplayName: input.displayName, Description: input.description,
		Tags:    input.tags,
		Content: file.body, MIMEType: file.mimeType, DeclaredMIMEType: file.declaredMIMEType,
		Index: input.index, Origin: indexpolicy.OriginUpload, VisibleFrom: input.times.From, VisibleUntil: input.times.Until,
	})
	if err != nil {
		writeUploadError(w, err, limit)
		return
	}
	writeJSON(w, http.StatusCreated, createdResource{Resource: res, Outcome: outcomeCreated})
	h.notifyCreate(res)
}

// refusedError is an upload refused before it is stored.
type refusedError struct {
	status int
	msg    string
}

func (e *refusedError) Error() string { return e.msg }

// Refused is the status and the words the uploader is answered with.
func (e *refusedError) Refused() (status int, msg string) { return e.status, e.msg }

// filing is where an upload is filed: as its form says when the caller may
// write there, or where the discussion it names does. What it returns beside
// the input is what that discussion asks of the create, and empty without one.
func (h *Handler) filing(ctx context.Context, claims *Claims, fields url.Values, file *uploadStream) (*createInput, *NewResource, error) {
	to := &NewResource{}
	page := fields.Get("discussion")
	if page != "" {
		var err error
		if to, err = h.place(ctx, claims, page, fields, file); err != nil {
			return nil, nil, err
		}
	}
	input, err := validateCreateInput(fields)
	if err != nil {
		return nil, nil, &refusedError{http.StatusBadRequest, err.Error()}
	}
	if page == "" && !claims.CanWriteFolder(input.scope, input.scopeID, input.path) {
		return nil, nil, &refusedError{http.StatusForbidden, "insufficient permissions for scope"}
	}
	return input, to, nil
}

// place files an upload that names a discussion: where it goes is the
// discussion's to say, never the form's (#3595).
func (h *Handler) place(ctx context.Context, claims *Claims, page string, fields url.Values, file *uploadStream) (*NewResource, error) {
	if h.deps.Discussion == nil {
		return nil, &refusedError{http.StatusServiceUnavailable, "files cannot be attached to a discussion here"}
	}
	for _, field := range []string{"scope", "scope_id", "path", ifExistsField} {
		if fields.Has(field) {
			return nil, &refusedError{http.StatusBadRequest, "a file uploaded into a discussion takes no " + field}
		}
	}
	to, err := h.deps.Discussion(ctx, claims, page, file.filename)
	if err != nil {
		return nil, fmt.Errorf("placing a discussion's file: %w", err)
	}
	file.filename = to.Filename
	fields.Set("scope", string(to.Scope))
	fields.Set("scope_id", to.ScopeID)
	fields.Set("path", to.Path)
	if fields.Get("display_name") == "" {
		fields.Set("display_name", cmp.Or(file.given, to.Filename))
	}
	if fields.Get("description") == "" {
		fields.Set("description", to.Description)
	}
	return to, nil
}

// --- List ---

// handleList handles GET /api/v1/resources.
//
// @Summary      List resources
// @Description  List managed resources the caller may read: their own, their personas', and global. A platform administrator's unfiltered listing spans every library, and a scope they may write to is listable whether or not they belong to it.
// @Tags         Resources
// @Produce      json
// @Param        scope    query  string  false  "Filter by scope"  Enums(global, persona, user, project)
// @Param        scope_id query  string  false  "Filter by scope ID (persona name or user sub)"
// @Param        path     query  string  false  "Filter by folder path; returns that folder and everything beneath it"
// @Param        direct   query  bool    false  "Only the resources filed directly at path, none beneath it; without path, only those at the top level of the library"
// @Param        tag      query  string  false  "Filter by tag"
// @Param        q        query  string  false  "Search display_name, description, path, filename and tags"
// @Param        sort     query  string  false  "Ordering (default updated)"  Enums(updated, updated_asc, last_read, name, name_desc, size, size_desc)
// @Param        limit    query  int     false  "Max results to return (default 100, max 200)"
// @Param        offset   query  int     false  "Pagination offset (default 0)"
// @Success      200  {object}  resource.listResponse
// @Failure      401  {object}  resource.errorResponse
// @Failure      500  {object}  resource.errorResponse
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /resources [get]
func (h *Handler) handleList(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.authenticate(w, r)
	if !ok {
		return
	}

	scopes, allScopes := ListScopes(*claims, r.URL.Query().Get("scope"), r.URL.Query().Get("scope_id"))

	offset := 0
	if o := r.URL.Query().Get("offset"); o != "" {
		if v, err := strconv.Atoi(o); err == nil && v >= 0 {
			offset = v
		}
	}

	// Honor a client-supplied page size (the portal's infinite scroll requests a
	// fixed window per page); the store clamps it to MaxListLimit. An absent or
	// non-positive value falls back to the default.
	limit := DefaultListLimit
	if l := r.URL.Query().Get("limit"); l != "" {
		if v, err := strconv.Atoi(l); err == nil && v > 0 {
			limit = v
		}
	}

	filter := Filter{
		Scopes:    scopes,
		AllScopes: allScopes,
		Path:      r.URL.Query().Get("path"),
		Direct:    r.URL.Query().Get("direct") == "true",
		Tag:       r.URL.Query().Get("tag"),
		Query:     r.URL.Query().Get("q"),
		Sort:      Sort(r.URL.Query().Get("sort")),
		Limit:     limit,
		Offset:    offset,
	}

	resources, total, err := h.deps.Store.List(r.Context(), filter)
	if err != nil {
		slog.Error("resource list failed", msgError, logsan.SanitizeForLog(err.Error()))
		writeError(w, http.StatusInternalServerError, "listing resources")
		return
	}
	if resources == nil {
		resources = []Resource{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"resources": resources,
		"total":     total,
	})
}

// handleFacets handles GET /api/v1/resources/facets.
//
// @Summary      List a library's facets
// @Description  The folders of the libraries the caller may read, each with the exact number of resources filed under it at every depth and when anything beneath it last changed, and the distinct tags those resources carry. A folder is listed because a resource is filed under it or because it is stored (created empty, or kept after its last file left), so this is what a tree is drawn from; deriving it from a page of the listing could only ever report what had arrived.
// @Tags         Resources
// @Produce      json
// @Param        scope    query  string  false  "Filter by scope"  Enums(global, persona, user, project)
// @Param        scope_id query  string  false  "Filter by scope ID (persona name or user sub)"
// @Param        parent   query  string  false  "Read one level (#2837): only the folders directly inside this folder, each with its subfolders count, the folder itself first; empty is the library's root. Tags are not read."
// @Success      200  {object}  resource.facetsResponse
// @Failure      401  {object}  resource.errorResponse
// @Failure      500  {object}  resource.errorResponse
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /resources/facets [get]
func (h *Handler) handleFacets(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.authenticate(w, r)
	if !ok {
		return
	}

	scopes, allScopes := ListScopes(*claims, r.URL.Query().Get("scope"), r.URL.Query().Get("scope_id"))

	filter := Filter{Scopes: scopes, AllScopes: allScopes}

	if r.URL.Query().Has("parent") {
		h.writeFolderLevel(w, r, filter, r.URL.Query().Get("parent"))
		return
	}

	folders, err := h.deps.Store.Folders(r.Context(), filter)
	if err != nil {
		slog.Error("resource folder list failed", msgError, logsan.SanitizeForLog(err.Error()))
		writeError(w, http.StatusInternalServerError, "listing folders")
		return
	}
	if folders == nil {
		folders = []Folder{}
	}

	tags, err := h.deps.Store.Tags(r.Context(), filter)
	if err != nil {
		slog.Error("resource tag list failed", msgError, logsan.SanitizeForLog(err.Error()))
		writeError(w, http.StatusInternalServerError, "listing tags")
		return
	}
	if tags == nil {
		tags = []string{}
	}

	writeJSON(w, http.StatusOK, map[string]any{"folders": folders, "tags": tags})
}

// writeFolderLevel answers a facets read of one level (#2837): the folders
// directly inside parent, read by the store when it can and derived from the
// whole tree when it cannot.
func (h *Handler) writeFolderLevel(w http.ResponseWriter, r *http.Request, filter Filter, parent string) {
	var (
		folders []Folder
		err     error
	)
	if lv, ok := h.deps.Store.(folderLevelStore); ok {
		folders, err = lv.FolderLevel(r.Context(), filter, parent)
	} else if folders, err = h.deps.Store.Folders(r.Context(), filter); err == nil {
		folders = treeLevel(folders, parent)
	}
	if err != nil {
		slog.Error("resource folder level failed", msgError, logsan.SanitizeForLog(err.Error()))
		writeError(w, http.StatusInternalServerError, "listing folders")
		return
	}
	if folders == nil {
		folders = []Folder{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"folders": folders, "tags": []string{}})
}

// --- Get ---

// handleGet handles GET /api/v1/resources/{id}.
//
// @Summary      Get resource
// @Description  Retrieve metadata for a single managed resource by ID. For somebody the file is only shared with, scope, scope_id, path and uri are empty in this answer, as in the lists of files and their search. An assistant that names the file to manage_resource or fetch is given its address, which holds the folder: the address is what a file is read by.
// @Tags         Resources
// @Produce      json
// @Param        id   path  string  true  "Resource ID"
// @Success      200  {object}  resource.Resource
// @Failure      401  {object}  resource.errorResponse
// @Failure      404  {object}  resource.errorResponse
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /resources/{id} [get]
func (h *Handler) handleGet(w http.ResponseWriter, r *http.Request) {
	res, claims, ok := h.resolveReadable(w, r)
	if !ok {
		return
	}
	// The detail read is the one place usage is worth a rollup query: the list
	// path serves the admin table, which sorts on the stored last_read_at
	// instead.
	h.applyUsage(r.Context(), res)
	h.applyOnSites(r.Context(), claims, res)
	writeJSON(w, http.StatusOK, res.ToldTo(*claims))
}

// ToldTo is the resource as c may read it: which folder it is in is told to
// those who open its library, and not to somebody it is only shared with.
func (r *Resource) ToldTo(c Claims) *Resource {
	if r == nil || CanSeeLibrary(c, ScopeFilter{Scope: r.Scope, ScopeID: r.ScopeID}) {
		return r
	}
	told := *r
	told.Scope, told.ScopeID, told.Path, told.URI = "", "", "", ""
	return &told
}

// --- Get Content ---

// contentSurface reads which door a content request is coming through.
//
// Everything is a download unless the caller says it is the portal drawing the
// library, which is what `preview=1` declares (resource.SurfacePreview). The
// declaration only names the reason for the read: the audit row is written
// either way, under the caller's own identity.
func contentSurface(r *http.Request) string {
	if r.URL.Query().Get("preview") == "1" {
		return SurfacePreview
	}
	return SurfaceDownload
}

// handleGetContent handles GET /api/v1/resources/{id}/content.
//
// @Summary      Download resource content
// @Description  Download the binary content of a managed resource.
// @Tags         Resources
// @Produce      octet-stream
// @Param        id       path   string  true   "Resource ID"
// @Param        preview  query  string  false  "Set to 1 when the portal is rendering the library's own image tile: the read is audited as portal_preview and does not stamp the resource's last-read time"
// @Success      200  {file}  binary
// @Failure      401  {object}  resource.errorResponse
// @Failure      404  {object}  resource.errorResponse
// @Failure      500  {object}  resource.errorResponse
// @Failure      503  {object}  resource.errorResponse
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /resources/{id}/content [get]
func (h *Handler) handleGetContent(w http.ResponseWriter, r *http.Request) {
	res, claims, ok := h.resolveReadable(w, r)
	if !ok {
		return
	}

	if h.deps.S3Client == nil {
		writeError(w, http.StatusServiceUnavailable, "blob storage not configured")
		return
	}

	// The object is read by range, a block at a time, whether or not the
	// request names one: the Parquet viewer reads a footer and then a row
	// group at a time (#1833), a <video> seeks, and a download of a file near
	// the upload ceiling would otherwise be held whole in memory (#2395). The
	// read is recorded once, before serving, so the audit row exists whether
	// or not the client finishes.
	h.recordRead(r.Context(), res, claims, contentSurface(r), 0)
	if res.MIMEType != "" && blobserve.ServeRanged(w, r, blobserve.Options{
		Name:        res.DownloadName(),
		ContentType: res.MIMEType,
		ModTime:     res.UpdatedAt,
	}, blobserve.Object{
		Store: h.deps.S3Client, Bucket: h.deps.S3Bucket, Key: res.S3Key, Size: res.SizeBytes,
	}) {
		return
	}

	body, contentType, err := h.deps.S3Client.GetObject(r.Context(), h.deps.S3Bucket, res.S3Key)
	if err != nil {
		slog.Error("resource content: s3 get failed", msgError, logsan.SanitizeForLog(err.Error()))
		if IsObjectNotFound(err) {
			writeError(w, http.StatusNotFound, msgContentMissing)
			return
		}
		writeError(w, http.StatusInternalServerError, msgContentUnavailable)
		return
	}

	blobserve.Serve(w, r, blobserve.Options{
		Name:        res.DownloadName(),
		ContentType: cmp.Or(contentType, res.MIMEType),
		ModTime:     res.UpdatedAt,
		Data:        body,
	})
}

// --- Update ---

// validateUpdate checks that all provided fields in the update are valid.
func validateUpdate(u Update) error {
	if u.DisplayName != nil {
		if err := ValidateDisplayName(*u.DisplayName); err != nil {
			return err
		}
	}
	if u.Description != nil {
		if err := ValidateDescription(*u.Description); err != nil {
			return err
		}
	}
	if u.Tags != nil {
		if err := ValidateTags(u.Tags); err != nil {
			return err
		}
	}
	if u.Path != nil {
		if err := libscope.CheckFilePath(libscope.FilePath(*u.Path), ValidatePath); err != nil {
			return err
		}
	}
	if u.Index != nil {
		if _, err := indexpolicy.Parse(*u.Index); err != nil {
			return err
		}
	}
	return nil
}

// UpdateFields writes the metadata half of an edit to res, which the caller
// has already authorized: the display name, description and tags, and the
// index policy, which is lowered to the operator's ceiling for the file and
// recorded as chosen (#2111). An update with no fields writes nothing.
func UpdateFields(ctx context.Context, deps Deps, claims *Claims, res *Resource, u Update) error {
	if !u.Fields() {
		return nil
	}
	if err := validateUpdate(u); err != nil {
		return &validationError{msg: err.Error()}
	}
	if u.Index != nil {
		decision, err := decideIndex(deps, indexpolicy.File{
			Path: res.Path, MIMEType: res.MIMEType, SizeBytes: res.SizeBytes,
			Scope: string(res.Scope), Origin: originOf(claims, u.Origin),
		}, *u.Index)
		if err != nil {
			return err
		}
		policy := string(decision.Policy)
		u.Index = &policy
	}
	if u.MIMEType != nil {
		retyped, err := retype(ctx, deps, res, *u.MIMEType)
		if err != nil {
			return err
		}
		u.MIMEType = &retyped
	}
	var err error
	if u.Times, err = parseTimes(res, u.siteTimes()); err != nil {
		return err
	}
	if err := deps.Store.Update(ctx, res.ID, u); err != nil {
		return fmt.Errorf("updating resource: %w", err)
	}
	return nil
}

// validationError is an edit refused for its content, which the caller
// reports as the request's fault.
type validationError struct{ msg string }

func (e *validationError) Error() string { return e.msg }

// isInvalid reports whether err refuses an edit for what it asked for.
func isInvalid(err error) bool {
	var e *validationError
	return errors.As(err, &e)
}

// handleUpdate handles PATCH /api/v1/resources/{id}.
//
// @Summary      Update resource
// @Description  Update mutable metadata fields of a managed resource, and/or refile it by naming a target scope, a target folder path, or both. content_type changes the type the file is served as without new content; it is checked against the stored bytes and the file's name and needs the authority to change the file (#3025). visible_from and visible_until change when sites show the file (#3253): an ISO 8601 time with its zone, or an empty string to clear it; visible_until must be after visible_from. They need the authority to change the file, and change nothing about who opens it in Resources.
// @Tags         Resources
// @Accept       json
// @Produce      json
// @Param        id   path  string           true  "Resource ID"
// @Param        body body  resource.Update   true  "Fields to update"
// @Success      200  {object}  resource.Resource
// @Failure      400  {object}  resource.errorResponse
// @Failure      401  {object}  resource.errorResponse
// @Failure      403  {object}  resource.errorResponse
// @Failure      404  {object}  resource.errorResponse
// @Failure      409  {object}  resource.errorResponse
// @Failure      500  {object}  resource.errorResponse
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /resources/{id} [patch]
func (h *Handler) handleUpdate(w http.ResponseWriter, r *http.Request) {
	// The same resolve-and-authorize prologue the delete route runs: the caller
	// must be able to see the resource before they are told whether they may
	// change it, or a refusal tells a stranger the id exists.
	res, claims, ok := h.resolveReadable(w, r)
	if !ok {
		return
	}
	if !CanEditResource(*claims, res) {
		writeError(w, http.StatusForbidden, "insufficient permissions")
		return
	}
	id := res.ID

	var u Update
	if err := httpjson.DecodeBody(w, r, &u, httpjson.MaxBody); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if err := validateUpdate(u); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := parseTimes(res, u.siteTimes()); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// An editor share renames and describes a file; moving it, changing what
	// type it is served as (#3025), or when sites show it (#3253), is its
	// owner's (#2258).
	if (u.Relocates() || u.MIMEType != nil || u.siteTimes().Named()) && !CanModifyResource(*claims, res) {
		writeError(w, http.StatusForbidden, "insufficient permissions")
		return
	}

	// The move runs first and its old URI is captured before it does. A metadata
	// edit applied first would be committed and then possibly stranded by a
	// refused move, and the caller would have to guess which half took.
	vacated, ok := h.applyMove(w, r, claims, res, u)
	if !ok {
		return
	}
	if vacated != "" { // the times were written with the move
		u.VisibleFrom, u.VisibleUntil = nil, nil
	}
	// The operator's rules are matched against where the file now is.
	moved := *res
	if u.Path != nil {
		moved.Path = libscope.FilePath(*u.Path)
	}
	if u.Scope != nil {
		moved.Scope = *u.Scope
	}
	if !h.applyFields(w, r, claims, &moved, u) {
		return
	}

	updated, err := h.deps.Store.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "reading updated resource")
		return
	}
	writeJSON(w, http.StatusOK, updated.ToldTo(*claims))
	// A moved resource is registered with MCP under a new URI, so the address it
	// left has to be withdrawn or clients keep listing a resource that is no
	// longer there -- the registry is keyed on the URI, not on the id.
	if vacated != "" {
		h.notifyDelete(vacated)
	}
	h.notifyCreate(updated)
}

// applyFields writes the metadata half of a PATCH. A request that carries only
// a move has no fields, and writing an empty Update would still bump updated_at
// and drop the stored embedding for nothing.
func (h *Handler) applyFields(w http.ResponseWriter, r *http.Request, claims *Claims, res *Resource, u Update) bool {
	if err := UpdateFields(r.Context(), h.deps, claims, res, u); err != nil {
		if isInvalid(err) {
			writeError(w, http.StatusBadRequest, err.Error())
			return false
		}
		slog.Error("resource update failed", msgError, logsan.SanitizeForLog(err.Error()))
		writeError(w, http.StatusInternalServerError, "updating resource")
		return false
	}
	return true
}

// applyMove performs the relocation half of a PATCH, if the body carried one,
// and returns the URI the resource vacated ("" when it did not move). It writes
// the error response and returns ok=false on failure, so the caller stops.
//
// A library and a folder named in the same request are one relocation, not two:
// they are the two halves of one URI, so the resource takes one new address,
// records one alias for the one it left, and produces one audit event (#1528).
// Whichever half the request does not name keeps the value the row already has.
func (h *Handler) applyMove(w http.ResponseWriter, r *http.Request, claims *Claims, res *Resource, u Update) (string, bool) {
	if !u.Relocates() {
		return "", true
	}
	to := Destination{Scope: res.Scope, ScopeID: res.ScopeID, Path: res.Path, VisibleFrom: u.VisibleFrom, VisibleUntil: u.VisibleUntil}
	if u.Scope != nil {
		to.Scope = *u.Scope
		// A scope id on its own names no library, so it is read only alongside a
		// scope -- and an omitted one under a named scope is the global library,
		// which has none.
		to.ScopeID = ""
		if u.ScopeID != nil {
			to.ScopeID = *u.ScopeID
		}
	}
	if u.Path != nil {
		to.Path = libscope.FilePath(*u.Path)
	}
	// Read before the move for the reason MoveResource snapshots its own: the
	// resource this holds may be the row the store rewrites.
	vacated := res.URI
	uri, err := MoveResource(r.Context(), h.deps, claims, res, to)
	switch {
	case err == nil:
	case errors.Is(err, ErrMoveForbidden):
		writeError(w, http.StatusForbidden, err.Error())
		return "", false
	case IsMoveConflict(err):
		writeError(w, http.StatusConflict, err.Error())
		return "", false
	case IsInvalidScope(err), IsInvalidPath(err), isInvalid(err):
		writeError(w, http.StatusBadRequest, err.Error())
		return "", false
	default:
		slog.Error("resource move failed", msgError, logsan.SanitizeForLog(err.Error()))
		writeError(w, http.StatusInternalServerError, "moving resource")
		return "", false
	}
	if uri == "" {
		return "", true
	}
	return vacated, true
}

// --- Delete ---

// handleDelete handles DELETE /api/v1/resources/{id}.
//
// @Summary      Delete resource
// @Description  Move a managed resource to Trash, where it can be restored for 30 days (portal.deleted_retention_days) and is then removed with its stored content. Its address, its links and the tables over it stop at once. A file a site serves from a mounted media folder is refused with 409 unless force is true.
// @Tags         Resources
// @Param        id     path   string  true   "Resource ID"
// @Param        force  query  bool    false  "Delete a file a site serves from a mounted media folder"
// @Success      204  "No Content"
// @Failure      401  {object}  resource.errorResponse
// @Failure      403  {object}  resource.errorResponse
// @Failure      404  {object}  resource.errorResponse
// @Failure      409  {object}  resource.errorResponse
// @Failure      500  {object}  resource.errorResponse
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /resources/{id} [delete]
func (h *Handler) handleDelete(w http.ResponseWriter, r *http.Request) {
	res, claims, ok := h.resolveReadable(w, r)
	if !ok {
		return
	}
	if !claims.CanChange(res) {
		writeError(w, http.StatusForbidden, "insufficient permissions")
		return
	}
	id := res.ID
	if !h.mayDeleteMounted(w, r, id) {
		return
	}

	if err := h.deps.Remove(r.Context(), res, *claims); err != nil {
		slog.Error("resource delete failed", msgError, logsan.SanitizeForLog(err.Error()))
		if errors.Is(err, ErrDeleteContent) {
			writeError(w, http.StatusInternalServerError, "deleting resource blob")
			return
		}
		writeError(w, http.StatusInternalServerError, "deleting resource")
		return
	}

	h.deps.RecordDeleted(r.Context(), res, *claims)
	w.WriteHeader(http.StatusNoContent)
	h.notifyDelete(res.URI)
	h.notifyDeleteID(r.Context(), id)
}

// conflictError signals a 409 Conflict (e.g. duplicate URI).
type conflictError struct{ msg string }

func (e *conflictError) Error() string { return e.msg }

// storageError is a write the blob store would not take.
//
// It is separated from the generic 500 because the cause is outside the
// platform and the outcome is specific: nothing was created, so retrying is
// the right response rather than first checking whether a half-made resource
// exists. It answers 503 for the same reason.
//
// The message carries no colon on purpose. writeError truncates a 5xx body at
// the first one so an internal chain cannot leak, which is what reduced this
// failure to the bare fragment "storing file" — a storage outage that read, to
// the person who hit it, as having been refused permission.
// The cause is kept off the message and reachable through Unwrap, so a caller
// can still tell a refused object from a body that stopped arriving without
// any of it reaching the response.
type storageError struct {
	msg   string
	cause error
}

func (e *storageError) Error() string { return e.msg }

func (e *storageError) Unwrap() error { return e.cause }

// msgStorageRefused is what a caller is told when blob storage rejects a write.
// It states the outcome (nothing saved) rather than the mechanism, which is in
// the log beside it.
const msgStorageRefused = "The storage backend did not accept the file. Nothing was saved. " +
	"Try again, and tell an administrator if it keeps failing."

// --- HTTP helpers ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set(headerContentType, "application/json")
	httpjson.WriteJSON(w, status, v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	// Sanitize: never leak internal details.
	if status >= http.StatusInternalServerError {
		msg = strings.SplitN(msg, ":", 2)[0]
	}
	writeJSON(w, status, map[string]string{msgError: msg})
}

// mayDeleteMounted refuses deleting a file a site serves from a mounted media
// folder, unless the caller passed force=true (#2591): the site would answer
// not found where it served the file.
func (h *Handler) mayDeleteMounted(w http.ResponseWriter, r *http.Request, id string) bool {
	counter, ok := h.deps.Store.(interface {
		CountMounting(ctx context.Context, resourceID string, limit int) (int, error)
	})
	if !ok || r.URL.Query().Get("force") == "true" {
		return true
	}
	n, err := counter.CountMounting(r.Context(), id, 1)
	if err != nil {
		slog.Error("reading the sites serving a resource failed", msgError, logsan.SanitizeForLog(err.Error()))
		writeError(w, http.StatusInternalServerError, "could not establish whether a site serves this file; nothing was deleted")
		return false
	}
	if n == 0 {
		return true
	}
	writeError(w, http.StatusConflict, "a site serves this file from a mounted media folder; delete it with force=true to remove it from the site")
	return false
}
