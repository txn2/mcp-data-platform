package extractanswer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/exportasync"
)

// fakeRunner runs the work inline and keeps each run by tool and key.
type fakeRunner struct {
	runs     map[string]*exportasync.Run
	startErr error
	findErr  error
}

func (r *fakeRunner) Start(ctx context.Context, tool, key string, work func(context.Context) (*mcp.CallToolResult, error)) (*exportasync.Run, bool, error) {
	if r.startErr != nil {
		return nil, false, r.startErr
	}
	res, _ := work(ctx)
	raw, _ := json.Marshal(res)
	r.runs[tool+key] = &exportasync.Run{Status: exportasync.StatusCompleted, Result: raw}
	return &exportasync.Run{Status: exportasync.StatusRunning, StartedAt: time.Unix(0, 0)}, true, nil
}

func (r *fakeRunner) Find(_ context.Context, tool, key string) (*exportasync.Run, error) {
	if r.findErr != nil {
		return nil, r.findErr
	}
	if run, ok := r.runs[tool+key]; ok {
		return run, nil
	}
	return nil, exportasync.ErrNotFound
}

func members(n int) []Member {
	out := make([]Member, 0, n)
	for i := range n {
		m := Member{Member: fmt.Sprintf("photos/IMG_%04d.jpg", i)}
		m.Path = "media/photos"
		m.Filename, m.Created, m.SizeBytes = fmt.Sprintf("IMG_%04d.jpg", i), i%2 == 0, 1<<20
		m.URI, m.Reference, m.Version = fmt.Sprintf("mcp://user/u/media/img_%04d.jpg", i), fmt.Sprintf("mcp:resource:r%d", i), 1
		if i%3 == 0 {
			m.Filename = fmt.Sprintf("img_%04d.jpg", i)
		}
		out = append(out, m)
	}
	return out
}

func decode(t *testing.T, res *mcp.CallToolResult) (text string, out map[string]any) {
	t.Helper()
	tc, ok := res.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	_ = json.Unmarshal([]byte(tc.Text), &out)
	return tc.Text, out
}

func TestAnswer(t *testing.T) {
	x := Call{Archive: "mcp:resource:a", Folder: "media", Summary: true}
	many := &Archive{Format: "zip", Members: members(200), Skipped: []string{"link"}}
	many.Members[3].TableChanges = []string{"Table t followed onto version 2."}

	_, out := decode(t, Answer(t.Context(), x, many, nil))
	assert.InDelta(t, 200, out["written"], 0)
	assert.InDelta(t, 100, out["created"], 0)
	assert.InDelta(t, 100, out["revised"], 0)
	assert.InDelta(t, 67, out["renamed"], 0)
	assert.InDelta(t, 200<<20, out["bytes"], 0)
	assert.Len(t, out["members"], 10)
	assert.Contains(t, out["message"], "Extracted 200 files (200 MB) from the zip archive into media")
	assert.Contains(t, out["message"], "1 entries were skipped")
	assert.Contains(t, out["message"], "1 tables registered over these files")

	x.Summary = false
	_, out = decode(t, Answer(t.Context(), x, many, nil))
	assert.Len(t, out["members"], 200)
	assert.Contains(t, out["message"], "Skipped because they are links or devices rather than files: link.")
	assert.Contains(t, out["message"], "Table t followed onto version 2.")

	_, out = decode(t, Answer(t.Context(), Call{Summary: true, Asked: true}, &Archive{Format: "zip", Members: members(5)}, nil))
	assert.InDelta(t, 5, out["written"], 0, "summary: true summarizes at any count")

	text, _ := decode(t, Answer(t.Context(), x, nil, errors.New("archive is not a zip")))
	assert.Contains(t, text, "archive is not a zip. Nothing was written.")
	text, _ = decode(t, Answer(t.Context(), x, &Archive{Members: members(1)}, errors.New("disk full")))
	assert.Contains(t, text, "these 1 were written before it: photos/IMG_0000.jpg as mcp://user/u/media/img_0000.jpg (mcp:resource:r0, version 1)")
}

func TestPrefixAnswer(t *testing.T) {
	x := Call{Source: SourceOf(BucketSource{Connection: "assets", Bucket: "web-media", Prefix: "drop/"}), Folder: "media"}
	_, out := decode(t, PrefixAnswer(t.Context(), x, &Archive{Format: "bucket prefix", Members: members(2)}, nil))
	assert.InDelta(t, 2, out["count"], 0)
	assert.Equal(t, "s3://web-media/drop/ on connection assets", out["source"])
	assert.Contains(t, out["message"], "from s3://web-media/drop/ on connection assets")
	assert.True(t, PrefixAnswer(t.Context(), x, nil, errors.New("no access")).IsError)

	x.Summary = true
	_, out = decode(t, PrefixAnswer(t.Context(), x, &Archive{Format: "bucket prefix", Members: members(60)}, nil))
	assert.InDelta(t, 60, out["written"], 0)
	assert.Len(t, out["members"], 10)
	assert.Equal(t, "s3://web-media/drop/ on connection assets", out["source"])
	assert.NotContains(t, out, "archive")
	assert.Contains(t, out["message"], "Extracted 60 files (60 MB) from s3://web-media/drop/ on connection assets into media")
}

func TestLarge(t *testing.T) {
	assert.False(t, Measure{Members: 500, Bytes: BackgroundBytes}.Large())
	assert.True(t, Measure{Members: 501}.Large())
	assert.True(t, Measure{Members: -1, Bytes: BackgroundBytes + 1}.Large())
}

// TestJobs: a large extract answers a job at once, read back by the tool and
// key it started under; another key, a failed run, an unreadable result, a
// runner that will not start and no runner at all each say so.
func TestJobs(t *testing.T) {
	ctx := context.Background()
	r := &fakeRunner{runs: map[string]*exportasync.Run{}}
	x := Call{Archive: "mcp:resource:a", Folder: "media", Summary: true}
	work := func(context.Context) *mcp.CallToolResult {
		return Answer(t.Context(), x, &Archive{Format: "zip", Members: members(900)}, nil)
	}
	_, started := decode(t, StartJob(ctx, r, "manage_resource", sized(x, Measure{Members: 900, Bytes: 900 << 20}), work))
	job, _ := started["job"].(string)
	require.NotEmpty(t, job)
	assert.Equal(t, exportasync.StatusRunning, started["status"])
	assert.Contains(t, started["message"], "The extract of 900 members (900 MB) into media runs in the background. "+
		"Call manage_resource action=extract job="+job)

	_, done := decode(t, ReadJob(ctx, r, "manage_resource", job))
	assert.InDelta(t, 900, done["written"], 0)

	_, big := decode(t, StartJob(ctx, r, "manage_resource", sized(x, Measure{Members: -1, Bytes: 3 << 30}), work))
	assert.Contains(t, big["message"], "The extract of an archive of 3 GB")

	r.runs["manage_resourcerun"] = &exportasync.Run{Status: exportasync.StatusRunning, Progress: exportasync.Progress{PagesFetched: 4, ItemsMerged: 900}}
	_, running := decode(t, ReadJob(ctx, r, "manage_resource", "run"))
	assert.Contains(t, running["message"], "The extract is running: 4 of 900 members written.")

	r.runs["manage_resourcef"] = &exportasync.Run{Status: exportasync.StatusFailed, Message: "the replica stopped."}
	r.runs["manage_resourceb"] = &exportasync.Run{Status: exportasync.StatusCompleted, Result: []byte("{")}
	for key, want := range map[string]string{
		"f":      "The extract under job f failed: the replica stopped. The files it wrote",
		"nobody": "No extract of yours runs under job nobody: a job is read by the person who started it.",
	} {
		text, _ := decode(t, ReadJob(ctx, r, "manage_resource", key))
		assert.Contains(t, text, want)
	}
	assert.True(t, ReadJob(ctx, r, "manage_resource", "b").IsError)
	assert.Contains(t, toolkitText(t, ReadJob(ctx, nil, "manage_resource", "x")), "runs no extract in the background")

	r.findErr = errors.New("database is down")
	assert.Contains(t, toolkitText(t, ReadJob(ctx, r, "manage_resource", job)), "The job could not be read: database is down")
	r.startErr = errors.New("shutting down")
	assert.Contains(t, toolkitText(t, StartJob(ctx, r, "manage_resource", x, work)), "could not be started in the background: shutting down")
}

func toolkitText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	require.True(t, res.IsError)
	text, _ := decode(t, res)
	return text
}

func sized(x Call, m Measure) Call {
	x.Measure = m
	return x
}

// TestExtract: with no runner an extract runs inside its call unmeasured; with
// one, a small extract runs inside it, a large one starts a job under the
// call's tool, and a refused measure answers the refusal.
func TestExtract(t *testing.T) {
	ctx := context.Background()
	x := Call{Folder: "media", Tool: "manage_resource"}
	ran := 0
	run := func(context.Context, Call) *mcp.CallToolResult {
		ran++
		return Answer(t.Context(), x, &Archive{Format: "zip"}, nil)
	}
	measure := func(m Measure, err error) func() (Measure, error) { return func() (Measure, error) { return m, err } }

	Extract(ctx, nil, x, measure(Measure{}, errors.New("never measured")), run)
	r := &fakeRunner{runs: map[string]*exportasync.Run{}}
	Extract(ctx, r, x, measure(Measure{Members: 3}, nil), run)
	assert.Equal(t, 2, ran)
	_, started := decode(t, Extract(ctx, r, x, measure(Measure{Members: 501}, nil), run))
	job, _ := started["job"].(string)
	assert.Contains(t, r.runs, "manage_resource"+job)
	assert.Equal(t, 3, ran, "the job ran the extract")
	text, _ := decode(t, Extract(ctx, r, x, measure(Measure{}, errors.New("too many members")), run))
	assert.Contains(t, text, "too many members. Nothing was written.")
}
