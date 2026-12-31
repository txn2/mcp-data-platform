// Package discussed is what people wrote in the discussions of a project, for
// its timeline (#3735). A comment is kept in its discussion alone: what somebody
// wrote, and the files that came with it, are read by the id of the comment for
// the lines that are shown, as they are then.
package discussed

import (
	"context"
	"slices"
	"strings"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/mdwords"
	"github.com/txn2/mcp-data-platform/internal/project"
)

const (
	// MaxText is how much of a comment, or of a value, a line has: less than the
	// page folds.
	MaxText = 250
	// readText is how much of a comment is read for it.
	readText = 4096
	// formatMarkdown is a comment written in Markdown (formatMarkdown).
	formatMarkdown = "markdown"
)

// Comment is what somebody wrote in a discussion, apart from the timeline's own
// words: it is theirs, and says nothing the timeline vouches for.
type Comment struct {
	ID string `json:"id" example:"tev_41c0"`
	By string `json:"by" example:"dana@example.com"`
	// Text is how it begins, without the marks of Markdown.
	Text string `json:"text" example:"The desk wants January first."`
	// Reply marks an answer to a comment.
	Reply bool   `json:"reply,omitempty"`
	Files []File `json:"files,omitempty"`
}

// File is a file that came with a comment, for a reader who may open it.
type File struct {
	ResourceID string `json:"resource_id" example:"res_91b2"`
	Name       string `json:"name" example:"booking.png"`
	Path       string `json:"path,omitempty" example:"/portal/resources/res_91b2"`
	// Picture is a file a browser draws.
	Picture bool `json:"-"`
}

// Scan reads one row's columns.
type Scan = func(dest ...any) error

// Reader reads comments.
type Reader struct {
	// Each runs one on every row a statement answers; what names them in an
	// error.
	Each func(ctx context.Context, what, stmt string, values []any, one func(scan Scan) error) error
	// Items opens files by the library's own rule. With none, no file is named.
	Items project.Items
}

// Texts is how each of ids begins. onPage says of a comment whether it is on a
// page of Knowledge.
func (r *Reader) Texts(ctx context.Context, ids []string, onPage func(id string) bool) (map[string]string, error) {
	kept, err := r.asWritten(ctx, ids)
	out := make(map[string]string, len(kept))
	for id, w := range kept {
		out[id] = w.first(onPage(id))
	}
	return out, err
}

// written is the beginning of a comment as it was written, and how.
type written struct{ body, format string }

// first is the first line of w that has words. One without a format was written
// before there were any: its page showed it as Markdown, and an epic or a work
// item as plain text.
func (w written) first(onPage bool) string {
	if w.format == formatMarkdown || (w.format == "" && onPage) {
		return mdwords.First(w.body, MaxText)
	}
	for line := range strings.Lines(w.body) {
		if words := OneLine(line); words != "" {
			return words
		}
	}
	return ""
}

// OneLine is text on one line, no longer than a line has room for.
func OneLine(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if runes := []rune(text); len(runes) > MaxText {
		return strings.TrimSpace(string(runes[:MaxText])) + "…"
	}
	return text
}

// asWritten is the beginning of each of the comments, by id.
func (r *Reader) asWritten(ctx context.Context, ids []string) (map[string]written, error) {
	out := map[string]written{}
	return out, r.Each(ctx, "comments", `SELECT e.id, left(COALESCE(e.body, ''), $2), COALESCE(e.format, '') FROM portal_thread_events e
		WHERE e.id = ANY($1) AND e.deleted_at IS NULL`, []any{pq.Array(ids), readText}, func(scan Scan) error {
		var id string
		var w written
		if err := scan(&id, &w.body, &w.format); err != nil {
			return err
		}
		out[id] = w
		return nil
	})
}

// Files is the files of comments that actor opens by the library's own rule. One
// they cannot open is not named.
func (r *Reader) Files(ctx context.Context, actor project.Actor, ids []string) (map[string][]File, error) {
	of, names, resources := []string{}, []string{}, []string{}
	err := r.Each(ctx, "the files of comments", `SELECT f.event_id, f.resource_id, f.name FROM portal_thread_files f
		WHERE f.event_id = ANY($1) ORDER BY f.event_id, f.position, f.id`, []any{pq.Array(ids)}, func(scan Scan) error {
		var event, resource, name string
		err := scan(&event, &resource, &name)
		of, resources, names = append(of, event), append(resources, resource), append(names, name)
		return err
	})
	if err != nil || len(of) == 0 || r.Items == nil {
		return nil, err
	}
	opens, err := r.Items.Resolve(ctx, actor, project.KindResource, slices.Compact(slices.Sorted(slices.Values(resources))))
	if err != nil {
		return nil, err
	}
	out := map[string][]File{}
	for n, id := range resources {
		if it, ok := opens[id]; ok {
			out[of[n]] = append(out[of[n]], File{ResourceID: id, Name: names[n], Path: it.Path, Picture: isPicture(it)})
		}
	}
	return out, nil
}

// isPicture reports whether a browser draws the file it is. It draws no photo in
// Apple's own format.
func isPicture(it project.Item) bool {
	kind, _ := it.Facts["type"].(string)
	return strings.HasPrefix(kind, "image/") && !strings.HasPrefix(kind, "image/hei")
}

// Holding is which of words each of ids holds, for a search: the whole of a
// comment is searched, and only the words come back.
func (r *Reader) Holding(ctx context.Context, ids, words []string) (map[string]string, error) {
	held := map[string]string{}
	return held, r.Each(ctx, "comments", `SELECT e.id, array_to_string(ARRAY(SELECT w FROM unnest($2::text[]) w WHERE strpos(b.body, w) > 0), ' ')
		FROM portal_thread_events e CROSS JOIN LATERAL (SELECT lower(COALESCE(e.body, '')) AS body) b
		WHERE e.id = ANY($1) AND e.deleted_at IS NULL`, []any{pq.Array(ids), pq.Array(words)}, func(scan Scan) error {
		var id, found string
		err := scan(&id, &found)
		held[id] = found
		return err
	})
}
