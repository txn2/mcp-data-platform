package portal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/exportasync"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

// jobRunner runs a background extract on a goroutine apart from the call, the
// way the call-task runner does, and keeps each run in memory.
type jobRunner struct {
	mu       sync.Mutex
	runs     map[string]*exportasync.Run
	done     chan struct{}
	release  chan struct{}
	startErr error
}

func newJobRunner() *jobRunner {
	return &jobRunner{runs: map[string]*exportasync.Run{}, done: make(chan struct{}, 4), release: make(chan struct{})}
}

func (r *jobRunner) Start(ctx context.Context, tool, key string, work func(context.Context) (*mcp.CallToolResult, error)) (*exportasync.Run, bool, error) {
	if r.startErr != nil {
		return nil, false, r.startErr
	}
	r.mu.Lock()
	run := &exportasync.Run{ID: "dpt_1", Status: exportasync.StatusRunning, StartedAt: time.Unix(0, 0)}
	r.runs[tool+key] = run
	snapshot := *run
	r.mu.Unlock()
	cell := &exportasync.Cell{}
	go func() {
		exportasync.Report(exportasync.WithProgress(ctx, cell), 0, 0)
		<-r.release
		res, _ := work(exportasync.WithProgress(context.WithoutCancel(ctx), cell))
		raw, _ := json.Marshal(res)
		r.mu.Lock()
		run.Status, run.Result, run.Progress = exportasync.StatusCompleted, raw, cell.Load()
		r.mu.Unlock()
		r.done <- struct{}{}
	}()
	return &snapshot, true, nil
}

func (r *jobRunner) Find(_ context.Context, tool, key string) (*exportasync.Run, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if run, ok := r.runs[tool+key]; ok {
		cp := *run
		return &cp, nil
	}
	return nil, exportasync.ErrNotFound
}

// manyMembers is n members written, the first created and the rest revised,
// every third filed under a name other than its own.
func manyMembers(n int) []ExtractedMember {
	out := make([]ExtractedMember, 0, n)
	for i := range n {
		m := landed(fmt.Sprintf("photos/IMG_%04d.jpg", i), fmt.Sprintf("mcp://user/u/media/img_%04d.jpg", i), 1, i%2 == 0)
		m.Path, m.Filename = "media/photos", fmt.Sprintf("IMG_%04d.jpg", i)
		if i%3 == 0 {
			m.Filename = fmt.Sprintf("img_%04d.jpg", i)
		}
		m.SizeBytes = 1 << 20
		out = append(out, m)
	}
	return out
}

// modelCtx is a call from a model client over MCP, which carries a result
// budget.
func modelCtx() context.Context { return mcpcontext.WithResultBudget(refCtx(""), 20000) }

func callExtract(ctx context.Context, t *testing.T, tk *Toolkit, input manageResourceInput) (res *mcp.CallToolResult, out map[string]any) {
	t.Helper()
	var err error
	res, _, err = tk.handleManageResource(ctx, nil, input)
	require.NoError(t, err)
	tc, ok := res.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	_ = json.Unmarshal([]byte(tc.Text), &out)
	return res, out
}

func photosInput() manageResourceInput {
	return manageResourceInput{Action: resourceActionExtract, Reference: "mcp:resource:arch1", Path: "media"}
}

// TestExtractSummarizesManyMembers: a model client's extract of more than 50
// members answers counts and the first 10; summary=false answers every one;
// a script's extract answers every one unless it asks for the summary.
func TestExtractSummarizesManyMembers(t *testing.T) {
	tk, x := extractToolkit(t)
	x.out = &ExtractedArchive{Format: "zip", Members: manyMembers(200), Skipped: []string{"link"}}
	x.out.Members[3].TableChanges = []string{"Table t followed onto version 2."}

	res, out := callExtract(modelCtx(), t, tk, photosInput())
	require.False(t, res.IsError)
	assert.InDelta(t, 200, out["written"], 0)
	assert.InDelta(t, 100, out["created"], 0)
	assert.InDelta(t, 100, out["revised"], 0)
	assert.InDelta(t, 67, out["renamed"], 0)
	assert.InDelta(t, 1, out["skipped"], 0)
	assert.InDelta(t, 200<<20, out["bytes"], 0)
	assert.Equal(t, "media", out["folder"])
	assert.Len(t, out["members"], 10)
	assert.Contains(t, out["message"], "Extracted 200 files (200 MB) from the zip archive into media")
	assert.Contains(t, out["message"], "manage_resource action=list path=media lists every one")
	assert.Contains(t, out["message"], "1 entries were skipped")
	assert.Contains(t, out["message"], "1 tables registered over these files")
	assert.Zero(t, x.measured, "with no runner nothing is measured")

	off := false
	in := photosInput()
	in.Summary = &off
	_, out = callExtract(modelCtx(), t, tk, in)
	assert.Len(t, out["members"], 200, "summary=false answers every member")

	_, out = callExtract(refCtx(""), t, tk, photosInput())
	assert.Len(t, out["members"], 200, "a script or REST caller has no context to fill")
	on := true
	in.Summary = &on
	_, out = callExtract(refCtx(""), t, tk, in)
	assert.Len(t, out["members"], 10)

	x.out.Members = x.out.Members[:5]
	_, out = callExtract(modelCtx(), t, tk, photosInput())
	assert.Len(t, out["members"], 5, "an extract of a few members names each")
	_, out = callExtract(modelCtx(), t, tk, in)
	assert.InDelta(t, 5, out["written"], 0, "summary: true summarizes a few members too")
}

// TestExtractRunsLargeArchivesInTheBackground: past 500 members or 1 GiB a
// model client's extract answers a job at once; extract with job reads its
// progress, then the summary; another job, a failed measure and a runner
// that will not start each say so.
func TestExtractRunsLargeArchivesInTheBackground(t *testing.T) {
	tk, x := extractToolkit(t)
	runner := newJobRunner()
	tk.background = func() exportasync.Runner { return runner }
	x.out = &ExtractedArchive{Format: "zip", Members: manyMembers(900)}

	x.measure = ArchiveMeasure{Members: 120, Bytes: 5 << 20}
	_, out := callExtract(modelCtx(), t, tk, photosInput())
	assert.InDelta(t, 900, out["written"], 0, "a small archive is extracted inside the call")
	assert.Equal(t, 1, x.measured)

	x.measure = ArchiveMeasure{Members: 900, Bytes: 900 << 20}
	res, started := callExtract(modelCtx(), t, tk, photosInput())
	require.False(t, res.IsError)
	job, _ := started["job"].(string)
	require.NotEmpty(t, job)
	assert.Equal(t, exportasync.StatusRunning, started["status"])
	assert.InDelta(t, 900, started["members"], 0)
	assert.Contains(t, started["message"], "The extract of 900 members (900 MB) into media runs in the background")
	assert.Contains(t, started["message"], "action=extract job="+job)

	_, running := callExtract(modelCtx(), t, tk, manageResourceInput{Action: resourceActionExtract, Job: job})
	assert.Equal(t, exportasync.StatusRunning, running["status"])
	assert.Contains(t, running["message"], "The extract is running")

	close(runner.release)
	<-runner.done
	_, done := callExtract(modelCtx(), t, tk, manageResourceInput{Action: resourceActionExtract, Job: job})
	assert.InDelta(t, 900, done["written"], 0)
	assert.Len(t, done["members"], 10)

	x.measure = ArchiveMeasure{Members: -1, Bytes: 3 << 30}
	_, big := callExtract(modelCtx(), t, tk, photosInput())
	assert.Contains(t, big["message"], "The extract of an archive of 3 GB")

	res, _ = callExtract(modelCtx(), t, tk, manageResourceInput{Action: resourceActionExtract, Job: "bg-nobody"})
	require.True(t, res.IsError)
	assert.Contains(t, errText(t, res), "No extract of yours runs under job bg-nobody")

	x.merr = errors.New("archive mcp://user/u/a.zip cannot be extracted: member \"../x\" climbs out of its folder")
	res, _ = callExtract(modelCtx(), t, tk, photosInput())
	require.True(t, res.IsError)
	assert.Contains(t, errText(t, res), "climbs out of its folder. Nothing was written.")

	x.merr = nil
	runner.startErr = errors.New("shutting down")
	res, _ = callExtract(modelCtx(), t, tk, photosInput())
	require.True(t, res.IsError)
	assert.Contains(t, errText(t, res), "could not be started in the background: shutting down")
}

func TestExtractJobStates(t *testing.T) {
	tk, _ := extractToolkit(t)
	res, _ := callExtract(modelCtx(), t, tk, manageResourceInput{Action: resourceActionExtract, Job: "bg-1"})
	assert.Contains(t, errText(t, res), "runs no extract in the background")

	runner := newJobRunner()
	tk.background = func() exportasync.Runner { return runner }
	runner.runs[ManageResourceToolName+"bg-f"] = &exportasync.Run{Status: exportasync.StatusFailed, Message: "the replica stopped."}
	runner.runs[ManageResourceToolName+"bg-b"] = &exportasync.Run{Status: exportasync.StatusCompleted, Result: []byte("{")}
	res, _ = callExtract(modelCtx(), t, tk, manageResourceInput{Action: resourceActionExtract, Job: "bg-f"})
	assert.Contains(t, errText(t, res), "The extract under job bg-f failed: the replica stopped. The files it wrote")
	res, _ = callExtract(modelCtx(), t, tk, manageResourceInput{Action: resourceActionExtract, Job: "bg-b"})
	assert.True(t, res.IsError)
}
