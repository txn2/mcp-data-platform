// Package extractanswer is what manage_resource extract answers (#1879): each
// member written, or past extractanswer.SummaryAfter members a summary, and a
// large extract's background job (#3141). An archive of 900 photos answered
// 900 entries, which filled the agent's context, and took longer than its
// client waited.
package extractanswer //nolint:revive // max-public-structs: the exported types are one extract contract (the request, a member, the archive, its measure, and the answers: every member, the summary, the job), not a heap of unrelated types.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/exportasync"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcedownload"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

const (
	// SummaryAfter is how many members an answer names one by one before it
	// summarizes.
	SummaryAfter = 50
	// summaryShown is how many members a summary names.
	summaryShown = 10
	// BackgroundMembers is the member count past which a model client's
	// extract runs in the background.
	BackgroundMembers = 500
	// BackgroundBytes is the size past which it does.
	BackgroundBytes int64 = 1 << 30
)

// Member is one member written: its name in the archive, and the resource it
// landed as, in the result shape every resource landing reports.
type Member struct {
	Member string `json:"member"`
	toolkit.ResourceLanding
}

// Archive is what an extraction wrote. On a failure part way through, Members
// are the ones written before it.
type Archive struct {
	Format  string
	Members []Member
	Skipped []string
}

// Measure is how large an extraction would be.
type Measure struct {
	// Members is how many files the selection holds; -1 for an archive
	// measured by its stored size alone.
	Members int
	// Bytes is their size added up.
	Bytes int64
}

// Large is whether an extract of m runs in the background.
func (m Measure) Large() bool {
	return m.Members > BackgroundMembers || m.Bytes > BackgroundBytes
}

// Output is what an extraction reports: the archive it read, and each member
// it wrote as the resource the next call takes.
type Output struct {
	// Archive is the mcp:resource:<id> reference of the archive read.
	Archive string `json:"archive"`
	Format  string `json:"format"`
	// Members are the files written, in archive order, each with its
	// reference, uri, version and what the write did to tables over it.
	Members []Member `json:"members"`
	// Skipped are entries that are not regular files, for which nothing was
	// written.
	Skipped []string `json:"skipped,omitempty"`
	Message string   `json:"message"`
}

// Call is one extract as the call asked for it, and how large it is when it
// was measured.
type Call struct {
	// Archive is the archive's reference, or Source the bucket prefix read
	// (s3://bucket/prefix on connection); Folder is the path the members are
	// filed under.
	Archive, Source, Folder string
	// Summary answers counts and the first members, past SummaryAfter
	// members, in place of every member; Asked, summary: true in the call,
	// answers them at any count.
	Summary, Asked bool
	// Measure is the extract's size, set when it runs in the background.
	Measure Measure
	// Tool is the tool a background extract's job is kept under.
	Tool string
	// Lander files the list of renamed members too long to answer (#3568);
	// nil answers it whole.
	Lander toolkit.ResourceLander
}

// Extract runs an extract inside its call, or with a runner and once
// measured past the background sizes, as a job under x.Tool (#3141).
func Extract(ctx context.Context, runner exportasync.Runner, x Call,
	measure func() (Measure, error), run func(context.Context, Call) *mcp.CallToolResult,
) *mcp.CallToolResult {
	if runner != nil {
		m, err := measure()
		if err != nil {
			return toolkit.ErrorResult(Failure(err, nil))
		}
		if x.Measure = m; m.Large() {
			return StartJob(ctx, runner, x.Tool, x, func(ctx context.Context) *mcp.CallToolResult { return run(ctx, x) })
		}
	}
	return run(ctx, x)
}

// Answer is the result of an extraction that wrote out, or failed with err.
func Answer(ctx context.Context, x Call, out *Archive, err error) *mcp.CallToolResult {
	if err != nil {
		return toolkit.ErrorResult(Failure(err, out))
	}
	if x.summarizes(out) {
		return toolkit.JSONResult(Summarize(ctx, x, out))
	}
	return toolkit.JSONResult(Output{
		Archive: x.Archive, Format: out.Format, Members: out.Members, Skipped: out.Skipped, Message: Message(out),
	})
}

// summarizes is whether an extract that wrote out answers the summary.
func (x Call) summarizes(out *Archive) bool {
	return x.Asked || (x.Summary && len(out.Members) > SummaryAfter)
}

// Message says what the extraction wrote.
func Message(out *Archive) string {
	created, revised := 0, 0
	var changes []string
	for _, m := range out.Members {
		if m.Created {
			created++
		} else {
			revised++
		}
		changes = append(changes, m.TableChanges...)
	}
	msg := fmt.Sprintf("Extracted %d files from the %s archive: %d created, %d recorded as the next version "+
		"of the file already at their address. Register a member as a table with manage_table action=register "+
		"on its reference; with follow left on, extracting to the same address again moves the table to the "+
		"new version.", len(out.Members), out.Format, created, revised)
	if len(out.Skipped) > 0 {
		msg += " Skipped because they are links or devices rather than files: " +
			strings.Join(out.Skipped, ", ") + "."
	}
	return strings.Join(append([]string{msg}, changes...), " ")
}

// Failure is the error an extraction answers, naming the members it had
// already written when it stopped part way through.
func Failure(err error, out *Archive) string {
	if out == nil || len(out.Members) == 0 {
		return err.Error() + ". Nothing was written."
	}
	written := make([]string, 0, len(out.Members))
	for _, m := range out.Members {
		written = append(written, fmt.Sprintf("%s as %s (%s, version %d)", m.Member, m.URI, m.Reference, m.Version))
	}
	return fmt.Sprintf("%s. The extraction stopped there; the member being written when it failed was not "+
		"stored, and these %d were written before it: %s.", err.Error(), len(written), strings.Join(written, "; "))
}

// Summary is what an extract of many members answers.
type Summary struct {
	Archive string `json:"archive,omitempty"`
	// Source is the bucket prefix an extract from a bucket read.
	Source string `json:"source,omitempty"`
	Format string `json:"format"`
	// Folder is the path the members were filed under.
	Folder string `json:"folder"`
	// Written is every member filed; Created and Revised divide it into new
	// files and next versions of a file already at the address.
	Written int `json:"written"`
	Created int `json:"created"`
	Revised int `json:"revised"`
	// Renamed is the members filed under a name other than their own: the
	// address lowercases a name and drops punctuation, or filename named one.
	Renamed int `json:"renamed"`
	// RenamedMembers is each of them with its own path and its address, or
	// RenamedFile the CSV file that lists them when they are many (#3568).
	RenamedMembers []RenamedMember `json:"renamed_members,omitempty"`
	RenamedFile    *RenamedFile    `json:"renamed_file,omitempty"`
	// Skipped is the entries that are links or devices, for which nothing
	// was written.
	Skipped int   `json:"skipped"`
	Bytes   int64 `json:"bytes"`
	// Members are the first summaryShown written.
	Members []Member `json:"members"`
	Message string   `json:"message"`
}

// into is Folder in words.
func (x Call) into() string {
	if strings.Trim(x.Folder, " /") == "" {
		return "the top level of the library"
	}
	return x.Folder
}

// Summarize is the answer to an extract of many members.
func Summarize(ctx context.Context, x Call, out *Archive) Summary {
	s := Summary{
		Archive: x.Archive, Source: x.Source, Format: out.Format, Folder: x.Folder,
		Written: len(out.Members), Skipped: len(out.Skipped),
		Members: out.Members[:min(summaryShown, len(out.Members))],
	}
	tables := 0
	for _, m := range out.Members {
		if m.Created {
			s.Created++
		} else {
			s.Revised++
		}
		s.Bytes += m.SizeBytes
		tables += len(m.TableChanges)
	}
	renamed := renamedOf(x.Folder, out.Members)
	s.Renamed = len(renamed)
	from := "the " + out.Format + " archive"
	if x.Source != "" {
		from = x.Source
	}
	s.Message = fmt.Sprintf("Extracted %d files (%s) from %s into %s: %d created, %d recorded as the next "+
		"version of the file already at their address, %d filed under a name other than their own. members names the "+
		"first %d; manage_resource action=list path=%s lists every one, 100 a page.",
		s.Written, resourcedownload.FormatBytes(s.Bytes), from, x.into(), s.Created, s.Revised, s.Renamed,
		len(s.Members), x.Folder)
	s.Message += s.nameRenamed(ctx, x, renamed)
	if s.Skipped > 0 {
		s.Message += fmt.Sprintf(" %d entries were skipped because they are links or devices rather than files.", s.Skipped)
	}
	if tables > 0 {
		s.Message += fmt.Sprintf(" %d tables registered over these files moved or fell behind; extract with "+
			"summary=false names each.", tables)
	}
	return s
}

// Job is what a background extract answers: when it starts, and on a read
// while it runs.
type Job struct {
	Job    string `json:"job"`
	Status string `json:"status"`
	// Members is how many the archive holds, -1 when it was too large to
	// count before the extract; Written is how many are filed so far.
	Members   int       `json:"members"`
	Written   int       `json:"written"`
	Bytes     int64     `json:"bytes,omitempty"`
	StartedAt time.Time `json:"started_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Message   string    `json:"message"`
}

// howToRead is the sentence a background extract's caller reads it again by.
func howToRead(tool, job string) string {
	return "Call " + tool + " action=extract job=" + job + " to read its progress and, once it is done, its summary."
}

// StartJob runs work in the background under tool on runner and answers its
// job.
func StartJob(ctx context.Context, runner exportasync.Runner, tool string, x Call, work func(context.Context) *mcp.CallToolResult) *mcp.CallToolResult {
	m := x.Measure
	job, err := exportasync.NewKey()
	if err != nil {
		return toolkit.ErrorResult(err.Error())
	}
	run, _, err := runner.Start(ctx, tool, job, func(ctx context.Context) (*mcp.CallToolResult, error) {
		return work(ctx), nil
	})
	if err != nil {
		return toolkit.ErrorResult("The extract could not be started in the background: " + err.Error() + ". Nothing was written.")
	}
	size := fmt.Sprintf("%d members (%s)", m.Members, resourcedownload.FormatBytes(m.Bytes))
	if m.Members < 0 {
		size = "an archive of " + resourcedownload.FormatBytes(m.Bytes)
	}
	return toolkit.JSONResult(Job{
		Job: job, Status: run.Status, Members: m.Members, Bytes: m.Bytes, StartedAt: run.StartedAt, UpdatedAt: run.UpdatedAt,
		Message: "The extract of " + size + " into " + x.into() + " runs in the background. " + howToRead(tool, job),
	})
}

// ReadJob answers a read of a background extract: its progress while it runs,
// the extract's own answer once done. Only the caller who started it finds
// it; a nil runner runs none.
func ReadJob(ctx context.Context, runner exportasync.Runner, tool, job string) *mcp.CallToolResult {
	if runner == nil {
		return toolkit.ErrorResult("This deployment runs no extract in the background, so there is no job " + job + ".")
	}
	run, err := runner.Find(ctx, tool, job)
	switch {
	case errors.Is(err, exportasync.ErrNotFound):
		return toolkit.ErrorResult("No extract of yours runs under job " + job + ": a job is read by the person who " +
			"started it.")
	case err != nil:
		return toolkit.ErrorResult("The job could not be read: " + err.Error())
	}
	switch run.Status {
	case exportasync.StatusRunning:
		p := run.Progress
		return toolkit.JSONResult(Job{
			Job: job, Status: run.Status, Members: p.ItemsMerged, Written: p.PagesFetched,
			StartedAt: run.StartedAt, UpdatedAt: run.UpdatedAt,
			Message: fmt.Sprintf("The extract is running: %d of %d members written. %s", p.PagesFetched, p.ItemsMerged, howToRead(tool, job)),
		})
	case exportasync.StatusCompleted:
		res, err := exportasync.Result(run)
		if err != nil {
			return toolkit.ErrorResult(err.Error())
		}
		return res
	default:
		return toolkit.ErrorResult("The extract under job " + job + " failed: " + run.Message + " The files it wrote " +
			"before it stopped stay filed; list the folder to see them.")
	}
}

// Request is what manage_resource extract asks of the extractor.
type Request struct {
	ArchiveID     string
	Scope         string
	ScopeID       string
	Path          string
	Members       string
	Filename      string
	Replace       bool
	Description   string
	Tags          []string
	ChangeSummary string
	// Index is how search indexes every member (#2111).
	Index string
	// Types is the type members are filed under by extension (#3025).
	Types map[string]string
}

// BucketSource names the objects under a prefix of a bucket on a connection
// (#2593).
type BucketSource struct {
	Connection string `json:"connection"`
	Bucket     string `json:"bucket"`
	Prefix     string `json:"prefix,omitempty"`
}

// PrefixRequest is what extract with from_bucket asks of the extractor: an
// extraction whose members are the objects under a prefix.
type PrefixRequest struct {
	Source        BucketSource
	Scope         string
	ScopeID       string
	Path          string
	Replace       bool
	Description   string
	Tags          []string
	ChangeSummary string
	Index         string
}

// PrefixOutput is what an extraction from a bucket prefix reports.
type PrefixOutput struct {
	// Source is the bucket prefix read: s3://bucket/prefix on connection.
	Source  string   `json:"source"`
	Members []Member `json:"members"`
	Count   int      `json:"count"`
	Message string   `json:"message"`
}

// SourceOf names a bucket prefix as an answer reports it.
func SourceOf(src BucketSource) string {
	return fmt.Sprintf("s3://%s/%s on connection %s", src.Bucket, src.Prefix, src.Connection)
}

// PrefixAnswer is the result of an extraction from the bucket prefix
// x.Source that wrote out, or failed with err: every object, or past
// SummaryAfter with x.Summary a summary (#3141).
func PrefixAnswer(ctx context.Context, x Call, out *Archive, err error) *mcp.CallToolResult {
	if err != nil {
		return toolkit.ErrorResult(Failure(err, out))
	}
	if x.summarizes(out) {
		return toolkit.JSONResult(Summarize(ctx, x, out))
	}
	return toolkit.JSONResult(PrefixOutput{
		Source: x.Source, Members: out.Members, Count: len(out.Members),
		Message: strings.Replace(Message(out), "from the "+out.Format+" archive", "from "+x.Source, 1),
	})
}
