// Package apiknowledge is a vendor's knowledge for an API catalog (#2880):
// the archive of pages and automations the catalog's vendor publishes at a
// URL, read under limits, checked, compared with what is serving, and applied
// or held for an administrator. It is pulled only while a trusted connection
// references the catalog, and seen only by a caller whose persona reaches one.
package apiknowledge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec"
	"github.com/txn2/mcp-data-platform/internal/unarchive"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// FormatVersion is the archive format this platform reads.
const FormatVersion = 1

// Limits bound one archive. A non-positive field takes its default. They are
// the apigateway.catalog_fetch.knowledge configuration section, so the key a
// refusal names is the key an operator raises.
type Limits struct {
	MaxArchiveBytes    int64 `yaml:"max_archive_bytes"`
	MaxPages           int   `yaml:"max_pages"`
	MaxPageBytes       int64 `yaml:"max_page_bytes"`
	MaxAutomations     int   `yaml:"max_automations"`
	MaxAutomationBytes int64 `yaml:"max_automation_bytes"`
}

// The defaults, and the configuration keys a refusal names.
const (
	DefaultMaxArchiveBytes    = 20 << 20
	DefaultMaxPages           = 200
	DefaultMaxPageBytes       = 256 << 10
	DefaultMaxAutomations     = 100
	DefaultMaxAutomationBytes = 256 << 10

	limitPrefix = "apigateway.catalog_fetch.knowledge."
)

// Normalized returns the limits with every non-positive field at its default.
func (l Limits) Normalized() Limits {
	if l.MaxArchiveBytes <= 0 {
		l.MaxArchiveBytes = DefaultMaxArchiveBytes
	}
	if l.MaxPages <= 0 {
		l.MaxPages = DefaultMaxPages
	}
	if l.MaxPageBytes <= 0 {
		l.MaxPageBytes = DefaultMaxPageBytes
	}
	if l.MaxAutomations <= 0 {
		l.MaxAutomations = DefaultMaxAutomations
	}
	if l.MaxAutomationBytes <= 0 {
		l.MaxAutomationBytes = DefaultMaxAutomationBytes
	}
	return l
}

// Archive is a vendor's archive as read: its manifest, its pages and its
// automations, in name order, and the recorded runs its automations' tests
// replay, by run id.
type Archive struct {
	Vendor      string            `json:"vendor"`
	Entry       string            `json:"entry"`
	Pages       []Page            `json:"pages"`
	Automations []Automation      `json:"automations"`
	Recordings  map[string][]byte `json:"recordings,omitempty"`
}

// Page is one knowledge page: pages/<slug>.md, front matter then markdown.
type Page struct {
	Slug    string   `json:"slug"`
	Title   string   `json:"title"`
	Summary string   `json:"summary"`
	Tags    []string `json:"tags"`
	Body    string   `json:"body"`
}

// Automation is one script: automations/<name>.star, exactly the source a
// person would save, with what the manifest says of it. Whether it is a
// template or a library is read from the source; a library names its
// version, which never changes once published.
type Automation struct {
	Name        string         `json:"name"`
	Source      string         `json:"source"`
	Description string         `json:"description,omitempty"`
	Version     int            `json:"version,omitempty"`
	Params      []script.Param `json:"params,omitempty"`
}

var (
	slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)
	runRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,79}$`)
)

// ValidSlug reports whether s is a vendor page slug.
func ValidSlug(s string) bool { return slugRe.MatchString(s) }

// ValidName reports whether s is a vendor automation name.
func ValidName(s string) bool { return nameRe.MatchString(s) }

// RefusedError is an archive refused whole: nothing from it applies. Its text
// is the reason an administrator reads on the catalog page.
type RefusedError struct{ Reason string }

func (e *RefusedError) Error() string { return e.Reason }

func refused(format string, a ...any) error {
	return &RefusedError{Reason: fmt.Sprintf(format, a...)}
}

// Read reads an archive from its bytes under lim, refusing it whole when it
// passes a limit, holds an unsafe or unexpected entry, or its manifest is
// missing or wrong.
func Read(ctx context.Context, data []byte, lim Limits) (*Archive, error) {
	lim = lim.Normalized()
	if int64(len(data)) > lim.MaxArchiveBytes {
		return nil, refused("the archive is %s, over the %s limit (%smax_archive_bytes)",
			describe(int64(len(data))), describe(lim.MaxArchiveBytes), limitPrefix)
	}
	src := unarchive.Source{Name: "archive", Size: int64(len(data)), Fetch: bytesRange(data)}
	arc, err := unarchive.Open(ctx, src, "", unarchive.Limits{
		MaxMemberBytes: max(lim.MaxPageBytes, lim.MaxAutomationBytes, 64<<10),
		MaxTotalBytes:  lim.MaxArchiveBytes * 4,
		MaxMembers:     lim.MaxPages + lim.MaxAutomations + 8,
	})
	if err != nil {
		return nil, refused("the archive could not be read: %s", archiveReason(err))
	}
	r := reader{lim: lim, out: &Archive{}}
	if err := arc.Extract(ctx, r.member); err != nil {
		if _, ok := errors.AsType[*RefusedError](err); ok {
			return nil, err //nolint:wrapcheck // a refusal is read by its type and shown as it is
		}
		return nil, refused("the archive could not be read: %s", archiveReason(err))
	}
	return r.finish()
}

// TooLarge is the refusal of an archive whose download passed max bytes,
// naming the key that sets it.
func TooLarge(maxBytes int64) error {
	return refused("the archive is over the %s limit (%smax_archive_bytes)", describe(maxBytes), limitPrefix)
}

// archiveReason is an unarchive refusal in an administrator's words: a limit
// names the apigateway.catalog_fetch.knowledge key that sets it, not the
// extract key unarchive's own text names.
func archiveReason(err error) string {
	var le *unarchive.LimitError
	if !errors.As(err, &le) {
		return strings.TrimSpace(err.Error())
	}
	subject := "the archive"
	if le.Member != "" {
		subject = strconv.Quote(le.Member)
	}
	switch le.Limit {
	case unarchive.LimitRatio:
		return fmt.Sprintf("%s expands more than %d times its compressed size", subject, le.Max)
	case unarchive.LimitMembers:
		return fmt.Sprintf("%s holds more than %d entries (%smax_pages and %smax_automations)", subject, le.Max, limitPrefix, limitPrefix)
	case unarchive.LimitTotalBytes:
		return fmt.Sprintf("%s is larger than %s uncompressed, four times %smax_archive_bytes", subject, describe(le.Max), limitPrefix)
	default:
		return fmt.Sprintf("%s is larger than %s uncompressed (%smax_page_bytes and %smax_automation_bytes)", subject,
			describe(le.Max), limitPrefix, limitPrefix)
	}
}

type reader struct {
	lim      Limits
	out      *Archive
	manifest bool
	meta     map[string]automationMeta
}

// memberKinds is each directory an archive's members sit in, the extension
// its members carry and what reads one.
var memberKinds = []struct {
	dir, ext string
	add      func(r *reader, name string, data []byte) error
}{
	{"pages", ".md", (*reader).addPage},
	{"automations", ".star", (*reader).addAutomation},
	{"recordings", ".rec", (*reader).addRecording},
}

func (r *reader) member(m unarchive.Member, body io.Reader) error {
	name := path.Clean(strings.TrimPrefix(m.Path(), "./"))
	data, err := io.ReadAll(body)
	if err != nil {
		return fmt.Errorf("reading %s: %w", name, err)
	}
	if name == "manifest.yaml" || name == "manifest.yml" {
		r.manifest = true
		return r.readManifest(data)
	}
	for _, k := range memberKinds {
		if path.Dir(name) == k.dir && path.Ext(name) == k.ext {
			return k.add(r, strings.TrimSuffix(path.Base(name), k.ext), data)
		}
	}
	return refused("the archive holds %q, which is not manifest.yaml, pages/<slug>.md, "+
		"automations/<name>.star or recordings/<run id>.rec", name)
}

type manifest struct {
	Format      int                       `yaml:"format"`
	Vendor      string                    `yaml:"vendor"`
	Entry       string                    `yaml:"entry"`
	Automations map[string]automationMeta `yaml:"automations"`
}

// automationMeta is what the manifest says of one automation.
type automationMeta struct {
	Description string         `yaml:"description"`
	Version     int            `yaml:"version"`
	Params      []script.Param `yaml:"params"`
}

func (r *reader) readManifest(data []byte) error {
	var m manifest
	if err := yaml.Unmarshal(data, &m); err != nil {
		return refused("manifest.yaml could not be read: %s", firstLine(err.Error()))
	}
	if m.Format != FormatVersion {
		return refused("manifest.yaml says format %d; this platform reads format %d", m.Format, FormatVersion)
	}
	r.out.Vendor = strings.TrimSpace(m.Vendor)
	r.out.Entry = strings.TrimSpace(m.Entry)
	if r.out.Vendor == "" {
		return refused("manifest.yaml names no vendor")
	}
	if !ValidSlug(r.out.Entry) {
		return refused("manifest.yaml's entry %q is not a page slug", r.out.Entry)
	}
	r.meta = m.Automations
	return nil
}

// maxRecordingBytes is the most one recorded run may hold.
const maxRecordingBytes = scriptrec.MaxBytes

// recordingsPerAutomation is how many recorded runs an archive may carry for
// each automation it may hold.
const recordingsPerAutomation = 4

func (r *reader) addRecording(id string, data []byte) error {
	if !runRe.MatchString(id) {
		return refused("recording %q: a run id is letters, digits, hyphens and underscores", id)
	}
	if len(data) > maxRecordingBytes {
		return refused("recording %q is over the %s a recording may hold", id, describe(maxRecordingBytes))
	}
	if len(r.out.Recordings) >= r.lim.MaxAutomations*recordingsPerAutomation {
		return refused("the archive holds more than %d recordings (%d per automation, %smax_automations)",
			r.lim.MaxAutomations*recordingsPerAutomation, recordingsPerAutomation, limitPrefix)
	}
	if r.out.Recordings == nil {
		r.out.Recordings = map[string][]byte{}
	}
	r.out.Recordings[id] = data
	return nil
}

func (r *reader) addPage(slug string, data []byte) error {
	if !ValidSlug(slug) {
		return refused("page %q: a slug is lowercase letters, digits and hyphens", slug)
	}
	if int64(len(data)) > r.lim.MaxPageBytes {
		return refused("page %q is %s, over the %s limit (%smax_page_bytes)", slug, describe(int64(len(data))),
			describe(r.lim.MaxPageBytes), limitPrefix)
	}
	if len(r.out.Pages) >= r.lim.MaxPages {
		return refused("the archive holds more than %d pages (%smax_pages)", r.lim.MaxPages, limitPrefix)
	}
	p, err := parsePage(slug, data)
	if err != nil {
		return err
	}
	r.out.Pages = append(r.out.Pages, p)
	return nil
}

func (r *reader) addAutomation(name string, data []byte) error {
	if !ValidName(name) {
		return refused("automation %q: a name is lowercase letters, digits, hyphens and underscores", name)
	}
	if int64(len(data)) > r.lim.MaxAutomationBytes {
		return refused("automation %q is %s, over the %s limit (%smax_automation_bytes)", name,
			describe(int64(len(data))), describe(r.lim.MaxAutomationBytes), limitPrefix)
	}
	if len(r.out.Automations) >= r.lim.MaxAutomations {
		return refused("the archive holds more than %d automations (%smax_automations)", r.lim.MaxAutomations, limitPrefix)
	}
	r.out.Automations = append(r.out.Automations, Automation{Name: name, Source: string(data)})
	return nil
}

func (r *reader) finish() (*Archive, error) {
	if !r.manifest {
		return nil, refused("the archive has no manifest.yaml")
	}
	sort.Slice(r.out.Pages, func(i, j int) bool { return r.out.Pages[i].Slug < r.out.Pages[j].Slug })
	sort.Slice(r.out.Automations, func(i, j int) bool { return r.out.Automations[i].Name < r.out.Automations[j].Name })
	for i := range r.out.Automations {
		a := &r.out.Automations[i]
		m := r.meta[a.Name]
		a.Description, a.Version, a.Params = strings.TrimSpace(m.Description), m.Version, m.Params
		if a.Version < 0 {
			return nil, refused("automation %q: its version must be a positive whole number", a.Name)
		}
	}
	if r.out.Page(r.out.Entry) == nil {
		return nil, refused("the entry page %q named in manifest.yaml is not in the archive", r.out.Entry)
	}
	return r.out, nil
}

// Page is the archive's page with slug, or nil.
func (a *Archive) Page(slug string) *Page {
	for i := range a.Pages {
		if a.Pages[i].Slug == slug {
			return &a.Pages[i]
		}
	}
	return nil
}

type frontMatter struct {
	Title   string   `yaml:"title"`
	Summary string   `yaml:"summary"`
	Tags    []string `yaml:"tags"`
}

func parsePage(slug string, data []byte) (Page, error) {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return Page{}, refused("page %q has no front matter", slug)
	}
	end := strings.Index(text[4:], "\n---")
	if end < 0 {
		return Page{}, refused("page %q: its front matter is not closed with ---", slug)
	}
	var fm frontMatter
	if err := yaml.Unmarshal([]byte(text[4:4+end]), &fm); err != nil {
		return Page{}, refused("page %q: its front matter could not be read: %s", slug, firstLine(err.Error()))
	}
	if strings.TrimSpace(fm.Title) == "" {
		return Page{}, refused("page %q has no title", slug)
	}
	body := strings.TrimLeft(text[4+end+len("\n---"):], "\n")
	return Page{Slug: slug, Title: fm.Title, Summary: fm.Summary, Tags: fm.Tags, Body: body}, nil
}

func bytesRange(data []byte) unarchive.RangeFunc {
	return func(_ context.Context, offset, length int64) ([]byte, error) {
		if offset < 0 || offset > int64(len(data)) {
			return nil, io.EOF
		}
		end := min(offset+length, int64(len(data)))
		return bytes.Clone(data[offset:end]), nil
	}
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

const (
	kib = 1 << 10
	mib = 1 << 20
)

func describe(n int64) string {
	switch {
	case n >= mib:
		return fmt.Sprintf("%.0f MiB", float64(n)/mib)
	case n >= kib:
		return fmt.Sprintf("%.0f KiB", float64(n)/kib)
	default:
		return fmt.Sprintf("%d bytes", n)
	}
}

func sortFindings(f []Finding) {
	sort.Slice(f, func(i, j int) bool {
		if f[i].Kind != f[j].Kind {
			return f[i].Kind < f[j].Kind
		}
		return f[i].Name < f[j].Name
	})
}
