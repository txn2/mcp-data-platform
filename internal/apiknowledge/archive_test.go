package apiknowledge

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/secretscan"
	"github.com/txn2/mcp-data-platform/internal/unarchive"
)

const testManifest = "format: 1\nvendor: Vectorline\nentry: overview\n"

func page(title, body string) string {
	return "---\ntitle: " + title + "\nsummary: S\ntags: [embeddings]\nrelated: [limits]\n---\n" + body
}

func testFiles() map[string]string {
	return map[string]string{
		"manifest.yaml":                testManifest,
		"pages/overview.md":            page("When to use Vectorline", "Use it for many rows."),
		"pages/limits.md":              page("Limits", "Up to 96 inputs."),
		"automations/embed_table.star": "def main():\n    return 1\n",
	}
}

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		f, err := w.Create(name)
		require.NoError(t, err)
		_, err = f.Write([]byte(files[name]))
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	return buf.Bytes()
}

func tarGzOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}))
		_, err := tw.Write([]byte(body))
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	return buf.Bytes()
}

func reason(t *testing.T, err error) string {
	t.Helper()
	var re *RefusedError
	require.True(t, errors.As(err, &re), "want a refusal, got %v", err)
	return re.Reason
}

func TestReadZipAndTarGz(t *testing.T) {
	for name, data := range map[string][]byte{"zip": zipOf(t, testFiles()), "tar.gz": tarGzOf(t, testFiles())} {
		a, err := Read(context.Background(), data, Limits{})
		require.NoError(t, err, name)
		assert.Equal(t, "Vectorline", a.Vendor)
		assert.Equal(t, "overview", a.Entry)
		require.Len(t, a.Pages, 2)
		assert.Equal(t, "limits", a.Pages[0].Slug, "pages in slug order")
		assert.Equal(t, "When to use Vectorline", a.Page("overview").Title)
		assert.Equal(t, "Use it for many rows.", a.Page("overview").Body)
		assert.Equal(t, []string{"embeddings"}, a.Page("overview").Tags)
		require.Len(t, a.Automations, 1)
		assert.Equal(t, "embed_table", a.Automations[0].Name)
		assert.Nil(t, a.Page("nope"))
	}
}

func TestReadRefusals(t *testing.T) {
	ctx := context.Background()
	with := func(edit func(map[string]string)) []byte {
		f := testFiles()
		edit(f)
		return zipOf(t, f)
	}
	cases := map[string]struct {
		data []byte
		lim  Limits
		want string
	}{
		"no manifest":       {with(func(f map[string]string) { delete(f, "manifest.yaml") }), Limits{}, "no manifest.yaml"},
		"wrong format":      {with(func(f map[string]string) { f["manifest.yaml"] = "format: 2\nvendor: V\nentry: overview\n" }), Limits{}, "format 2"},
		"no vendor":         {with(func(f map[string]string) { f["manifest.yaml"] = "format: 1\nentry: overview\n" }), Limits{}, "names no vendor"},
		"bad entry":         {with(func(f map[string]string) { f["manifest.yaml"] = "format: 1\nvendor: V\nentry: Bad Slug\n" }), Limits{}, "is not a page slug"},
		"missing entry":     {with(func(f map[string]string) { delete(f, "pages/overview.md") }), Limits{}, "is not in the archive"},
		"unreadable yaml":   {with(func(f map[string]string) { f["manifest.yaml"] = "format: [\n" }), Limits{}, "could not be read"},
		"unexpected file":   {with(func(f map[string]string) { f["images/a.png"] = "x" }), Limits{}, "which is not manifest.yaml"},
		"bad slug":          {with(func(f map[string]string) { f["pages/Bad_Slug.md"] = page("T", "b") }), Limits{}, "a slug is lowercase"},
		"bad name":          {with(func(f map[string]string) { f["automations/Bad Name.star"] = "x" }), Limits{}, "a name is lowercase"},
		"no front matter":   {with(func(f map[string]string) { f["pages/x.md"] = "just text" }), Limits{}, "has no front matter"},
		"unclosed":          {with(func(f map[string]string) { f["pages/x.md"] = "---\ntitle: T\n" }), Limits{}, "not closed"},
		"bad front matter":  {with(func(f map[string]string) { f["pages/x.md"] = "---\ntitle: [\n---\nb" }), Limits{}, "could not be read"},
		"no title":          {with(func(f map[string]string) { f["pages/x.md"] = "---\nsummary: s\n---\nb" }), Limits{}, "has no title"},
		"archive too large": {zipOf(t, testFiles()), Limits{MaxArchiveBytes: 10}, "max_archive_bytes"},
		"page too large":    {with(func(f map[string]string) { f["pages/x.md"] = page("T", strings.Repeat("a", 2000)) }), Limits{MaxPageBytes: 1000}, "max_page_bytes"},
		"too many pages":    {zipOf(t, testFiles()), Limits{MaxPages: 1}, "max_pages"},
		"automation large":  {with(func(f map[string]string) { f["automations/big.star"] = strings.Repeat("a", 2000) }), Limits{MaxAutomationBytes: 1000}, "max_automation_bytes"},
		"too many autos":    {with(func(f map[string]string) { f["automations/two.star"] = "x" }), Limits{MaxAutomations: 1}, "max_automations"},
		"traversal":         {with(func(f map[string]string) { f["pages/../escape.md"] = "x" }), Limits{}, "could not be read"},
		"not an archive":    {[]byte("this is plainly not an archive file"), Limits{}, "could not be read"},
	}
	for name, c := range cases {
		_, err := Read(ctx, c.data, c.lim)
		assert.Contains(t, reason(t, err), c.want, name)
	}
}

// A limit unarchive enforces is named by the knowledge key that sets it.
func TestArchiveReason(t *testing.T) {
	cases := map[string]struct {
		err  error
		want string
	}{
		"member": {&unarchive.LimitError{Limit: unarchive.LimitMemberBytes, Max: 256 << 10, Member: "pages/z.md"}, `"pages/z.md" is larger than 256 KiB uncompressed (apigateway.catalog_fetch.knowledge.max_page_bytes and apigateway.catalog_fetch.knowledge.max_automation_bytes)`},
		"total":  {&unarchive.LimitError{Limit: unarchive.LimitTotalBytes, Max: 8 << 20}, "the archive is larger than 8 MiB uncompressed, four times apigateway.catalog_fetch.knowledge.max_archive_bytes"},
		"count":  {&unarchive.LimitError{Limit: unarchive.LimitMembers, Max: 308}, "the archive holds more than 308 entries (apigateway.catalog_fetch.knowledge.max_pages and apigateway.catalog_fetch.knowledge.max_automations)"},
		"ratio":  {&unarchive.LimitError{Limit: unarchive.LimitRatio, Max: 500, Member: "pages/z.md"}, `"pages/z.md" expands more than 500 times its compressed size`},
		"other":  {errors.New(" unsupported archive "), "unsupported archive"},
	}
	for name, c := range cases {
		assert.Equal(t, c.want, archiveReason(c.err), name)
	}
}

func TestLimitsNormalized(t *testing.T) {
	l := Limits{}.Normalized()
	assert.Equal(t, Limits{DefaultMaxArchiveBytes, DefaultMaxPages, DefaultMaxPageBytes, DefaultMaxAutomations, DefaultMaxAutomationBytes}, l)
	assert.Equal(t, 5, Limits{MaxPages: 5}.Normalized().MaxPages)
	assert.Equal(t, "512 bytes", describe(512))
	assert.Equal(t, "2 KiB", describe(2048))
	assert.Equal(t, "3 MiB", describe(3<<20))
}

func TestCheck(t *testing.T) {
	a := &Archive{
		Vendor: "Vector\u200bline",
		Entry:  "overview",
		Pages: []Page{
			{Slug: "overview", Title: "Over\u202eview", Body: "Use it.\u200b", Tags: []string{"t\u200d"}},
			{Slug: "migrate", Title: "Migrate", Body: "Call trino_vector_search first."},
			{Slug: "secret", Title: "Secret", Body: "token: Bearer abcdefghijklmnopqrstuvwxyz0123456789"},
			{Slug: "known", Title: "Known", Body: "use deploy-secret-value-123 here"},
		},
		Automations: []Automation{
			{Name: "ok", Source: "def main():\n    return platform.call(\"trino_query\", {})\n"},
			{Name: "bad", Source: "def main():\n    return platform.call(\"trino_nope\", {})\n"},
		},
	}
	c := Checker{
		Registered: func() []string { return []string{"trino_query", "trino_describe_table"} },
		Secrets:    secretscan.Detector{Known: func(context.Context) ([]string, error) { return []string{"deploy-secret-value-123"}, nil }},
	}
	held, err := c.Check(context.Background(), a)
	require.NoError(t, err)
	assert.Equal(t, "Vectorline", a.Vendor, "invisible characters removed")
	assert.Equal(t, "Overview", a.Pages[0].Title)
	assert.Equal(t, "Use it.", a.Pages[0].Body)
	assert.Equal(t, "t", a.Pages[0].Tags[0])

	byName := map[string]string{}
	for _, f := range held {
		byName[f.Kind+":"+f.Name] = f.Reason
	}
	assert.Len(t, held, 4)
	assert.Contains(t, byName["page:migrate"], "trino_vector_search")
	assert.Contains(t, byName["page:secret"], "a bearer token")
	assert.Contains(t, byName["page:secret"], "in the text of the page")
	assert.Equal(t, "It holds what looks like a secret this deployment stores, in the text of the page. The vendor has to take it out.", byName["page:known"])
	assert.NotContains(t, byName["page:known"], "deploy-secret-value-123", "never the value")
	assert.Contains(t, byName["automation:bad"], "trino_nope")
	assert.Equal(t, KindAutomation, held[0].Kind, "automations sort first")

	failing := Checker{Secrets: secretscan.Detector{Known: func(context.Context) ([]string, error) { return nil, errors.New("down") }}}
	_, err = failing.Check(context.Background(), &Archive{})
	assert.Error(t, err)
}

func TestReadRecordings(t *testing.T) {
	files := testFiles()
	files["recordings/run-1.rec"] = "recorded"
	a, err := Read(context.Background(), zipOf(t, files), Limits{})
	require.NoError(t, err)
	assert.Equal(t, []byte("recorded"), a.Recordings["run-1"])

	files["recordings/bad id!.rec"] = "x"
	err = func() error { _, err := Read(context.Background(), zipOf(t, files), Limits{}); return err }()
	assert.Contains(t, reason(t, err), "a run id is letters")
	assert.Equal(t, reason(t, err), err.Error())

	files = testFiles()
	for i := range 5 {
		files["recordings/r"+string(rune('a'+i))+".rec"] = "x"
	}
	_, err = Read(context.Background(), zipOf(t, files), Limits{MaxAutomations: 1})
	assert.Contains(t, reason(t, err), "4 per automation")
}
