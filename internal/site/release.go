package site

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/pkg/contenttype"
)

// The fields of a redirect rule: from, to, and an optional status.
const (
	minRuleFields = 2
	maxRuleFields = 3
)

// File is one file of a release.
type File struct {
	Path        string `json:"path" example:"css/site.3f2a9c1b.css"`
	SHA256      string `json:"sha256"`
	ContentType string `json:"content_type" example:"text/css"`
	Size        int64  `json:"size"`
	// GzipSize and BrotliSize are the stored variants' sizes, 0 for a file
	// with no such variant.
	GzipSize   int64 `json:"gzip_size,omitempty"`
	BrotliSize int64 `json:"brotli_size,omitempty"`
	// StoredIn is the release whose own prefix holds this file's objects, for
	// a file written before objects were kept by digest; "" for every other.
	StoredIn string `json:"-"`
}

// RenderPrefix begins the StoredIn of a file an environment's content render
// wrote (#2955). Those objects stand apart from the releases' own, which a
// release sweep decides about.
const RenderPrefix = "render:"

// Rendered reports whether an environment's content render wrote the file.
func (f File) Rendered() bool { return strings.HasPrefix(f.StoredIn, RenderPrefix) }

// The trees of a release. Output is what is served. A rendered release also has
// its source, which is what is edited, and the record of what each output read.
const (
	TreeOutput = "output"
	TreeSource = "source"
	TreeRender = "render"
)

// ForViewers is r to someone who does not manage the site: where it came
// from and every name of a file or a page it holds are the managers' to know.
func (r *Release) ForViewers() *Release {
	c := *r
	c.Source, c.Files, c.Redirects, c.Headers = "", nil, []Redirect{}, []HeaderRule{}
	return &c
}

// Redirect is one rule of a release's redirect map. From ending in "/*"
// matches the path and everything beneath it, and ":splat" in To is what the
// "*" matched.
type Redirect struct {
	From   string `json:"from" example:"/old/*"`
	To     string `json:"to" example:"/new/:splat"`
	Status int    `json:"status" example:"301"`
}

// Release is one immutable file set.
type Release struct {
	ID         string `json:"id"`
	SiteID     string `json:"site_id"`
	Number     int    `json:"number" example:"3"`
	Source     string `json:"source,omitempty"`
	Note       string `json:"note,omitempty"`
	FileCount  int    `json:"file_count"`
	TotalBytes int64  `json:"total_bytes"`
	// ManifestSHA256 fixes the file set: the digest of every path and content
	// digest, in path order.
	ManifestSHA256 string     `json:"manifest_sha256"`
	Redirects      []Redirect `json:"redirects"`
	// Headers is what the release's _headers file declared (#2557).
	Headers []HeaderRule `json:"headers"`
	// Contract is what the release's _application file declared (#2679),
	// nil for none: the application it is a front end of and the contract
	// versions it works with.
	Contract  *Contract `json:"contract,omitempty"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	// Base is the number of the release this one was derived from, 0 for a
	// release built from a complete file set.
	Base int `json:"base,omitempty" example:"41"`
	// Files is filled by a read that asks for them. Written with a
	// ManifestParent it holds only what differs from the parent.
	Files []File `json:"files,omitempty"`
	// ManifestParent is the release whose file set this one amends, "" for a
	// release that holds its whole file set. ManifestDepth counts the links
	// back to one that does.
	ManifestParent string `json:"-"`
	ManifestDepth  int    `json:"-"`
	// Removed is the paths this release takes out of its parent's file set.
	Removed []string `json:"-"`
	// Rendered is true for a release with a source tree of its own; a release
	// without one serves the files it was published with.
	Rendered bool `json:"rendered,omitempty"`
	// SourceFiles and SourceRemoved are Files and Removed for the source tree.
	SourceFiles   []File   `json:"-"`
	SourceRemoved []string `json:"-"`
	// RenderIndex is the file holding what each output read.
	RenderIndex *File `json:"-"`
	// PrivateMaps is true when the release's source maps are served only to
	// the site's managers (#2784).
	PrivateMaps bool `json:"private_maps,omitempty"`
	// Pruned is true once a sweep removed the release's files (#2602); its
	// record stays so the deployments and approvals naming it read as before.
	Pruned   bool       `json:"pruned,omitempty"`
	PrunedAt *time.Time `json:"pruned_at,omitempty"`
	// Changes is what the release changed from the release numbered before
	// it, recorded when it was written (#2895); nil when there was nothing
	// to compare against.
	Changes *ReleaseChanges `json:"changes,omitempty"`
	// RenderID is the render of it the environment routed to serves (#2955),
	// "" for the release's own files.
	RenderID string `json:"-"`
}

// ReleaseChanges counts what a release changed from the one before it, by
// site.DiffFiles' rule, and the change in the bytes it serves.
type ReleaseChanges struct {
	Added      int   `json:"added" example:"1"`
	Changed    int   `json:"changed" example:"4"`
	Removed    int   `json:"removed" example:"0"`
	SizeChange int64 `json:"size_change" example:"-2048"`
}

// Deployment is one recorded move of an environment's pointer.
type Deployment struct {
	Environment string `json:"environment"`
	Action      string `json:"action" example:"promote"`
	From        int    `json:"from_release"`
	To          int    `json:"to_release"`
	Actor       string `json:"actor"`
	// Detail is what a status change said: the offline message or the
	// redirect target (#2631, #2632); a rename's old name (#2630); the branch
	// and its release for a branch released into the site (#2893).
	Detail string `json:"detail,omitempty"`
	// DecidedBy is whose decision carried out a move an agent asked for
	// (#2643), absent for a move a person made.
	DecidedBy string `json:"decided_by,omitempty"`
	// Removed is a move of an environment that was removed (#2630).
	Removed   bool      `json:"removed,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// MovesRelease reports whether the deployment moved the environment's
// pointer, rather than recording a status change or a rename.
func (d Deployment) MovesRelease() bool {
	switch d.Action {
	case ActionOffline, ActionOnline, ActionRedirect, ActionRename:
		return false
	}
	return true
}

// ParseRedirects reads a release's _redirects file: one rule per line, "from
// to [status]", with blank lines and # comments skipped. Status defaults to
// 301 and must be a redirect status. A target is a local path or an http(s)
// URL, and a rule with a control character in it is refused, so nothing in
// the file can write a header of its own.
func ParseRedirects(text string) ([]Redirect, error) {
	out := []Redirect{}
	for i, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		rule, err := parseRedirect(line)
		if err != nil {
			return nil, fmt.Errorf("the _redirects file, line %d: %w", i+1, err)
		}
		out = append(out, rule)
		if len(out) > maxRedirects {
			return nil, fmt.Errorf("the _redirects file holds more than %d rules", maxRedirects)
		}
	}
	return out, nil
}

// RenderRedirects is a redirect map as the _redirects file that parses back to
// it, which is what an edit of that file reads: the rules, without the comments
// the file they were first parsed from may have held.
func RenderRedirects(rules []Redirect) string {
	var b strings.Builder
	for _, r := range rules {
		fmt.Fprintf(&b, "%s %s %d\n", r.From, r.To, r.Status)
	}
	return b.String()
}

func parseRedirect(line string) (Redirect, error) {
	fields := strings.Fields(line)
	if len(fields) < minRuleFields || len(fields) > maxRuleFields {
		return Redirect{}, errors.New("a rule is: from to [status]")
	}
	rule := Redirect{From: fields[0], To: fields[1], Status: http.StatusMovedPermanently}
	if len(fields) == maxRuleFields {
		status, err := strconv.Atoi(fields[2])
		if err != nil {
			return Redirect{}, fmt.Errorf("status %q is not a number", fields[2])
		}
		rule.Status = status
	}
	return rule, ValidateRedirect(rule)
}

// ValidateRedirect checks one rule. Status 200 is a rewrite: the path is
// answered with the file the target names, in place, which is how a
// single-page application answers its own routes (/* /index.html 200).
func ValidateRedirect(r Redirect) error {
	switch r.Status {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
	case http.StatusOK:
		if !localTarget(r.To) {
			return fmt.Errorf("to %q: a rewrite (status 200) answers with a file of this site, so its target is a local path", r.To)
		}
	default:
		return fmt.Errorf("status %d is not a redirect or a rewrite (200)", r.Status)
	}
	if !strings.HasPrefix(r.From, "/") || len(r.From) > maxRedirectLen || hasControl(r.From) {
		return fmt.Errorf("from %q: a path starting with /", r.From)
	}
	if strings.Contains(strings.TrimSuffix(r.From, "/*"), "*") {
		return fmt.Errorf("from %q: * only as the last segment", r.From)
	}
	return validateTarget(r.To)
}

func validateTarget(to string) error {
	if len(to) > maxRedirectLen || hasControl(to) {
		return fmt.Errorf("to %q: too long or holding a control character", to)
	}
	if localTarget(to) {
		return nil
	}
	u, err := url.Parse(to)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("to %q: a local path or an http(s) URL", to)
	}
	return nil
}

// localTarget reports whether to is a path on this site: one leading slash,
// never two (a protocol-relative address) and no backslash, which a browser
// reads as a slash.
func localTarget(to string) bool {
	return strings.HasPrefix(to, "/") && !strings.HasPrefix(to, "//") && !strings.Contains(to, `\`)
}

// hasControl reports a control character or a space: a rule is written as
// space-separated fields, so a space cannot be part of one.
func hasControl(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r <= 0x20 || r == 0x7f })
}

// RollbackTarget is the release a rollback returns an environment to: the one
// named, which the environment must have served and which must not be pruned
// (ErrPruned), or, with to 0, the newest kept release it served before the
// current one. A release it never served is reached by promote.
func RollbackTarget(env *Environment, history []Deployment, to int, gone map[int]bool) (int, error) {
	served := make([]int, 0, len(history))
	for _, d := range history {
		if d.MovesRelease() && !d.Removed && d.To != env.Release {
			served = append(served, d.To)
		}
	}
	if to != 0 {
		switch {
		case !slices.Contains(served, to):
			return 0, fmt.Errorf("environment %q has not served release %d; a release it never served is reached by promote", env.Name, to)
		case gone[to]:
			return 0, ErrPruned
		}
		return to, nil
	}
	return previousRelease(env, served, gone)
}

// previousRelease is the newest kept release the environment served that is
// older than the current one, so a second rollback keeps going back rather
// than returning.
func previousRelease(env *Environment, served []int, gone map[int]bool) (int, error) {
	before := 0
	for _, n := range served {
		if n < env.Release && n > before && !gone[n] {
			before = n
		}
	}
	if before == 0 {
		return 0, fmt.Errorf("environment %q has served no earlier release it still keeps", env.Name)
	}
	return before, nil
}

// Contract is what a site release's _application file declares (#2679): the
// application it is a front end of, and the range of that application's
// contract versions it works with, written as space-separated clauses
// (">=2 <4", "=3", "2"). A release with no _application file, or one naming no
// range, works with every contract.
type Contract struct {
	Application string `json:"application"`
	Range       string `json:"contract"`
}

// ApplicationFile is the release file a contract is declared in. It is read
// at publish and kept on the release, not served.
const ApplicationFile = "_application"

// maxContractBytes bounds the _application file.
const maxContractBytes = 4 << 10

// clause is one bound of a range.
type clause struct {
	op string
	n  int
}

// ParseContract reads an _application file: a JSON object with application
// and contract (a range). An empty file declares nothing.
func ParseContract(text string) (*Contract, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil //nolint:nilnil // an empty file declares nothing
	}
	if len(text) > maxContractBytes {
		return nil, fmt.Errorf("the _application file is %d bytes, more than %d", len(text), maxContractBytes)
	}
	dec := json.NewDecoder(strings.NewReader(text))
	dec.DisallowUnknownFields()
	var c Contract
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf(`the _application file must be a JSON object such as {"application": "store", "contract": ">=2 <4"}: %w`, err)
	}
	c.Application, c.Range = strings.TrimSpace(c.Application), strings.Join(strings.Fields(c.Range), " ")
	if c.Application == "" {
		return nil, errors.New("the _application file names no application")
	}
	if _, err := parseRange(c.Range); err != nil {
		return nil, fmt.Errorf("the _application file: %w", err)
	}
	return &c, nil
}

// Render writes the contract back as the _application file it was read from.
func (c *Contract) Render() string {
	if c == nil {
		return ""
	}
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(c)
	return b.String()
}

// Accepts reports whether the release works with the application's contract
// version v. An application that declares none (0), and a release that names
// no range, are compatible with everything.
func (c *Contract) Accepts(v int) bool {
	if c == nil || c.Range == "" || v == 0 {
		return true
	}
	clauses, err := parseRange(c.Range)
	if err != nil {
		return false
	}
	for _, cl := range clauses {
		if !cl.holds(v) {
			return false
		}
	}
	return true
}

// For reports whether the contract is about the named application: a release
// declaring another application's contract says nothing about this one.
func (c *Contract) For(application string) bool {
	return c != nil && strings.EqualFold(c.Application, application)
}

func (cl clause) holds(v int) bool {
	switch cl.op {
	case ">=":
		return v >= cl.n
	case ">":
		return v > cl.n
	case "<=":
		return v <= cl.n
	case "<":
		return v < cl.n
	default:
		return v == cl.n
	}
}

// errRange is a range clause that is not an operator and a whole number.
var errRange = errors.New(`a contract range is clauses of an operator (>=, >, <=, <, =) and a whole number, such as ">=2 <4"`)

// parseRange reads a range's clauses; "" is no bound.
func parseRange(r string) ([]clause, error) {
	out := []clause{}
	for f := range strings.FieldsSeq(r) {
		op := ""
		for _, p := range []string{">=", "<=", ">", "<", "="} {
			if strings.HasPrefix(f, p) {
				op = p
				break
			}
		}
		n, err := strconv.Atoi(strings.TrimPrefix(f, op))
		if err != nil || n < 0 {
			return nil, errRange
		}
		out = append(out, clause{op: op, n: n})
	}
	return out, nil
}

// Data files are the release files a publish reads into the release rather
// than serving: the redirect map (_redirects), the headers each path carries
// (_headers, #2557) and the application contract (_application, #2679). Each
// reads back as the text it became, so it is edited like any file.
const (
	RedirectsFile = "_redirects"
	HeadersFile   = "_headers"
)

// dataFileType is what a data file reads back as.
const dataFileType = "text/plain; charset=utf-8"

// IsDataFile reports whether a release path is one of its data files.
func IsDataFile(name string) bool {
	return name == RedirectsFile || name == HeadersFile || name == ApplicationFile
}

// DataFile is the text a release's data file reads back as and its type;
// present is false when the release declares nothing in it.
func (r *Release) DataFile(name string) (text, contentType string, present bool) {
	switch name {
	case RedirectsFile:
		return RenderRedirects(r.Redirects), dataFileType, len(r.Redirects) > 0
	case HeadersFile:
		return RenderHeaders(r.Headers), dataFileType, len(r.Headers) > 0
	case ApplicationFile:
		return r.Contract.Render(), "application/json", r.Contract != nil
	}
	return "", "", false
}

// SetDataFile reads a data file's text into the release; "" declares
// nothing, which is what deleting the file does.
func (r *Release) SetDataFile(name, text string) error {
	var err error
	switch name {
	case RedirectsFile:
		r.Redirects = []Redirect{}
		if text != "" {
			r.Redirects, err = ParseRedirects(text)
		}
	case HeadersFile:
		r.Headers = []HeaderRule{}
		if text != "" {
			r.Headers, err = ParseHeaders(text)
		}
	case ApplicationFile:
		r.Contract, err = ParseContract(text)
	}
	return err
}

// SameData reports whether two releases declare the same data files.
func (r *Release) SameData(o *Release) bool {
	for _, name := range []string{RedirectsFile, HeadersFile, ApplicationFile} {
		a, _, _ := r.DataFile(name)
		b, _, _ := o.DataFile(name)
		if a != b {
			return false
		}
	}
	return true
}

// activeTypes are the types a site serves that the shared filename table will
// not name.
var activeTypes = map[string]string{
	".html": "text/html; charset=utf-8", ".htm": "text/html; charset=utf-8",
	".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8",
	".css": "text/css; charset=utf-8", ".svg": "image/svg+xml", ".json": "application/json",
	".wasm": "application/wasm", ".xml": "application/xml", ".txt": dataFileType,
	// TypeScript and JSX are text a person or an agent reads and patches; a
	// release that compiles them never serves them (#2774).
	".ts": dataFileType, ".tsx": dataFileType, ".jsx": dataFileType, ".mts": dataFileType, ".cts": dataFileType,
}

// ServedType is the type a release file is served as, from its name alone:
// never from its bytes or from what a source claimed. A site's own pages and
// scripts are what it is for, so they are named here; the shared table leaves
// them out because elsewhere a filename must not make a file active.
func ServedType(name string) string {
	if ct, ok := activeTypes[strings.ToLower(path.Ext(name))]; ok {
		return ct
	}
	if ct := contenttype.TypeForFilename(name); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

// PublishHook is told of each release a publish stores, once it is recorded:
// the environment it was published to and who published it (#2793).
type PublishHook func(ctx context.Context, rel *Release, environment, by string)

// Call runs the hook; a nil hook does nothing.
func (h PublishHook) Call(ctx context.Context, rel *Release, environment, by string) {
	if h != nil {
		h(ctx, rel, environment, by)
	}
}

// WithoutFiles is a copy of the release without its file list, as a reply
// reports it.
func (r *Release) WithoutFiles() *Release {
	c := *r
	c.Files = nil
	return &c
}

// TotalSize is the bytes a file set serves.
func TotalSize(files []File) int64 {
	var total int64
	for _, f := range files {
		total += f.Size
	}
	return total
}

// DiffFiles is what serving target in place of base changes, read from each
// file's digest: the paths changed, added and removed, each sorted.
func DiffFiles(base, target []File) (changed, added, removed []string) {
	changed, added = []string{}, []string{}
	before := make(map[string]string, len(base))
	for _, f := range base {
		before[f.Path] = f.SHA256
	}
	for _, f := range target {
		digest, ok := before[f.Path]
		switch {
		case !ok:
			added = append(added, f.Path)
		case digest != f.SHA256:
			changed = append(changed, f.Path)
		}
		delete(before, f.Path)
	}
	removed = make([]string, 0, len(before))
	for p := range before {
		removed = append(removed, p)
	}
	slices.Sort(changed)
	slices.Sort(added)
	slices.Sort(removed)
	return changed, added, removed
}

// indexFile answers a directory, and the site's root.
const indexFile = "index.html"

// ResolvePath is the one of a release's files, by name, that a path names:
// the file itself, a directory's index when the path ends in a slash, or
// name.html. It allocates nothing for a name it only looks up.
func ResolvePath[F any](files map[string]F, p string, dir bool) (F, bool) {
	name := strings.TrimPrefix(p, slash)
	if name == "" {
		name = indexFile
	}
	if f, ok := files[name]; ok {
		return f, true
	}
	if f, ok := files[name+slash+indexFile]; ok && dir {
		return f, true
	}
	f, ok := files[name+".html"]
	return f, ok
}

// MatchRedirect is the first rule p matches, and where it sends p.
func MatchRedirect(rules []Redirect, p string) (target string, status int, ok bool) {
	for _, rule := range rules {
		prefix, splat := strings.CutSuffix(rule.From, "/*")
		switch {
		case !splat && (rule.From == p || strings.TrimSuffix(rule.From, slash) == p):
			return rule.To, rule.Status, true
		case splat && (p == prefix || strings.HasPrefix(p, prefix+slash)):
			rest := strings.TrimPrefix(strings.TrimPrefix(p, prefix), slash)
			if strings.ContainsAny(rest, "\\\r\n\t") {
				continue // a browser reads a backslash in a target as a slash
			}
			return strings.ReplaceAll(rule.To, ":splat", rest), rule.Status, true
		}
	}
	return "", 0, false
}

// MissingRedirects is the rules of a that b does not hold.
func MissingRedirects(a, b []Redirect) []Redirect {
	out := []Redirect{}
	for _, r := range a {
		if !slices.Contains(b, r) {
			out = append(out, r)
		}
	}
	return out
}

// MissingHeaders is the rules of a that b has no rule equal to.
func MissingHeaders(a, b []HeaderRule) []HeaderRule {
	out := []HeaderRule{}
	for _, r := range a {
		if !slices.ContainsFunc(b, func(o HeaderRule) bool { return o.Path == r.Path && slices.Equal(o.Headers, r.Headers) }) {
			out = append(out, r)
		}
	}
	return out
}

// RuleChanges is how many redirect and header rules a file set declares, and
// the ones it adds to and takes from the release before it (#3172).
type RuleChanges struct {
	Redirects        int          `json:"redirects" example:"400"`
	RedirectsAdded   []Redirect   `json:"redirects_added"`
	RedirectsRemoved []Redirect   `json:"redirects_removed"`
	Headers          int          `json:"headers" example:"2"`
	HeadersAdded     []HeaderRule `json:"headers_added"`
	HeadersRemoved   []HeaderRule `json:"headers_removed"`
}

// RulesOf compares a file set's rules with those of the release before it,
// nil for none.
func RulesOf(redirects []Redirect, headers []HeaderRule, before *Release) RuleChanges {
	if before == nil {
		before = &Release{}
	}
	return RuleChanges{
		Redirects: len(redirects), Headers: len(headers),
		RedirectsAdded: MissingRedirects(redirects, before.Redirects), RedirectsRemoved: MissingRedirects(before.Redirects, redirects),
		HeadersAdded: MissingHeaders(headers, before.Headers), HeadersRemoved: MissingHeaders(before.Headers, headers),
	}
}

// MaxFind bounds the text a site's releases are narrowed by (#2895).
const MaxFind = 200

// ErrFindTooLong refuses a find text past MaxFind characters.
var ErrFindTooLong = fmt.Errorf("find: at most %d characters", MaxFind)

// ReleaseSearch is which releases of a site are asked for. Files searches the
// paths of files too, which is for people who manage the site.
type ReleaseSearch struct {
	Find, Environment string
	Files             bool
}

// FindReleases narrows rels, newest first as listed, to those Store.FindReleases
// matches for q.Find: a note, or with q.Files a path of a file the release
// wrote, holding it, ignoring case (#2895). An empty text keeps every release.
func FindReleases(ctx context.Context, store Store, siteID string, q ReleaseSearch, rels []Release) ([]Release, error) {
	text := strings.TrimSpace(q.Find)
	if text == "" {
		return rels, nil
	}
	if utf8.RuneCountInString(text) > MaxFind {
		return nil, ErrFindTooLong
	}
	if !q.Files {
		text = strings.ToLower(text)
		return slices.DeleteFunc(rels, func(rel Release) bool { return !strings.Contains(strings.ToLower(rel.Note), text) }), nil
	}
	numbers, err := store.FindReleases(ctx, siteID, text)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(rels, func(rel Release) bool { return !slices.Contains(numbers, rel.Number) }), nil
}

// The page a list of a site's releases answers (#3091): the newest first,
// DefaultReleaseLimit at a time unless the caller asks for more, never more
// than MaxReleaseLimit.
const (
	DefaultReleaseLimit = 20
	MaxReleaseLimit     = 200
)

// ErrReleasePage refuses a limit or an offset outside the range a release
// list pages by, naming the range.
var ErrReleasePage = fmt.Errorf("limit is 0 to %d (0 or none is %d) and offset is 0 or more", MaxReleaseLimit, DefaultReleaseLimit)

// ReleasePage is one page of a site's releases: where it starts, how many it
// holds at most, and how many releases there are in all.
type ReleasePage struct {
	Offset int
	Limit  int
	Total  int
}

// PageReleases is the page of rels, newest first as listed, that limit and
// offset name; a limit of 0 is DefaultReleaseLimit. A limit or offset out of
// range is ErrReleasePage. An offset past the end is an empty page, never
// nil.
func PageReleases(rels []Release, offset, limit int) ([]Release, ReleasePage, error) {
	if limit < 0 || limit > MaxReleaseLimit || offset < 0 {
		return nil, ReleasePage{}, ErrReleasePage
	}
	if limit == 0 {
		limit = DefaultReleaseLimit
	}
	page := ReleasePage{Offset: offset, Limit: limit, Total: len(rels)}
	if offset >= len(rels) {
		return []Release{}, page, nil
	}
	end := min(offset+limit, len(rels))
	return rels[offset:end], page, nil
}

// ServedBy is the environments of st serving release number now, in the
// site's order; empty, never nil, for none.
func ServedBy(st *Site, number int) []string {
	out := []string{}
	if st == nil {
		return out
	}
	for _, e := range st.Environments {
		if e.Release == number && number > 0 {
			out = append(out, e.Name)
		}
	}
	return out
}

// ParseReleasePage reads a release list's offset and limit as a query string
// gives them, "" for none; one that is not a number is out of range.
func ParseReleasePage(offset, limit string) (o, l int, err error) {
	if offset != "" {
		if o, err = strconv.Atoi(offset); err != nil {
			return 0, 0, ErrReleasePage
		}
	}
	if limit != "" {
		if l, err = strconv.Atoi(limit); err != nil {
			return 0, 0, ErrReleasePage
		}
	}
	_, _, err = PageReleases(nil, o, l)
	return o, l, err
}

// EveryMove asks Deployments for all of an environment's moves: a release
// counts as served however long ago that was.
const EveryMove = 1_000_000

// MatchingReleases is every release of the site, newest first, that
// q.Find keeps (see FindReleases) and, when q names an environment, that it has
// served: a move put it there or took it out.
func MatchingReleases(ctx context.Context, store Store, siteID string, q ReleaseSearch) ([]Release, error) {
	env := q.Environment
	rels, err := store.Releases(ctx, siteID)
	if err != nil {
		return nil, fmt.Errorf("listing releases: %w", err)
	}
	if rels, err = FindReleases(ctx, store, siteID, q, rels); err != nil || env == "" {
		return rels, err
	}
	moves, err := store.Deployments(ctx, siteID, env, EveryMove)
	if err != nil {
		return nil, fmt.Errorf("listing %s's moves: %w", env, err)
	}
	served := map[int]bool{}
	for _, d := range moves {
		served[d.To], served[d.From] = true, true
	}
	return slices.DeleteFunc(slices.Clone(rels), func(rel Release) bool { return !served[rel.Number] }), nil
}
