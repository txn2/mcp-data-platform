package s3

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	s3client "github.com/txn2/mcp-s3/pkg/client"
	s3tools "github.com/txn2/mcp-s3/pkg/tools"

	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// The two tools this toolkit registers (#1591). s3_list is buckets when no
// bucket is named and objects when one is; s3_object is one action over a
// (bucket, key), the shape manage_asset and manage_resource use.
const (
	toolList   = "s3_list"
	toolObject = "s3_object"

	listTitle   = "List S3 Buckets or Objects"
	objectTitle = "S3 Object"

	// outsideScope is when the S3 tools apply (#3140): object storage outside
	// the platform, never the home of what an automation makes.
	outsideScope = "For buckets that live outside the platform, such as a partner's delivery bucket: files an automation makes belong in Resources (manage_resource), and its rows in tables or the application database. "

	listDescription = outsideScope + "List the buckets of an S3 connection, or the objects in one bucket. " +
		"With no bucket: every bucket the connection can see (filtered by the connection's bucket_prefix when it sets one). " +
		"With a bucket: the objects under an optional prefix (refused for a bucket outside the connection's bucket_prefix), grouped by an optional delimiter ('/' lists a folder level), " +
		"up to max_keys per page (default and maximum 1000), continued with the continuation_token the previous page returned. " +
		"Use this to browse a data lake, find the files in a bucket, or discover a key before reading it with s3_object."

	objectDescription = outsideScope + "Act on one S3 object by (bucket, key). action is one of: " +
		"get (download the object's content; text is returned as-is, binary as base64 with is_base64 true, bounded by the connection's max_get_size), " +
		"metadata (size, content type, last modified, ETag and custom metadata without the content), " +
		"put (upload a file to a bucket: content as text, or base64 with is_base64 true, with an optional content_type and metadata map), " +
		"copy (copy the object to dest_key in dest_bucket, defaulting to the same bucket), " +
		"delete (remove the object), " +
		"presign (get a download link or an upload link: a presigned URL for method GET or PUT that expires after expires_in seconds, default 3600, maximum 604800). " +
		"put, copy, delete and presign with method PUT are refused on a read-only connection, and the refusal names the connection; " +
		"presign with method GET is allowed on one. " +
		"On a connection that sets bucket_prefix, every action is refused for a bucket (or a copy's dest_bucket) whose name does not start with it. " +
		"The buckets the platform keeps its own files in are not reached here: read an asset or an export's output with fetch or manage_asset, " +
		"a managed resource with fetch or manage_resource, and a site with manage_site."

	// The s3_object actions.
	actionGet      = "get"
	actionMetadata = "metadata"
	actionPut      = "put"
	actionCopy     = "copy"
	actionDelete   = "delete"
	actionPresign  = "presign"

	methodGet = "GET"
	methodPut = "PUT"

	defaultPresignSeconds = 3600
	maxPresignSeconds     = 604800
	maxListKeys           = 1000
)

var (
	listAnnotations = toolkit.ReadOnlyAnnotations()
	// s3_object carries the read actions too, but put, copy and delete
	// overwrite and remove, so the tool advertises the most it can do.
	objectAnnotations = toolkit.WriteAnnotations(true)

	// The output schemas are the union of upstream's per-tool schemas for the
	// operations each tool performs. Upstream declares no required properties,
	// so a union is exactly the schema of "one of these results", and the
	// platform's output-schema middleware opens the top level as it does for
	// every advertised schema.
	listOutputSchema   = unionOutputSchema(s3tools.ToolListBuckets, s3tools.ToolListObjects)
	objectOutputSchema = unionOutputSchema(s3tools.ToolGetObject, s3tools.ToolGetObjectMetadata,
		s3tools.ToolPutObject, s3tools.ToolCopyObject, s3tools.ToolDeleteObject, s3tools.ToolPresignURL)
)

// unionOutputSchema merges the properties of upstream's default output schemas
// for names into one open object schema.
func unionOutputSchema(names ...s3tools.ToolName) map[string]any {
	props := map[string]any{}
	for _, name := range names {
		schema, ok := s3tools.DefaultOutputSchema(name).(map[string]any)
		if !ok {
			continue
		}
		if p, ok := schema["properties"].(map[string]any); ok {
			maps.Copy(props, p)
		}
	}
	return map[string]any{"type": "object", "properties": props}
}

// listInput is the s3_list argument set.
type listInput struct {
	Bucket            string `json:"bucket,omitempty" jsonschema:"bucket to list objects in; omit it to list the connection's buckets instead"`
	Prefix            string `json:"prefix,omitempty" jsonschema:"only objects whose key starts with this prefix"`
	Delimiter         string `json:"delimiter,omitempty" jsonschema:"groups keys at this character, commonly '/' to list one folder level; grouped prefixes come back as common_prefixes"`
	MaxKeys           int32  `json:"max_keys,omitempty" jsonschema:"objects per page, 1-1000 (default 1000)"`
	ContinuationToken string `json:"continuation_token,omitempty" jsonschema:"the next_continuation_token of the previous page, to continue listing"`
	Connection        string `json:"connection,omitempty" jsonschema:"S3 connection to use; the default connection when omitted"`
}

// objectInput is the s3_object argument set. Which fields matter depends on
// the action; the description says which.
type objectInput struct {
	Action      string            `json:"action" jsonschema:"one of get, metadata, put, copy, delete, presign"`
	Bucket      string            `json:"bucket" jsonschema:"bucket holding the object"`
	Key         string            `json:"key" jsonschema:"key (path) of the object"`
	Connection  string            `json:"connection,omitempty" jsonschema:"S3 connection to use; the default connection when omitted"`
	Content     string            `json:"content,omitempty" jsonschema:"put: the content to upload, as text or as base64 when is_base64 is true"`
	ContentType string            `json:"content_type,omitempty" jsonschema:"put: MIME type of the content (default application/octet-stream)"`
	IsBase64    bool              `json:"is_base64,omitempty" jsonschema:"put: content is base64-encoded binary"`
	Metadata    map[string]string `json:"metadata,omitempty" jsonschema:"put or copy: custom metadata to attach; on copy it replaces the source's"`
	DestBucket  string            `json:"dest_bucket,omitempty" jsonschema:"copy: destination bucket (default: the same bucket)"`
	DestKey     string            `json:"dest_key,omitempty" jsonschema:"copy: destination key"`
	Method      string            `json:"method,omitempty" jsonschema:"presign: GET for a download link (default) or PUT for an upload link; PUT is refused on a read-only connection"`
	ExpiresIn   int               `json:"expires_in,omitempty" jsonschema:"presign: seconds until the URL expires (default 3600, maximum 604800)"`
}

// handleList is s3_list: buckets when no bucket is named, objects when one is.
func (t *Toolkit) handleList(ctx context.Context, _ *mcp.CallToolRequest, in listInput) (*mcp.CallToolResult, any, error) {
	op := toolList + ".objects"
	if in.Bucket == "" {
		op = toolList + ".buckets"
	}
	ctx, call := begin(ctx, op, in.Connection)
	res, out := t.list(ctx, in)
	t.observe(ctx, call, res)
	return res, out, nil
}

func (t *Toolkit) list(ctx context.Context, in listInput) (res *mcp.CallToolResult, out any) {
	client, err := t.clientFor(in.Connection)
	if err != nil {
		return s3tools.ErrorResult(err.Error()), nil
	}
	prefix := t.settings(in.Connection).bucketPrefix
	if in.Bucket == "" {
		return listBuckets(ctx, client, prefix)
	}
	if refused := refuseReserved(in.Bucket); refused != nil {
		return refused, nil
	}
	if refused := t.refuseOutsidePrefix(in.Connection, prefix, in.Bucket); refused != nil {
		return refused, nil
	}
	return listObjects(ctx, client, in)
}

// refuseOutsidePrefix is the bucket_prefix limit (#2584): a connection that
// sets a prefix serves only the buckets whose name starts with it, whichever
// tool or action names the bucket, so a caller cannot reach a bucket the
// connection lists none of by naming it. The bucket is compared exactly as
// sent: S3 bucket names are lowercase and carry no spaces, so nothing is
// folded or trimmed that could make an outside name pass as inside. It returns
// nil when every bucket is inside, or when the connection sets no prefix.
func (t *Toolkit) refuseOutsidePrefix(connection, prefix string, buckets ...string) *mcp.CallToolResult {
	if prefix == "" {
		return nil
	}
	for _, bucket := range buckets {
		if !strings.HasPrefix(bucket, prefix) {
			return s3tools.ErrorResult(outsidePrefix(t.boundName(connection), prefix, bucket))
		}
	}
	return nil
}

// outsidePrefix is the refusal of a bucket outside a connection's
// bucket_prefix, in the one wording every surface answers with.
func outsidePrefix(connection, prefix, bucket string) string {
	return fmt.Sprintf("connection %q is limited to buckets whose name starts with %q: bucket %q is outside it", connection, prefix, bucket)
}

// ReadClient is the client a reader of bucket on the named connection uses
// outside a tool call (#2593: a site or a resource folder loaded from a bucket
// prefix), refused for an unknown connection and for a bucket outside the
// connection's bucket_prefix, the limit s3_list and s3_object apply (#2584). A
// connection is always named: the default connection is never chosen for a
// caller who named none.
func (t *Toolkit) ReadClient(connection, bucket string) (s3tools.S3Client, error) {
	if connection == "" {
		return nil, errors.New("name the S3 connection to read from")
	}
	client, err := t.clientFor(connection)
	if err != nil {
		return nil, notServed(connection, err)
	}
	if r, ok := IsReserved(bucket); ok {
		return nil, errors.New(reservedRefusal(bucket, r))
	}
	if prefix, outside := t.OutsideBucketPrefix(connection, bucket); outside {
		return nil, errors.New(outsidePrefix(connection, prefix, bucket))
	}
	return client, nil
}

// BucketNames is every bucket a connection's credentials list, with no limit
// of the toolkit's applied: what the boot check reads to warn of a granted
// connection that reaches the platform's buckets or a backup (#2616). It is
// never answered to a caller but an administrator trying a connection's
// settings, without the platform's own (#3473).
func (t *Toolkit) BucketNames(ctx context.Context, connection string) ([]string, error) {
	client, err := t.clientFor(connection)
	if err != nil {
		return nil, notServed(connection, err)
	}
	buckets, err := client.ListBuckets(ctx)
	seen(ctx, connection, err)
	if err != nil {
		return nil, fmt.Errorf("listing the buckets of connection %q: %w", connection, err)
	}
	out := make([]string, 0, len(buckets))
	for _, b := range buckets {
		out = append(out, b.Name)
	}
	return out, nil
}

// OutsideBucketPrefix reports whether a bucket lies outside the bucket_prefix
// of the connection named (the default connection for ""), and the prefix it
// was compared with: the limit refuseOutsidePrefix enforces on every call,
// asked ahead of one by the boot check over script destinations (#2584).
func (t *Toolkit) OutsideBucketPrefix(connection, bucket string) (prefix string, outside bool) {
	prefix = t.settings(connection).bucketPrefix
	return prefix, prefix != "" && !strings.HasPrefix(bucket, prefix)
}

// boundName is the connection a call is served by: the one it names, or the
// default connection when it names none.
func (t *Toolkit) boundName(connection string) string {
	if connection == "" {
		return t.name
	}
	return connection
}

func listBuckets(ctx context.Context, client s3tools.S3Client, prefix string) (res *mcp.CallToolResult, out any) {
	buckets, err := client.ListBuckets(ctx)
	if err != nil {
		return s3tools.ErrorResultf("failed to list buckets: %v", err), nil
	}
	result := s3tools.ListBucketsResult{Buckets: make([]s3tools.BucketResult, 0, len(buckets))}
	for _, b := range buckets {
		if prefix != "" && !strings.HasPrefix(b.Name, prefix) {
			continue
		}
		if _, ok := IsReserved(b.Name); ok {
			continue
		}
		result.Buckets = append(result.Buckets, s3tools.BucketResult{Name: b.Name, CreationDate: stamp(b.CreationDate)})
	}
	result.Count = len(result.Buckets)
	return nil, &result
}

func listObjects(ctx context.Context, client s3tools.S3Client, in listInput) (res *mcp.CallToolResult, out any) {
	maxKeys := in.MaxKeys
	if maxKeys <= 0 || maxKeys > maxListKeys {
		maxKeys = maxListKeys
	}
	output, err := client.ListObjects(ctx, in.Bucket, in.Prefix, in.Delimiter, maxKeys, in.ContinuationToken)
	if err != nil {
		return s3tools.ErrorResultf("failed to list objects: %v", err), nil
	}
	result := s3tools.ListObjectsResult{
		Bucket:            in.Bucket,
		Prefix:            in.Prefix,
		Delimiter:         in.Delimiter,
		Objects:           make([]s3tools.ObjectResult, 0, len(output.Objects)),
		CommonPrefixes:    output.CommonPrefixes,
		Count:             len(output.Objects),
		IsTruncated:       output.IsTruncated,
		NextContinueToken: output.NextContinueToken,
	}
	for _, obj := range output.Objects {
		result.Objects = append(result.Objects, s3tools.ObjectResult{
			Key: obj.Key, Size: obj.Size, ETag: obj.ETag, StorageClass: obj.StorageClass, LastModified: stamp(obj.LastModified),
		})
	}
	return nil, &result
}

// handleObject is s3_object: one action over a (bucket, key).
func (t *Toolkit) handleObject(ctx context.Context, _ *mcp.CallToolRequest, in objectInput) (*mcp.CallToolResult, any, error) {
	op := toolObject + "." + operationLabel(in.Action)
	ctx, call := begin(ctx, op, in.Connection)
	res, out := t.object(ctx, in)
	t.observe(ctx, call, res)
	return res, out, nil
}

// operationLabel keeps the metric label to the known actions: the label is a
// series, and a caller-supplied string must not be able to mint series.
func operationLabel(action string) string {
	switch action {
	case actionGet, actionMetadata, actionPut, actionCopy, actionDelete, actionPresign:
		return action
	default:
		return "unknown"
	}
}

func (t *Toolkit) object(ctx context.Context, in objectInput) (res *mcp.CallToolResult, out any) {
	client, settings, refused := t.admitObject(in)
	if refused != nil {
		return refused, nil
	}
	return dispatchObject(ctx, client, settings, in)
}

// admitObject resolves the connection a call names and refuses what cannot
// proceed: a missing bucket or key, an unknown connection, a bucket the
// platform keeps its own data in (#2616) or one outside the connection's
// bucket_prefix (a copy's destination included), or a writing action on a
// read-only connection.
func (t *Toolkit) admitObject(in objectInput) (s3tools.S3Client, connSettings, *mcp.CallToolResult) {
	if in.Bucket == "" {
		return nil, connSettings{}, s3tools.ErrorResult("bucket parameter is required")
	}
	if in.Key == "" {
		return nil, connSettings{}, s3tools.ErrorResult("key parameter is required")
	}
	client, err := t.clientFor(in.Connection)
	if err != nil {
		return nil, connSettings{}, s3tools.ErrorResult(err.Error())
	}
	settings := t.settings(in.Connection)
	buckets := []string{in.Bucket}
	if in.Action == actionCopy && in.DestBucket != "" {
		buckets = append(buckets, in.DestBucket)
	}
	if refused := refuseReserved(buckets...); refused != nil {
		return nil, connSettings{}, refused
	}
	if refused := t.refuseOutsidePrefix(in.Connection, settings.bucketPrefix, buckets...); refused != nil {
		return nil, connSettings{}, refused
	}
	if settings.readOnly && writes(in) {
		return nil, connSettings{}, t.refuseWrite(in)
	}
	return client, settings, nil
}

func dispatchObject(ctx context.Context, client s3tools.S3Client, settings connSettings, in objectInput) (res *mcp.CallToolResult, out any) {
	switch in.Action {
	case actionGet:
		return getObject(ctx, client, in, settings.maxGetSize)
	case actionMetadata:
		return getMetadata(ctx, client, in)
	case actionPut:
		return putObject(ctx, client, in, settings.maxPutSize)
	case actionCopy:
		return copyObject(ctx, client, in)
	case actionDelete:
		return deleteObject(ctx, client, in)
	case actionPresign:
		return presignObject(ctx, client, in)
	default:
		return s3tools.ErrorResultf("unknown action %q: use get, metadata, put, copy, delete or presign", in.Action), nil
	}
}

// objectInputSchema is the schema the SDK infers from objectInput, with the
// action verbs stated as an enum rather than only in prose (#1827): the draft
// write barrier's verb gate reads the enum to prove each verb is classified,
// and a caller reading the schema learns the set without parsing a sentence.
// It panics on a reflection failure, a programming error covered by tests.
func objectInputSchema() *jsonschema.Schema {
	s, err := jsonschema.For[objectInput](nil)
	if err != nil {
		panic("s3: derive the s3_object input schema: " + err.Error())
	}
	s.Properties["action"].Enum = []any{actionGet, actionMetadata, actionPut, actionCopy, actionDelete, actionPresign}
	// Both cases and the empty string (GET), because presignObject reads the
	// method case-insensitively with "" as its default and callers have sent
	// all three; the enum is what lets the draft write barrier prove a PUT
	// presign is classified as a write (#2533).
	s.Properties["method"].Enum = []any{"", methodGet, methodPut, strings.ToLower(methodGet), strings.ToLower(methodPut)}
	return s
}

// writes reports whether a call can change what the bucket holds. A PUT
// presign writes: the URL it returns is a bearer credential that uploads to
// the key until it expires, so a read-only connection refuses to mint one as
// it refuses put (#2533).
func writes(in objectInput) bool {
	switch in.Action {
	case actionPut, actionCopy, actionDelete:
		return true
	case actionPresign:
		return strings.EqualFold(strings.TrimSpace(in.Method), methodPut)
	default:
		return false
	}
}

// refuseWrite is the read-only refusal: it names the connection the write was
// addressed to, so a caller holding several knows which one declined.
func (t *Toolkit) refuseWrite(in objectInput) *mcp.CallToolResult {
	name := t.boundName(in.Connection)
	if in.Action == actionPresign {
		return s3tools.ErrorResultf("connection %q is read-only: s3_object action %q with method PUT is not permitted on it; "+
			"presign with method GET is", name, in.Action)
	}
	return s3tools.ErrorResultf("connection %q is read-only: s3_object action %q is not permitted on it", name, in.Action)
}

func getObject(ctx context.Context, client s3tools.S3Client, in objectInput, maxGet int64) (res *mcp.CallToolResult, out any) {
	if maxGet > 0 {
		meta, err := client.GetObjectMetadata(ctx, in.Bucket, in.Key)
		if err != nil {
			return s3tools.ErrorResultf("failed to get object metadata: %v", err), nil
		}
		if meta.Size > maxGet {
			return s3tools.ErrorResultf("%v: object size %d bytes exceeds limit of %d bytes", s3tools.ErrSizeLimitExceeded, meta.Size, maxGet), nil
		}
	}
	content, err := client.GetObject(ctx, in.Bucket, in.Key)
	if err != nil {
		return s3tools.ErrorResultf("failed to get object: %v", err), nil
	}
	result := s3tools.GetObjectResult{
		Bucket: in.Bucket, Key: in.Key, Size: content.Size, ContentType: content.ContentType,
		ETag: content.ETag, Metadata: content.Metadata, LastModified: stamp(content.LastModified),
	}
	if isTextContent(content.ContentType, content.Body) {
		result.Content = string(content.Body)
	} else {
		result.Content, result.IsBase64 = base64.StdEncoding.EncodeToString(content.Body), true
	}
	return nil, &result
}

func getMetadata(ctx context.Context, client s3tools.S3Client, in objectInput) (res *mcp.CallToolResult, out any) {
	meta, err := client.GetObjectMetadata(ctx, in.Bucket, in.Key)
	if err != nil {
		return s3tools.ErrorResultf("failed to get object metadata: %v", err), nil
	}
	return nil, &s3tools.GetObjectMetadataResult{
		Bucket: in.Bucket, Key: in.Key, Size: meta.Size, ContentType: meta.ContentType, ContentLength: meta.ContentLength,
		ETag: meta.ETag, Metadata: meta.Metadata, LastModified: stamp(meta.LastModified),
	}
}

func putObject(ctx context.Context, client s3tools.S3Client, in objectInput, maxPut int64) (res *mcp.CallToolResult, out any) {
	if in.Content == "" {
		return s3tools.ErrorResult("content parameter is required"), nil
	}
	body := []byte(in.Content)
	if in.IsBase64 {
		decoded, err := base64.StdEncoding.DecodeString(in.Content)
		if err != nil {
			return s3tools.ErrorResultf("failed to decode base64 content: %v", err), nil
		}
		body = decoded
	}
	if maxPut > 0 && int64(len(body)) > maxPut {
		return s3tools.ErrorResultf("%v: content size %d bytes exceeds limit of %d bytes", s3tools.ErrSizeLimitExceeded, len(body), maxPut), nil
	}
	contentType := in.ContentType
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	output, err := writeObject(ctx, client, &s3client.PutObjectInput{
		Bucket: in.Bucket, Key: in.Key, Body: body, ContentType: contentType, Metadata: in.Metadata,
	})
	if err != nil {
		return s3tools.ErrorResultf("failed to put object: %v", err), nil
	}
	return nil, &s3tools.PutObjectResult{Bucket: in.Bucket, Key: in.Key, Size: int64(len(body)), ETag: output.ETag, VersionID: output.VersionID}
}

// streamingClient is a connection client that can upload through the
// multipart uploader. mcp-s3's *client.Client is one; the tool-layer interface
// does not name the method, so it is asked for here.
type streamingClient interface {
	PutObjectStream(ctx context.Context, input *s3client.PutObjectStreamInput) (*s3client.PutObjectOutput, error)
}

// writeObject stores one object, through the multipart uploader when the
// client has one. A single PutObject sends the body as one signed chunk, which
// a backend that bounds a chunk refuses for a large body (MinIO: "chunk too
// big: choose chunk size <= 16MiB"), and a managed script delivers its
// exports through this action (#1863). A body under one part size still goes
// as one PutObject.
func writeObject(ctx context.Context, client s3tools.S3Client, in *s3client.PutObjectInput) (*s3client.PutObjectOutput, error) {
	sc, ok := client.(streamingClient)
	if !ok {
		out, err := client.PutObject(ctx, in)
		if err != nil {
			return nil, fmt.Errorf("put object: %w", err)
		}
		return out, nil
	}
	out, err := sc.PutObjectStream(ctx, &s3client.PutObjectStreamInput{
		Bucket: in.Bucket, Key: in.Key, Body: bytes.NewReader(in.Body),
		ContentType: in.ContentType, Metadata: in.Metadata,
	})
	if err != nil {
		return nil, fmt.Errorf("put object stream: %w", err)
	}
	return out, nil
}

func copyObject(ctx context.Context, client s3tools.S3Client, in objectInput) (res *mcp.CallToolResult, out any) {
	if in.DestKey == "" {
		return s3tools.ErrorResult("dest_key parameter is required for copy"), nil
	}
	destBucket := in.DestBucket
	if destBucket == "" {
		destBucket = in.Bucket
	}
	output, err := client.CopyObject(ctx, &s3client.CopyObjectInput{
		SourceBucket: in.Bucket, SourceKey: in.Key, DestBucket: destBucket, DestKey: in.DestKey, Metadata: in.Metadata,
	})
	if err != nil {
		return s3tools.ErrorResultf("failed to copy object: %v", err), nil
	}
	return nil, &s3tools.CopyObjectResult{
		SourceBucket: in.Bucket, SourceKey: in.Key, DestBucket: destBucket, DestKey: in.DestKey,
		ETag: output.ETag, VersionID: output.VersionID, LastModified: stamp(output.LastModified),
	}
}

func deleteObject(ctx context.Context, client s3tools.S3Client, in objectInput) (res *mcp.CallToolResult, out any) {
	if err := client.DeleteObject(ctx, in.Bucket, in.Key); err != nil {
		return s3tools.ErrorResultf("failed to delete object: %v", err), nil
	}
	return nil, &s3tools.DeleteObjectResult{Bucket: in.Bucket, Key: in.Key, Deleted: true}
}

func presignObject(ctx context.Context, client s3tools.S3Client, in objectInput) (res *mcp.CallToolResult, out any) {
	method := strings.ToUpper(in.Method)
	if method == "" {
		method = methodGet
	}
	if method != methodGet && method != methodPut {
		return s3tools.ErrorResultf("invalid method: %s (must be GET or PUT)", in.Method), nil
	}
	expiresIn := in.ExpiresIn
	if expiresIn < 1 {
		expiresIn = defaultPresignSeconds
	}
	if expiresIn > maxPresignSeconds {
		expiresIn = maxPresignSeconds
	}
	expires := time.Duration(expiresIn) * time.Second
	var (
		url *s3client.PresignedURL
		err error
	)
	if method == methodGet {
		url, err = client.PresignGetURL(ctx, in.Bucket, in.Key, expires)
	} else {
		url, err = client.PresignPutURL(ctx, in.Bucket, in.Key, expires)
	}
	if err != nil {
		return s3tools.ErrorResultf("failed to generate presigned %s URL: %v", method, err), nil
	}
	return nil, &s3tools.PresignURLResult{
		Bucket: in.Bucket, Key: in.Key, URL: url.URL, Method: url.Method, ExpiresIn: expiresIn, ExpiresAt: stamp(url.ExpiresAt),
	}
}

// stamp renders a timestamp the way every S3 result does, and nothing for the
// zero time.
func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// isTextContent decides whether a get returns the bytes as text or as base64:
// a textual declared type, or bytes that are valid UTF-8 with no NUL.
func isTextContent(contentType string, body []byte) bool {
	contentType = strings.ToLower(contentType)
	for _, prefix := range []string{
		"text/", "application/json", "application/xml", "application/javascript",
		"application/x-yaml", "application/yaml", "application/toml", "application/x-sh",
	} {
		if strings.Contains(contentType, prefix) {
			return true
		}
	}
	return !slices.Contains(body, 0) && utf8.Valid(body)
}
