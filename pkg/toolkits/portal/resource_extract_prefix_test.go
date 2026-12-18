package portal

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/exportasync"
	"github.com/txn2/mcp-data-platform/internal/portal/extractanswer"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

type fakePrefixExtractor struct {
	got      PrefixExtraction
	claims   resource.Claims
	out      *ExtractedArchive
	err      error
	measure  ArchiveMeasure
	merr     error
	measured int
}

func (f *fakePrefixExtractor) MeasurePrefix(_ context.Context, req PrefixExtraction) (ArchiveMeasure, error) {
	f.got = req
	f.measured++
	return f.measure, f.merr
}

func (f *fakePrefixExtractor) ExtractPrefix(_ context.Context, req PrefixExtraction, claims resource.Claims) (*ExtractedArchive, error) {
	f.got, f.claims = req, claims
	return f.out, f.err
}

func prefixInput() manageResourceInput {
	return manageResourceInput{
		Action: resourceActionExtract, Path: "sites/media", IfExists: "replace", Description: "Site media",
		FromBucket: &BucketSource{Connection: "assets", Bucket: "web-media", Prefix: "drop/"},
	}
}

// extract with from_bucket writes a bucket prefix out as managed resources
// (#2593).
func TestExtractFromABucketPrefix(t *testing.T) {
	tk, _ := resourceToolkit(t)
	x := &fakePrefixExtractor{out: &ExtractedArchive{Format: "bucket prefix", Members: []ExtractedMember{
		landed("logo.svg", "mcp://user/u/sites/media/logo.svg", 1, true),
		landed("2026/chart.csv", "mcp://user/u/sites/media/2026/chart.csv", 1, true),
	}}}
	tk.SetPrefixExtractor(x)

	result := callResource(t, tk, prefixInput())
	require.False(t, result.IsError, errText(t, result))
	assert.Equal(t, PrefixExtraction{
		Source: BucketSource{Connection: "assets", Bucket: "web-media", Prefix: "drop/"},
		Path:   "sites/media", Replace: true, Description: "Site media", Tags: []string{},
	}, x.got)
	assert.NotEmpty(t, x.claims.Sub, "the call's own identity is what the extraction acts under")
	tc, ok := result.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	var out extractanswer.PrefixOutput
	require.NoError(t, json.Unmarshal([]byte(tc.Text), &out))
	assert.Equal(t, "s3://web-media/drop/ on connection assets", out.Source)
	assert.Equal(t, 2, out.Count)
	assert.Contains(t, out.Message, "Extracted 2 files from s3://web-media/drop/ on connection assets: 2 created")
}

func TestExtractFromABucketPrefixRefusals(t *testing.T) {
	tk, _ := resourceToolkit(t)
	assert.Contains(t, errText(t, callResource(t, tk, prefixInput())), "cannot extract from a bucket", "no extractor bound")

	x := &fakePrefixExtractor{}
	tk.SetPrefixExtractor(x)
	for name, change := range map[string]func(*manageResourceInput){
		"an archive too":   func(in *manageResourceInput) { in.Reference = "mcp:resource:a" },
		"members":          func(in *manageResourceInput) { in.Members = "*.csv" },
		"no folder":        func(in *manageResourceInput) { in.Path = "" },
		"a bad if_exists":  func(in *manageResourceInput) { in.IfExists = "sometimes" },
		"an unknown index": func(in *manageResourceInput) { in.Index = "partly" },
	} {
		t.Run(name, func(t *testing.T) {
			in := prefixInput()
			change(&in)
			result := callResource(t, tk, in)
			assert.True(t, result.IsError, name)
		})
	}
	x.err = errors.New(`connection "assets" is not one your persona may use`)
	result := callResource(t, tk, prefixInput())
	assert.Contains(t, errText(t, result), "not one your persona may use")
	assert.Contains(t, errText(t, result), "Nothing was written")
}

// TestABucketPrefixExtractIsSummarizedAndBackgrounded: #3141's rules hold for
// from_bucket: past 50 objects a model client gets the summary naming the
// source, past 500 objects or 1 GiB a job read back with job; a refused
// listing starts nothing.
func TestABucketPrefixExtractIsSummarizedAndBackgrounded(t *testing.T) {
	tk, _ := resourceToolkit(t)
	runner := newJobRunner()
	tk.background = func() exportasync.Runner { return runner }
	x := &fakePrefixExtractor{out: &ExtractedArchive{Format: "bucket prefix", Members: manyMembers(700)}}
	tk.SetPrefixExtractor(x)

	x.measure = ArchiveMeasure{Members: 60, Bytes: 60 << 20}
	_, out := callExtract(modelCtx(), t, tk, prefixInput())
	assert.InDelta(t, 700, out["written"], 0, "a small prefix is extracted inside the call")
	assert.Equal(t, "s3://web-media/drop/ on connection assets", out["source"])
	assert.Len(t, out["members"], 10)
	off := false
	in := prefixInput()
	in.Summary = &off
	_, out = callExtract(modelCtx(), t, tk, in)
	assert.InDelta(t, 700, out["count"], 0, "summary=false answers every object")

	x.measure = ArchiveMeasure{Members: 700, Bytes: 700 << 20}
	_, started := callExtract(modelCtx(), t, tk, prefixInput())
	job, _ := started["job"].(string)
	require.NotEmpty(t, job)
	assert.Contains(t, started["message"], "The extract of 700 members (700 MB) into sites/media runs in the background")
	close(runner.release)
	<-runner.done
	_, done := callExtract(modelCtx(), t, tk, manageResourceInput{Action: resourceActionExtract, Job: job})
	assert.InDelta(t, 700, done["written"], 0)
	assert.Equal(t, "s3://web-media/drop/ on connection assets", done["source"])

	x.merr = errors.New("there are no objects under s3://web-media/drop/")
	res, _ := callExtract(modelCtx(), t, tk, prefixInput())
	assert.Contains(t, errText(t, res), "no objects under s3://web-media/drop/. Nothing was written.")
}
