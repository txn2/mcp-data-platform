package resourcewrite

// Extracting a bucket prefix (#2593): the objects under a prefix of a bucket on
// an S3 connection written out as managed resources of a folder, each at its
// path under the prefix, so a media folder of tens of thousands of files
// arrives from where it already sits, without passing through tool calls.
//
// Threat model. The boundary is the caller reaching a bucket on one named S3
// connection (internal/bucketsource holds the whole of it: the persona
// connection and tool rules every tool call is authorized under, s3_list and
// s3_object both held, the connection's
// bucket_prefix by the S3 toolkit's own check, the connection always named,
// names no folder can hold refused, and an object store failure reported by
// its code, never by the client's text, so no credential of the connection
// reaches a response, a log, an audit row or an error). A weaker persona can
// make it do nothing beyond s3_list and s3_object get on the same connection.
// What is stored is each object's bytes, written through the lander as the
// caller, which is the authority an archive extraction and an export landing
// write under: the folder must be one the caller may write. Every limit
// (resources.managed.extract) is checked from the listing before the first
// write, and every address is planned first, so a refusal writes nothing. The
// objects are read one at a time and written as they are read, a range held at
// a time, and what was read is held to max_member_bytes and added up against
// max_total_bytes, so an object replaced after the listing is refused.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/bucketsource"
	"github.com/txn2/mcp-data-platform/internal/exportasync"
	"github.com/txn2/mcp-data-platform/internal/opsobs"
	"github.com/txn2/mcp-data-platform/internal/unarchive"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// formatPrefix is what an extraction from a bucket prefix reports as its format.
const formatPrefix = "bucket prefix"

// PrefixExtraction asks for the objects under a bucket prefix to be written out
// as managed resources of a folder (#2593). The fields after Source are an
// archive extraction's.
type PrefixExtraction struct {
	Source        bucketsource.Source
	Scope         string
	ScopeID       string
	Path          string
	Replace       bool
	Description   string
	Tags          []string
	ChangeSummary string
	Index         string
}

// ExtractPrefix lists the prefix, plans an address for every object, and
// writes them in listing order, one object in memory at a time. On a failure
// part way through the result carries the objects written before it.
func (e *Extractor) ExtractPrefix(ctx context.Context, req PrefixExtraction, claims resource.Claims) (*Extracted, error) {
	ctx, op := opsobs.Start(ctx, opsobs.OpResourceExtract)
	out, err := e.landPrefix(ctx, req, claims)
	op.End(ctx, err)
	recordExtraction(ctx, out, err)
	return out, err
}

// MeasurePrefix lists the prefix as ExtractPrefix does, refusing what it
// would refuse, and answers how many objects it holds and their size (#3141),
// before anything is written.
func (e *Extractor) MeasurePrefix(ctx context.Context, req PrefixExtraction) (Measure, error) {
	_, objects, err := e.listPrefix(ctx, req)
	if err != nil {
		return Measure{}, err
	}
	m := Measure{Members: len(objects)}
	for _, o := range objects {
		m.Bytes += o.Size
	}
	return m, nil
}

// listPrefix opens the source and lists its objects within the extract
// limits, refusing an empty prefix.
func (e *Extractor) listPrefix(ctx context.Context, req PrefixExtraction) (*bucketsource.Bucket, []bucketsource.Object, error) {
	if e.buckets == nil {
		return nil, nil, fmt.Errorf("this deployment cannot read a bucket: it has no S3 connections: %w", ErrExtractRefused)
	}
	b, err := e.buckets.Open(ctx, req.Source)
	if err != nil {
		return nil, nil, sourceRefusal(err)
	}
	limits := e.limits(ctx)
	objects, err := b.List(ctx, bucketsource.Limits{
		MaxObjects: limits.MaxMembers, MaxObjectBytes: limits.MaxMemberBytes, MaxTotalBytes: limits.MaxTotalBytes,
		ObjectsKey: settingOf(unarchive.LimitMembers), ObjectBytesKey: settingOf(unarchive.LimitMemberBytes),
		TotalBytesKey: settingOf(unarchive.LimitTotalBytes),
	})
	if err != nil {
		return nil, nil, sourceRefusal(err)
	}
	if len(objects) == 0 {
		return nil, nil, fmt.Errorf("there are no objects under %s: %w", b.Source(), ErrExtractRefused)
	}
	return b, objects, nil
}

func (e *Extractor) landPrefix(ctx context.Context, req PrefixExtraction, claims resource.Claims) (*Extracted, error) {
	b, objects, err := e.listPrefix(ctx, req)
	if err != nil {
		return nil, err
	}
	origin := &resource.Resource{URI: b.Source().String()}
	plans, err := e.planMembers(ctx, origin, membersOf(objects), req.asExtraction(), claims)
	if err != nil {
		return nil, err
	}
	out := &Extracted{Format: formatPrefix, Members: []ExtractedMember{}, Skipped: []string{}}
	for i, p := range plans {
		body, err := b.Stream(ctx, objects[i])
		if err != nil {
			return out, fmt.Errorf("extracting %s: %w", b.Source(), sourceRefusal(err))
		}
		landed, err := e.landObject(ctx, body, p, claims)
		if err != nil {
			return out, fmt.Errorf("extracting %s: %w", b.Source(), err)
		}
		out.Members = append(out.Members, ExtractedMember{Member: objects[i].Path, Landing: *landed})
		exportasync.Report(ctx, len(out.Members), len(plans))
	}
	return out, nil
}

// asExtraction is the archive extraction the addresses are planned as.
func (req PrefixExtraction) asExtraction() Extraction {
	return Extraction{
		Scope: req.Scope, ScopeID: req.ScopeID, Path: req.Path, Replace: req.Replace,
		Description: req.Description, Tags: req.Tags, ChangeSummary: req.ChangeSummary, Index: req.Index,
	}
}

// membersOf is each object as the member an archive extraction plans: its
// directories under the prefix as folders beneath the target, and its name.
func membersOf(objects []bucketsource.Object) []unarchive.Member {
	out := make([]unarchive.Member, 0, len(objects))
	for _, o := range objects {
		segs := strings.Split(o.Path, "/")
		out = append(out, unarchive.Member{Name: o.Path, Dirs: segs[:len(segs)-1], Base: segs[len(segs)-1], Size: o.Size})
	}
	return out
}

// landObject writes one object as it is read. A read the source refused is
// reported in the source's words rather than the writer's.
func (e *Extractor) landObject(ctx context.Context, body *bucketsource.Stream, p memberPlan, claims resource.Claims) (*toolkit.ResourceLanding, error) {
	landed, err := e.landStream(ctx, body, p, claims)
	if cut := body.Err(); err != nil && cut != nil {
		return nil, sourceRefusal(cut)
	}
	return landed, err
}

// landStream writes the object under the type its first bytes and its stored
// type give it.
func (e *Extractor) landStream(ctx context.Context, body *bucketsource.Stream, p memberPlan, claims resource.Claims) (*toolkit.ResourceLanding, error) {
	declared, content, err := contenttype.DetectStream(body.ContentType, body)
	if err != nil {
		return nil, fmt.Errorf("reading the object: %w", err)
	}
	return e.lander.landPlanned(ctx, p.plan, landInput{dest: p.dest, content: content, contentType: declared, claims: claims})
}

// sourceRefusal marks a bucket source's refusal as the caller's to act on.
func sourceRefusal(err error) error {
	if errors.Is(err, bucketsource.ErrRefused) {
		return refused{err: err}
	}
	return err
}
