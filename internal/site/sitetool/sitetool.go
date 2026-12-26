// Package sitetool is the manage_site MCP tool (#2518): a site's record, its
// environments, publishing a release, promoting and rolling back, mapping
// hostnames and the migration crawl, over the one service.
package sitetool

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/bucketsource"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
	"github.com/txn2/mcp-data-platform/internal/runrefusal"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitebranch"
	"github.com/txn2/mcp-data-platform/internal/site/sitecapture"
	"github.com/txn2/mcp-data-platform/internal/site/sitecert"
	"github.com/txn2/mcp-data-platform/internal/site/sitecompare"
	"github.com/txn2/mcp-data-platform/internal/site/sitecrawl"
	"github.com/txn2/mcp-data-platform/internal/site/sitedns"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitepaths"
	"github.com/txn2/mcp-data-platform/internal/site/siterouting"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/siteteam"
	"github.com/txn2/mcp-data-platform/internal/site/sitetraffic"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/browsersession"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// ToolName is the tool's name.
const ToolName = "manage_site"

// The commands.
const (
	CmdCreate       = "create"
	CmdGet          = "get"
	CmdList         = "list"
	CmdUpdate       = "update"
	CmdDelete       = "delete"
	CmdEnvironment  = "set_environment"
	CmdPublish      = "publish"
	CmdPromote      = "promote"
	CmdRollback     = "rollback"
	CmdReleases     = "releases"
	CmdDeployments  = "deployments"
	CmdAddDomain    = "add_domain"
	CmdRemoveDomain = "remove_domain"
	CmdDomains      = "domains"
	CmdCrawl        = "crawl"
	CmdGrant        = "grant"
	CmdRevoke       = "revoke"
	CmdSetDomain    = "set_domain"
	// CmdRemoveEnvironment removes an environment between dev and prod
	// (#2630).
	CmdRemoveEnvironment = "remove_environment"
	// The commands of a branch (#2893); create starts one with branch_of.
	CmdBranchCheck   = "branch_check"
	CmdReleaseBranch = "release_branch"
	CmdCloseBranch   = "close_branch"
	// CmdBranchCopy copies the original's changes into a branch (#3083).
	CmdBranchCopy = "branch_copy"
)

// Commands is every command, in the order the schema lists them.
var Commands = []string{
	CmdCreate, CmdGet, CmdList, CmdUpdate, CmdDelete, CmdEnvironment, CmdPublish, CmdPromote, CmdRollback,
	CmdReleases, CmdDeployments, CmdAddDomain, CmdSetDomain, CmdRemoveDomain, CmdDomains, CmdCrawl, CmdGrant, CmdRevoke,
	CmdRemoveEnvironment, CmdImports, CmdBuildReport, CmdSymbolicate, CmdTypecheck, CmdCapture, CmdExport,
	CmdBranchCheck, CmdBranchCopy, CmdReleaseBranch, CmdCloseBranch, CmdCheckPaths, CmdCompare,
}

// File is one file handed to publish.
type File struct {
	Path string `json:"path"`
	// Content is a pointer so an entry with none can be told from an empty
	// file: a forgotten content must not blank a page.
	Content *string `json:"content,omitempty"`
	// Encoding is utf-8 (default) or base64.
	Encoding string `json:"encoding,omitempty"`
	// Delete removes the path from the base.
	Delete bool `json:"delete,omitempty"`
	// ContentRef names a managed resource whose bytes are the file, in place
	// of content (#3095).
	ContentRef string `json:"content_ref,omitempty"`
}

// Input is the tool's arguments.
type Input struct {
	Command string `json:"command"`
	// Filter narrows list to a project (#2990).
	linkfilter.Filter
	// Query, Limit and Offset narrow and page list (#2658).
	Query       string `json:"query,omitempty"`
	Limit       int    `json:"limit,omitempty"`
	Offset      int    `json:"offset,omitempty"`
	Site        string `json:"site,omitempty"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	OwnerEmail  string `json:"owner_email,omitempty"`
	// InternalView, Public and Main are pointers so false can be told from
	// unset.
	InternalView *bool `json:"internal_view,omitempty"`
	// SharedCacheSeconds is set_environment's, 0 to turn shared caching off (#2965).
	SharedCacheSeconds *int  `json:"shared_cache_seconds,omitempty"`
	Public             *bool `json:"public,omitempty"`
	// Access is who signs in at an environment's private addresses (#2878):
	// platform or application.
	Access string `json:"access,omitempty"`
	// Primary and Mode place a domain among its environment's domains
	// (#2687): the primary, and serve or redirect.
	Primary *bool  `json:"primary,omitempty"`
	Mode    string `json:"mode,omitempty"`
	Main    *bool  `json:"main,omitempty"`
	// MainEnvironment moves the main address on update; "" gives it to none.
	MainEnvironment *string  `json:"main_environment,omitempty"`
	Email           string   `json:"email,omitempty"`
	Persona         string   `json:"persona,omitempty"`
	Environments    []string `json:"environments,omitempty"`
	Level           string   `json:"level,omitempty"`
	Environment     string   `json:"environment,omitempty"`
	// KeepReleases is an environment's release limit: a whole number, a string
	// of digits, or "default" (#2602).
	KeepReleases json.RawMessage `json:"keep_releases,omitempty"`
	// Media, on update, is every resource folder the site serves; nil leaves
	// them, [] removes them all (#2591). On set_environment, the folders that
	// change behind the environment (#2956).
	Media   []site.FolderChange `json:"media,omitempty"`
	From    string              `json:"from,omitempty"`
	To      string              `json:"to,omitempty"`
	Release int                 `json:"release,omitempty"`
	// After places an environment in the site's order (#2617).
	After string `json:"after,omitempty"`
	// Base makes the files an overlay on that release.
	Base int `json:"base,omitempty"`
	// DryRun renders and compiles a publish and stores nothing (#2783).
	DryRun bool `json:"dry_run,omitempty"`
	// Verbose lists every redirect and header rule of a publish (#3172).
	Verbose bool `json:"verbose,omitempty"`
	// Stack is the stack trace symbolicate maps (#2784).
	Stack  string `json:"stack,omitempty"`
	Note   string `json:"note,omitempty"`
	Reason string `json:"reason,omitempty"`
	Files  []File `json:"files,omitempty"`
	// Archive is a zip or gzipped tar managed resource, by id or URI.
	Archive string `json:"archive,omitempty"`
	// FromBucket is the objects under a bucket prefix on an S3 connection the
	// caller may use (#2593).
	FromBucket *bucketsource.Source `json:"from_bucket,omitempty"`
	// Folder is a managed-resource folder, in the library Scope and ScopeID
	// name.
	Folder      string            `json:"folder,omitempty"`
	Scope       string            `json:"scope,omitempty"`
	ScopeID     string            `json:"scope_id,omitempty"`
	Hostname    string            `json:"hostname,omitempty"`
	Application string            `json:"application,omitempty"`
	URL         string            `json:"url,omitempty"`
	FormMap     map[string]string `json:"form_map,omitempty"`
	// Status, Message, BackAt, RedirectTo and KeepPath change what an
	// environment answers (#2631, #2632); BackAt is RFC 3339.
	Status     string `json:"status,omitempty"`
	Message    string `json:"message,omitempty"`
	BackAt     string `json:"back_at,omitempty"`
	RedirectTo string `json:"redirect_to,omitempty"`
	KeepPath   *bool  `json:"keep_path,omitempty"`
	// RenameTo renames the environment (#2630).
	RenameTo string `json:"rename_to,omitempty"`
	// WhoMayRelease is who promotes into the environment (#2938).
	WhoMayRelease string `json:"who_may_release,omitempty"`
	// Path, Size, Sizes (#3006), FullPage and Resource are capture's (#2949).
	Path     string                       `json:"path,omitempty"`
	Size     string                       `json:"size,omitempty"`
	Sizes    []string                     `json:"sizes,omitempty"`
	FullPage bool                         `json:"full_page,omitempty"`
	Resource *toolkit.ResourceDestination `json:"resource,omitempty"`
	// Pictures false returns a capture's accessibility check with no
	// picture (#3245).
	Pictures *bool `json:"pictures,omitempty"`
	// AllowWrites is capture's on dev: the page's writes to its own
	// application endpoints run as the caller (#3113), and those to an
	// endpoint at the platform's address as a visitor's (#3186).
	AllowWrites bool `json:"allow_writes,omitempty"`
	// BranchOf makes create start a branch of that site, from its prod, dev or
	// empty (#2893).
	BranchOf string `json:"branch_of,omitempty"`
	// CopyOf makes create start a separate site from a copy of that one (#3256).
	CopyOf string `json:"copy_of,omitempty"`
	// Paths, AllUnchanged and Replace are what branch_copy copies (#3083);
	// Paths is also the pages capture draws (#3245).
	Paths        PathList `json:"paths,omitempty"`
	AllUnchanged bool     `json:"all_unchanged,omitempty"`
	// PathsRef is check_paths' text resource of paths, one per line (#3150).
	PathsRef string `json:"paths_ref,omitempty"`
	// PathPattern and Change narrow compare's list (#3571).
	PathPattern string `json:"path_pattern,omitempty"`
	Change      string `json:"change,omitempty"`
	Replace     bool   `json:"replace,omitempty"`
	// Look is capture's color scheme, clip, picture format and steps (#3029).
	sitecapture.Look
	// Rendered and Filename are export's (#3093): the served pages (the
	// default) or the source, and the zip's name; Path is its folder.
	Rendered *bool  `json:"rendered,omitempty"`
	Filename string `json:"filename,omitempty"`
}

// Sources reads the files a publish names by reference.
type Sources interface {
	Archive(ctx context.Context, ref string) ([]sitesvc.InputFile, error)
	Folder(ctx context.Context, scope, scopeID, path string) ([]sitesvc.InputFile, error)
}

// BucketSources reads the files a publish names by a bucket prefix (#2593):
// CheckBucket refuses a source the caller cannot read, without listing it.
type BucketSources interface {
	CheckBucket(ctx context.Context, src bucketsource.Source) error
	Bucket(ctx context.Context, src bucketsource.Source) ([]sitesvc.InputFile, error)
}

// Crawler copies a site into a release's files.
type Crawler interface {
	Crawl(ctx context.Context, req sitecrawl.Request) (*sitecrawl.Result, error)
}

// TrafficReader reads the traffic a site's environments answered (#2647).
type TrafficReader interface {
	ByEnvironment(ctx context.Context, kind, subject, grain string, since time.Time) (map[string]sitetraffic.Counts, []string, error)
}

// Tool is the registered tool.
type Tool struct {
	Service   *sitesvc.Service
	Sources   Sources
	Crawler   Crawler
	PortalURL string
	// Traffic reads each site's traffic for get; nil reports none.
	Traffic TrafficReader
	// Routing reads each hostname's Site routing status (#2659); nil shows
	// none.
	Routing *siterouting.Lookup
	// Typechecks queues and reads releases' type checks (#2793); nil where
	// the deployment runs none.
	Typechecks TypecheckQueue
	// Captures draws pages (#2949), and Lander files their pictures; nil where
	// the deployment does neither.
	Captures *sitecapture.Service
	Lander   toolkit.ResourceLander
	// Teams makes, lists and removes grants to a project's team (#2910); nil
	// where the deployment has none.
	Teams *siteteam.Service
	// Branches starts, compares, releases and closes branches (#2893).
	Branches *sitebranch.Service
	// Exports files a release's zip (#3093); nil where the deployment has no
	// resource library.
	Exports *Exports
	// Certificates reads and checks the certificate each domain serves
	// (#3114); nil shows none.
	Certificates *sitecert.Service
	// Paths is check_paths' (#3150); nil refuses it.
	Paths *sitepaths.Checker
	// Compare is compare's (#3571).
	Compare *sitecompare.Service
}

const description = "Static sites served by the platform. AGENTS WORK IN dev, PEOPLE USE WHAT WAS PROMOTED: every publish, " +
	"patch and in-place edit lands in dev, where changes are made, and nothing people rely on is served from it. You change dev, a " +
	"person reviews it, and promote moves the exact release to an environment people use (stage, prod). Those environments " +
	"are read-only: they move only by promote and rollback, with approval where required, and publish, patch or an edit " +
	"aimed at one is refused. Never try to change prod directly. " +
	"PUBLISH MAKES A RELEASE, PROMOTE MOVES ONE: publish turns files into a new release in dev, the only way one is " +
	"made; promote sends no files, it moves the release the previous environment serves to the next " +
	"one unchanged, so what reaches prod is exactly what was checked in dev and stage; rollback returns an environment to a " +
	"release it served before. Say it to a person that way. " +
	"ENVIRONMENTS: a new site has dev and prod. dev is always first and prod always last; set_environment places a new " +
	"environment between them with after, naming the environment it follows (dev or one between; optional when there " +
	"is one place), and moves one later the same way. PROMOTION GOES ONE STEP: an environment takes a release only from the environment immediately before it, and " +
	"only the release that one serves; promote names the target (to), and from, when given, must be the one before it. " +
	"On a site that is a part of an application, each environment calls the application environment of its name for its " +
	"/endpoints/; get and set_environment put a warning on an environment the application lacks, whose endpoints answer 404 " +
	"until the application has it (#3023): give the site exactly the application's environments. " +
	"ADDRESSES: every environment answers at <site>--<env>.<pages domain>; the main address, <site>.<pages domain>, serves " +
	"one environment the owner chooses (prod on a new site) or none; add_domain adds a hostname to any environment but dev. " +
	"DNS: add_domain answers dns_instructions (the administrator's DNS text, filled in for the domain) and dns_prompt (for the DNS " +
	"provider's assistant); get, for a site's managers, answers both in domain_dns per domain not yet served: give them to the person as written. When absent, say an administrator has provided none; never invent a record. " +
	"No domain is needed: an environment works at its pages addresses for people who sign in. " +
	"ACCESS: every address on the pages domain asks for the platform's sign-in and opens only for administrators, the owner, " +
	"the people who manage the site and whoever the environment is shared with. ONLY AN ADDED DOMAIN CAN BE PUBLIC: add_domain " +
	"with public true, or set_domain with public true, opens that one domain to anyone (owner or administrator only; through " +
	"Approvals where the environment requires approval); a domain is added private otherwise, and set_domain public false makes " +
	"it private again. ONE HOSTNAME WINS: set_domain primary true marks an environment's canonical domain, and set_domain mode redirect on another " +
	"(www.example.com, or the bare example.com: either direction) answers it with a permanent redirect to the primary, path and query kept. It " +
	"takes effect at once, and promote and rollback leave it alone; removing a primary has its redirects serve the site. " +
	"grant shares: level view with email (a person) or persona (everyone holding it, read on every " +
	"request) and environments (the environments it opens; none is every one); level manage (internal people only, " +
	"site-wide) publishes, promotes, rolls back, adds domains and shares. grant with project (a project linked to the site, " +
	"in place of email or persona) gives its team access as the team stands on each request: view opens the environments " +
	"named to the whole team; manage manages the site through each Lead and Member the team names by address and opens " +
	"every environment to the rest of the team; revoke with project removes it, and unlinking the site removes it too. Inside a private environment the site reads " +
	"/_viewer for who signed in, and when the environment is a part of an application (add_part kind site, part_id " +
	"\"<site>/<environment>\") its /endpoints/<name> run as that person, so the site decides its own finer rules. " +
	"OPERATIONS: set_environment with status offline (message, back_at) answers 503 on every address of the environment, with " +
	"status redirect (redirect_to, keep_path) answers 302, and status online serves its release again; rename_to renames an " +
	"environment between dev and prod; remove_environment removes one with no domain, no main address, no application part and " +
	"no job running. AN AGENT STOPS AT dev: promote, rollback, and add_domain or set_domain with public true on any other " +
	"environment ask the person (their client shows the question) or file a request a person decides in the portal, and answer " +
	"APPROVAL_REQUIRED; give the person the dev address and stop. Promote and rollback go ahead at once where the environment's " +
	"who_may_release is anyone, which an administrator sets in the portal; a public domain always waits. CONTENT NEVER RELEASES, AN AUTOMATION NEVER RELEASES: " +
	"posts, products and numbers are files in a resource folder the site mounts (update with media; content true has the site's templates make a " +
	"page of each record), so saving one shows in seconds. " +
	"COPIES: create with copy_of (a site you manage) makes a separate, private site from what prod serves (or dev, with from); " +
	"not_copied lists what it lacks. " +
	"BRANCHES: a branch is a separate site that starts from another site's files, for a redesign that takes weeks while the original goes on " +
	"being published to. create with branch_of (the original, which you must manage) and from (prod, the default; dev; or empty) starts one, " +
	"owned by you, with none of the original's access, domains or application. branch_check lists what the original " +
	"changed since (releasing replaces those files with the branch's, so copy what must be kept into the branch first: branch_copy with paths, or all_unchanged, " +
	"puts the original's version into the branch's dev as one release and refuses a file the branch changed too unless replace is true) and the pages it serves " +
	"that the branch has no page or redirect for (add a _redirects line for each). release_branch makes the branch's release a release of the " +
	"original in the original's dev, and nothing else: prod changes when a person promotes it. A released or closed branch is read-only. " +
	"A branch cannot be branched. " +
	"COMMANDS: publish writes a new release into dev (from files, each with content or content_ref, a resource's bytes; an archive managed resource, a resource folder, or from_bucket, a prefix of a bucket on an S3 connection; a " +
	"_redirects file becomes its redirect map, a _headers file the policies each path is served with (Content-Security-Policy and its -Report-Only, " +
	"Permissions-Policy, Cross-Origin-Opener/Embedder/Resource-Policy, X-Frame-Options, Referrer-Policy; a release " +
	"declaring no framing rule is served with frame-ancestors 'self'), a 404.html its not-found page). To change a site, edit dev in place; do not resend it, " +
	"and do not download it unless the person asks: " +
	"manage_asset reads and edits dev's files in place with mcp:site:<site>/dev/<path> (outline, locate, get_content, stats, " +
	"diff, and patch, whose version is the release number), and mcp:site:<site>/dev names the whole tree; publish with base " +
	"overlays the release dev serves now. A site with a _layouts folder is rendered at publish (Liquid layouts, includes, " +
	"_data records, front matter); manage_asset rendered=true reads what it renders. promote serves the release of the environment before the target, rollback returns one to a release it served before; " +
	"neither copies a file. set_environment creates, places or changes an environment (after, internal_view, shared_cache_seconds, who_may_release, " +
	"keep_releases, main true to give it the main address); update with media mounts resource folders at URL prefixes (images and " +
	"files outside releases, public at a public domain); RELEASES ARE KEPT PER ENVIRONMENT: each keeps its last keep_releases " +
	"releases (the deployment's default, 50 unless an administrator changed it), and a daily sweep removes the rest, so a rollback " +
	"reaches only a kept release; update with main_environment moves the main address (\"\" for none). An " +
	"environment that requires approval is reached only by promote: an administrator's promote is its own approval, " +
	"anyone else's files a request in manage_approval and goes through when they promote again after it is approved. crawl " +
	"copies an existing site into dev. releases pages newest first (limit, default 20; offset) with total and served_by. export files " +
	"a zip of a release (environment or release; rendered false for the source, which publish archive takes back) in your library " +
	"and answers a download_link. \"default\" is the old name of dev and is read as dev for one release. BUILDING A SITE: " +
	"fetch mcp:knowledge_page:platform-building-a-website first; the reference is mcp:knowledge_page:platform-pages-and-sites. " +
	"Before asking a person to promote to a public domain, go through mcp:knowledge_page:platform-site-launch-checklist. " +
	"TYPE CHECKS: a site whose _build.json sets \"typecheck\": {\"tsconfig\": \"tsconfig.json\"} has each release type-checked " +
	"with TypeScript after it publishes, a check and never a gate; build_report shows the release's result (each error's file, " +
	"line, column, code and message), and typecheck runs it again. LOOK AT YOUR WORK: capture draws a page of an environment (path, size " +
	"phone, tablet or desktop, or sizes for several at once, full_page) as you see it and returns the picture, the files that did not load and whether the page is wider than the " +
	"screen; check phone and desktop before giving the person the dev address. check_paths: what each path gets (page, redirect, not found), unfetched. " +
	"compare: which pages two releases or environments (from, to) serve differently, with the first differing lines, and which differ in whitespace alone; " +
	"run it after changing a layout or an include. An environment that signs people " +
	"in through its application is drawn as the account the person confirmed there; a refusal gives the address to send them to. color_scheme, clip, " +
	"output_width and steps draw it dark, cropped, sized, or after a click."

// nextGuide is where a new site's builder is sent before the first publish
// (#2954).
const nextGuide = "Before you publish, fetch mcp:knowledge_page:platform-building-a-website: " +
	"which kind of site to build, what is a file and what is an endpoint, and where content goes."

// created is a new site and what to read before filling it.
type created struct {
	*site.Site
	Next string `json:"next"`
}

const (
	keyType   = "type"
	keyDesc   = "description"
	keyEnum   = "enum"
	keyReq    = "required"
	keyProps  = "properties"
	keyItems  = "items"
	typString = "string"
	typObject = "object"
	typArray  = "array"
	typBool   = "boolean"
	keySite   = "site"
	// keyRemoved names what a remove command took away.
	keyRemoved = "removed"
	keyFolder  = "folder"
	keyPrefix  = "prefix"
	keyScope   = "scope"
)

func schema() map[string]any {
	str := func(desc string) map[string]any { return map[string]any{keyType: typString, keyDesc: desc} }
	num := func(desc string) map[string]any { return map[string]any{keyType: "integer", keyDesc: desc} }
	out := map[string]any{
		keyType: typObject, keyReq: []string{"command"},
		keyProps: map[string]any{
			"command":     map[string]any{keyType: typString, keyEnum: Commands, keyDesc: "The operation."},
			keySite:       str("The site, by name or id (every command but create, list and domains). You read the sites and environments you can open; of any other site, get names its owner, to ask."),
			"name":        str("create: the site's name, a lowercase slug."),
			"branch_of":   str("create: start the new site as a branch of this site, by name or id. You must manage it."),
			"copy_of":     str("create: start the new site as a separate copy of this site, by name or id. You must manage it and be able to read every folder it serves."),
			keyDesc:       str("create, update: what the site is."),
			"owner_email": str("update: move the site to another owner."),
			"query":       str("list: the sites a part of whose name, description, owner or domain hostname this is, any case; without it, every one you can open."),
			"limit":       num("list: how many sites to return, at most 200; every match without it. releases: how many releases, 0 to 200, 20 without it. compare: how many paths, 1 to 200, 25 without it."),
			"offset":      num("list, releases: how many to skip, newest release first. compare: the next_offset of the answer before."),
			"paths": map[string]any{
				keyType: []string{typArray, typString}, keyItems: map[string]any{keyType: typString},
				keyDesc: "A list of paths; a string holding a JSON list is read as that list. branch_copy: the files branch_check lists to copy from the original into the branch's dev. check_paths: the paths to check (up to 5,000; a URL counts as its path). " +
					fmt.Sprintf("capture, in place of path: the pages to draw in one call, at most %d ([\"/\", \"/guides/\", \"/search/\"]), each at every size asked for; each page counts against your captures a minute.", sitecapture.MaxPaths),
			},
			"paths_ref": str("check_paths: a text resource (mcp:resource:<id>) of the paths to check, one per line, in place of paths."),
			"all_unchanged": map[string]any{
				keyType: typBool,
				keyDesc: "branch_copy: copy every file branch_check lists that the branch did not change, in place of paths.",
			},
			"replace": map[string]any{
				keyType: typBool,
				keyDesc: "branch_copy: replace a file the branch changed too with the original's.",
			},
			"media": map[string]any{
				keyType: typArray,
				keyDesc: "set_environment: the folders this environment serves in place of the site's, each {prefix, scope, scope_id, folder, content} " +
					"for a prefix the site already serves; a prefix alone goes back to the site's, and a prefix left out is left " +
					"alone. Promote and rollback never change them. Outside dev an agent's change waits on a person. update: EVERY managed-resource folder the site serves as media, replacing the list ([] removes them all). Each is " +
					"{prefix, scope, scope_id, folder}: prefix the URL path it answers at (\"/media/\"), scope user, persona, project or global " +
					"(scope_id the person's subject, the persona or the project's id), folder the folder in that library. A file under a mount is served on every " +
					"environment after the release's own files, so a release file at the same path wins, and it is PUBLIC on a public " +
					"environment: mounting publishes the folder, to people who may not be able to open it in Resources; the answer's folders_open_to says who opens it on each environment. You must manage the site and be able to read the folder, or, for a folder that holds " +
					"no file yet, be able to write to it: its files are then served from the moment they are filed. Media sits outside " +
					"releases (publish, promote and rollback leave it alone, and it counts toward no release limit), a file replaced with " +
					"manage_resource replace_content shows at once, HTML, SVG, JavaScript and XML in a mount are sent as downloads, and a file in " +
					"a mounted folder cannot be deleted unless forced.",
				keyItems: map[string]any{keyType: typObject, keyReq: []string{keyPrefix}, keyProps: map[string]any{
					keyPrefix: str("The URL path, \"/media/\"."), keyScope: str(site.Libraries + "."),
					"scope_id": str("The persona's name, the project's id or the person's subject; none for global."), keyFolder: str("The folder in the library."),
					"content": map[string]any{keyType: typBool, keyDesc: "true makes the folder's records pages. Each folder directly under it is a collection, read as " +
						"site.data.<name>; saving, moving or deleting a record changes the site's pages with no release. Anyone who can write to the folder can then publish to the site. " +
						"set_environment: for this environment alone; left out it stays as it is, and {prefix, content} changes it for the folder served now."},
				}},
			},
			"shared_cache_seconds": num("set_environment: how many seconds " +
				"(0 to 60) a CDN or proxy may hold the files its public domains answer; 0, the default, is not at all. A promote, a content edit, or " +
				"making a domain private then takes that long to show."),
			"internal_view": map[string]any{keyType: typBool, keyDesc: "set_environment: open this private environment to everyone signed in whose persona is not external."},
			"access": map[string]any{
				keyType: typString, "enum": []string{site.AccessPlatform, site.AccessApplication},
				keyDesc: "set_environment: who signs in at the environment's private addresses (#2878). platform (the default) is the platform's " +
					"own sign-in; application opens it to everyone the identity provider of the application environment of its name signs in, " +
					"with no platform account (manage_application set_identity_provider first). Opening it waits on a person in Approvals " +
					"where the environment requires approval, and for an agent outside dev (APPROVAL_REQUIRED).",
			},
			"public":           map[string]any{keyType: typBool, keyDesc: "add_domain, set_domain: true opens this one domain to anyone (owner or administrator only; through Approvals where the environment requires approval), false makes it private. A domain is added private unless this is true. Every address on the pages domain is always private, so set_environment refuses public."},
			"after":            str("set_environment: put the environment immediately after this one (dev, or one between dev and prod; never after prod). With a new environment, or to move one. add_domain creating an environment: the same."),
			"main":             map[string]any{keyType: typBool, keyDesc: "set_environment: true gives this environment the main address, <site>.<pages domain> (owner or administrator)."},
			"main_environment": str("update: the environment the main address serves; \"\" gives it to none, and it answers not found (owner or administrator)."),
			"email":            str("grant, revoke: the person, by the email they sign in with."),
			"persona":          str("grant, revoke: a persona in place of email; everyone holding it, read on every request. Always level view."),
			"environments":     map[string]any{keyType: typArray, keyItems: map[string]any{keyType: typString}, keyDesc: "grant with level view: the private environments it opens; none is every private environment."},
			"level":            map[string]any{keyType: typString, keyEnum: []string{site.LevelManage, site.LevelView}, keyDesc: "grant: manage publishes, promotes, rolls back, adds domains and shares (internal people only, site-wide); view opens the private environments it names and reads their current files, and changes nothing."},
			"environment":      str("publish: always dev (it may be left out); any other environment is refused, and moves by promote. rollback, set_environment, deployments: the environment. add_domain: the environment the hostname serves, created private when it does not exist; never dev. export: the environment whose release is exported. check_paths: the environment checked (dev when left out)."),
			releasepolicy.Key:  map[string]any{keyType: typString, keyEnum: releasepolicy.Choices(), keyDesc: "set_environment: " + releasepolicy.Description},
			"keep_releases": map[string]any{keyType: []string{"integer", typString}, keyDesc: "set_environment, or add_domain creating an environment: " +
				"how many releases it keeps, the last N distinct releases it pointed at (0 keeps every one), or \"default\" for the deployment's default. " +
				"A daily sweep removes every release no environment keeps (one an application release pins or a pending approval names stays), " +
				"and the files only those releases held: a removed release cannot be rolled back to. Only the owner or an administrator changes it."},
			"from":       str("create with branch_of or copy_of: whose files the new site starts with, prod (the default) or dev, and for a branch empty. promote: the environment whose release moves; it must be the one immediately before to, which is used when from is left out. compare: the earlier side, a release number (\"12\") or an environment (\"prod\"), of a branch \"<branch>/dev\"; the release to was made from when left out."),
			"to":         str("promote: the environment that moves. compare: the later side, named as from is; dev when left out."),
			fieldRelease: num("promote: the release you looked at, which must be the one the environment before to serves; when that one serves another by now, nothing is promoted and the answer names both. Without it, what is served now is promoted. rollback: the release to return to (default the one before). release_branch: the branch's release to release (default the one its dev serves). imports, build_report, symbolicate, typecheck: the release to read or check (default the one environment serves, dev unless named). export: the release, in place of environment."),
			"dry_run":    map[string]any{keyType: typBool, keyDesc: "publish: render and compile, report the output paths it would add, change or remove and each compiled entry's sizes (builds), and store nothing."},
			"verbose": map[string]any{keyType: typBool, keyDesc: "publish: list every redirect and header rule of the release. Without it the answer has how many there are " +
				"(redirects, headers) and the ones added and removed since the release before."},
			"stack":  str("symbolicate: a stack trace from the site's minified JavaScript, as the browser printed it; each file:line:column is mapped to the original source through the release's source maps."),
			"base":   num("publish: overlay this release instead of replacing the file set. It must be the release dev serves now, so read it first; files you do not send carry over."),
			"note":   str("publish, release_branch: what the release is for."),
			"reason": str("promote, add_domain and set_domain making a domain public: why, for the approver."),
			"files": map[string]any{
				keyType: typArray, keyDesc: "publish: the files, up to the inline size a tool call carries. create with copy_of: files put in place of the copied ones or added to them.",
				keyItems: map[string]any{keyType: typObject, keyReq: []string{"path"}, keyProps: map[string]any{
					"path": str("The file's path in the site."), "content": str("Its content. Required unless delete or content_ref is given."),
					"content_ref": str("In place of content: a managed resource whose bytes are the file, mcp:resource:<id> or its mcp:// uri, read as you, under the per-file limit. Publishes it to dev, served to everyone who can open dev."),
					"encoding":    map[string]any{keyType: typString, keyEnum: []string{"utf-8", "base64"}, keyDesc: "How content is written (default utf-8)."},
					"delete":      map[string]any{keyType: typBool, keyDesc: "publish with base: remove this path from the release. create with copy_of: leave this path out of the copy."},
				}},
			},
			"archive": str("publish: a zip or gzipped tar managed resource, by id or mcp:// URI."),
			keyFolder: str("publish: a managed-resource folder path."),
			"from_bucket": map[string]any{
				keyType: typObject, keyReq: []string{"connection", "bucket"},
				keyDesc: "publish: the objects under a prefix of a bucket that lives outside the platform, such as a partner's delivery " +
					"bucket, on an S3 connection, each at its path under the prefix, so a " +
					"source tree of thousands of files arrives without a tool call carrying it. It is read as you: your persona must " +
					"hold s3_list and s3_object and the connection, and the bucket must be inside its bucket_prefix; the release " +
					"limits apply and are checked before an object is read.",
				keyProps: map[string]any{
					"connection": str("The S3 connection, by name; always named."),
					"bucket":     str("The bucket."),
					keyPrefix:    str("The folder in the bucket, \"exports/site/\"; empty for the whole bucket."),
				},
			},
			keyScope:   str("publish with folder, export: the library's scope (user, persona, project, global; default user)."),
			"scope_id": str("publish with folder, export: the persona name, project id or user subject."),
			"hostname": str("add_domain, set_domain, remove_domain: the hostname. domains: check the certificate this domain serves again and answer it (at most once a minute; each domain's certificate state is in the list either way)."),
			"primary": map[string]any{keyType: typBool, keyDesc: "add_domain, set_domain: true makes this domain its environment's primary, the canonical hostname " +
				"the environment's redirect domains send visitors to; the previous primary stops being primary and keeps serving. A primary always serves."},
			"mode": map[string]any{keyType: typString, "enum": []string{"serve", "redirect"}, keyDesc: "add_domain, set_domain: serve (the default) serves the release " +
				"here; redirect answers every request with a permanent redirect (301, 308 for a method other than GET and HEAD) to the environment's primary, " +
				"path and query kept, and serves nothing. It needs a primary on the environment."},
			"application": str("add_domain: the application whose endpoints and pages the hostname serves, in place of site and environment."),
			"url":         str("crawl: the site to copy."),
			"status": map[string]any{
				keyType: typString, keyEnum: []string{site.StatusOnline, site.StatusOffline, site.StatusRedirect},
				keyDesc: "set_environment: what every address of the environment answers. offline answers 503 with message (and back_at, " +
					"what visitors are told), redirect answers 302 to redirect_to, online serves its release again. Never dev. The " +
					"release pointer is untouched, so promote and rollback keep working meanwhile. Anyone who manages the site sets it at " +
					"once; a redirect on an environment that requires approval, set by someone who is not an administrator, waits in Approvals.",
			},
			"message":     str("set_environment with status offline: what the offline page says, plain text, at most 1,000 characters."),
			"back_at":     str("set_environment with status offline: when visitors are told to expect it back, RFC 3339 (2026-11-14T14:00:00Z). Only what they are told: it stays offline until set online."),
			"redirect_to": str("set_environment with status redirect: an https:// address on another site; never this platform's own hosts."),
			"keep_path":   map[string]any{keyType: typBool, keyDesc: "set_environment with status redirect: append the request's path and query to redirect_to."},
			"rename_to":   str("set_environment: rename an environment between dev and prod, alone. Every reference moves; its old <site>--<env> address stops answering and mcp:site:<site>/<old> references stop resolving."),
			"form_map": map[string]any{
				keyType: typObject, "additionalProperties": map[string]any{keyType: typString},
				keyDesc: "crawl: for a page path, the platform form endpoint that replaces its forms.",
			},
		},
	}
	if props, ok := out[keyProps].(map[string]any); ok {
		captureSchema(props)
		compareSchema(props)
		exportSchema(props)
		maps.Copy(props, linkfilter.Properties("update", "sites (list)"))
		// grant and revoke read project as a project's team (#2910).
		if p, ok := props["project"].(map[string]any); ok {
			if desc, ok := p[keyDesc].(string); ok {
				p[keyDesc] = desc + " grant, revoke: the project whose team is given access, in place of email or persona; " +
					"the project must link the site and you must see it."
			}
		}
	}
	return out
}

// ops is the environment operations over the tool's service.
func (t *Tool) ops() siteenv.Ops { return siteenv.New(t.Service) }

// Register adds manage_site to the server.
func (t *Tool) Register(server *mcp.Server) {
	if t == nil || t.Service == nil || server == nil {
		return
	}
	toolkit.AddTool(server, &mcp.Tool{
		Name: ToolName, Title: "Manage Sites", Description: description, InputSchema: schema(),
		Annotations: toolkit.WriteAnnotations(true),
	}, func(ctx context.Context, req *mcp.CallToolRequest, in Input) (*mcp.CallToolResult, any, error) {
		return t.HandleRequest(ctx, req, in)
	})
}

func actorOf(ctx context.Context) sitesvc.Actor {
	pc := middleware.GetPlatformContext(ctx)
	if pc == nil {
		return sitesvc.Actor{}
	}
	verified, stated := pc.UserClaims[browsersession.ClaimEmailVerified].(bool)
	// Every manage_site call is an agent acting for the person (#2643).
	return sitesvc.Actor{Email: pc.UserEmail, Admin: pc.IsAdmin, Persona: pc.PersonaName, EmailUnverified: stated && !verified, Agent: true}
}

func insideRun(ctx context.Context) bool {
	pc := middleware.GetPlatformContext(ctx)
	return pc != nil && pc.Source == middleware.SourceScript
}

// Handle runs one command with no request to ask the person through: a move
// that waits on them is filed in Approvals.
func (t *Tool) Handle(ctx context.Context, in Input) (*mcp.CallToolResult, any, error) {
	return t.HandleRequest(ctx, nil, in)
}

// HandleRequest runs one command. A move of an environment people use waits
// on the person (#2643): their client asks them, or the request is filed.
func (t *Tool) HandleRequest(ctx context.Context, req *mcp.CallToolRequest, in Input) (*mcp.CallToolResult, any, error) {
	if !t.Service.Config.IsEnabled() {
		return errorResult("sites are turned off on this deployment (sites.enabled is false)")
	}
	if why := runrefusal.Command(ToolName, in.Command); why != "" && insideRun(ctx) {
		return errorResult(why)
	}
	h, ok := t.handlers()[in.Command]
	if !ok {
		return errorResult(fmt.Sprintf("unknown command %q", in.Command))
	}
	aliased := canonicalize(&in)
	actor := actorOf(ctx)
	result := func(v any) *mcp.CallToolResult {
		shot, pictured := v.(captured)
		named, _ := v.(auditNamed)
		if aliased {
			v = withNote(v)
		}
		if pictured {
			return captureResult(shot, v)
		}
		if many, ok := v.(*sitecapture.Many); ok {
			return manyResult(many)
		}
		res, _, _ := jsonResult(v)
		return withFacts(res, named)
	}
	return t.decisionFlow(actor, result).Run(ctx, req, func(decided string) (any, error) {
		a := actor
		a.Decided = decided
		return h(ctx, a, in)
	}), nil, nil
}

type handler func(ctx context.Context, actor sitesvc.Actor, in Input) (any, error)

// canonicalize reads the old name of dev wherever an environment is named,
// and reports whether it did.
func canonicalize(in *Input) bool {
	aliased := false
	for _, p := range []*string{&in.Environment, &in.From, &in.To, in.MainEnvironment} {
		if p == nil {
			continue
		}
		var a bool
		*p, a = site.CanonicalEnvironment(*p)
		aliased = aliased || a
	}
	for i := range in.Environments {
		var a bool
		in.Environments[i], a = site.CanonicalEnvironment(in.Environments[i])
		aliased = aliased || a
	}
	return aliased
}

// withNote is a result with the alias note beside it.
func withNote(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		return v
	}
	out := map[string]any{}
	if json.Unmarshal(raw, &out) != nil {
		return map[string]any{"result": v, "note": site.AliasNote}
	}
	out["note"] = site.AliasNote
	return out
}

func (t *Tool) handlers() map[string]handler {
	s := t.Service
	return map[string]handler{
		CmdCapture:       t.capture,
		CmdExport:        t.export,
		CmdBranchCheck:   t.branchCheck,
		CmdBranchCopy:    t.branchCopy,
		CmdReleaseBranch: t.releaseBranch,
		CmdCloseBranch:   t.closeBranch,
		CmdCheckPaths:    t.checkPaths,
		CmdCompare:       t.compare,
		CmdCreate: func(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
			if in.BranchOf != "" || in.CopyOf != "" || len(in.Files) > 0 {
				return t.createFrom(ctx, a, in)
			}
			made, err := s.Create(ctx, a, in.Name, in.Description)
			if err != nil {
				return nil, err
			}
			return created{Site: made, Next: nextGuide}, nil
		},
		CmdGet:    t.get,
		CmdList:   t.list,
		CmdUpdate: t.update,
		CmdDelete: func(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
			return map[string]any{"deleted": in.Site}, s.Delete(ctx, a, in.Site)
		},
		CmdEnvironment: t.setEnvironment,
		CmdPublish:     t.publish,
		CmdImports:     t.imports,
		CmdBuildReport: t.buildReport,
		CmdTypecheck:   t.typecheck,
		CmdSymbolicate: t.symbolicate,
		CmdPromote: func(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
			return t.ops().Promote(ctx, a, sitesvc.PromoteRequest{Site: in.Site, From: in.From, To: in.To, Release: in.Release, Reason: in.Reason})
		},
		CmdRollback: func(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
			return t.ops().Rollback(ctx, a, in.Site, in.Environment, in.Release)
		},
		CmdReleases:    t.releases,
		CmdDeployments: t.deployments,
		CmdAddDomain: func(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
			keep, err := site.ParseKeep(in.KeepReleases)
			if err != nil {
				return nil, &sitesvc.RefusedError{Msg: err.Error()}
			}
			res, err := t.ops().AddDomainWithRole(ctx, a, sitesvc.DomainRequest{
				Hostname: in.Hostname, Site: in.Site, Environment: in.Environment, Application: in.Application, Reason: in.Reason,
				Public: in.Public != nil && *in.Public, Keep: keep.Keep,
				Place: placeOf(in),
			}, siteenv.DomainRole{Primary: in.Primary, Mode: in.Mode})
			if err == nil && res != nil && res.DomainResult != nil && res.Domain != nil {
				// A domain just added is pending until the routing script
				// answers for it (#2659).
				res.Routing = t.Routing.Of(ctx, a.Admin, []string{res.Hostname})[res.Hostname]
			}
			return res, err
		},
		CmdSetDomain: t.setDomain,
		CmdRemoveDomain: func(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
			return map[string]any{keyRemoved: in.Hostname}, t.ops().RemoveDomain(ctx, a, in.Hostname)
		},
		CmdDomains: t.domains,
		CmdCrawl:   t.crawl,
		CmdGrant:   t.grant,
		CmdRevoke: func(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
			if in.Project != "" {
				return t.teamRevoke(ctx, a, in)
			}
			return map[string]any{"revoked": cmp.Or(in.Email, in.Persona)}, s.Revoke(ctx, a, in.Site, in.Email, in.Persona)
		},
		CmdRemoveEnvironment: func(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
			st, err := t.ops().RemoveEnvironment(ctx, a, in.Site, in.Environment)
			if err != nil {
				return nil, err
			}
			return map[string]any{keyRemoved: in.Environment, keySite: st}, nil
		},
	}
}

// update changes a site and its attributes (#3157), which are checked before
// anything is changed. A call naming only one changes only that.
func (t *Tool) update(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
	if !in.SetsAttributes() {
		st, err := t.updateRecord(ctx, a, in)
		if err != nil || in.Media == nil {
			return st, err
		}
		return mounted{Site: st, FoldersOpenTo: st.FoldersOpen()}, nil
	}
	st, err := t.Service.Find(ctx, in.Site)
	if err != nil {
		return nil, err
	}
	if err := t.Service.MayEdit(ctx, a, st); err != nil {
		return nil, err
	}
	write, err := in.PlanAttributes(ctx, linkfilter.KindSite, st.Name)
	if err != nil {
		return nil, err
	}
	if st, err = t.updateRecord(ctx, a, in); err != nil {
		return nil, err
	}
	if err := write(ctx); err != nil {
		return nil, err
	}
	out := updated{Site: st, Attributes: linkfilter.HeldBy(ctx, linkfilter.KindSite, st.Name)}
	if in.Media != nil {
		out.FoldersOpenTo = st.FoldersOpen()
	}
	return out, nil
}

// updated is a site an update set attributes on, as the caller now sees them.
type updated struct {
	*site.Site
	Attributes    linkfilter.Held `json:"attributes"`
	FoldersOpenTo []site.Opens    `json:"folders_open_to,omitempty"`
}

// mounted is a site whose folders were set, and who opens their files on each
// environment now (#3567).
type mounted struct {
	*site.Site
	FoldersOpenTo []site.Opens `json:"folders_open_to"`
}

// environmentFolders is a set_environment answer that changed the folders the
// environment serves, and who opens their files there.
type environmentFolders struct {
	*sitesvc.EnvironmentResult
	FoldersOpenTo site.Opens `json:"folders_open_to"`
}

// updateRecord is update without the attributes: the main address, then the
// rest.
func (t *Tool) updateRecord(ctx context.Context, a sitesvc.Actor, in Input) (*site.Site, error) {
	if in.MainEnvironment != nil {
		st, err := t.Service.SetMainEnvironment(ctx, a, in.Site, *in.MainEnvironment)
		if err != nil || in.Description == "" && in.OwnerEmail == "" && in.Media == nil {
			return st, err
		}
	}
	u := sitesvc.UpdateRequest{Description: optional(in.Description), Owner: optional(in.OwnerEmail)}
	if in.Media != nil {
		mounts := make([]site.Mount, 0, len(in.Media))
		for _, m := range in.Media {
			mounts = append(mounts, m.Mount())
		}
		u.Media = &mounts
	}
	return t.ops().Update(ctx, a, in.Site, u)
}

// setEnvironment creates or changes an environment and, with main true, gives
// it the main address. rename_to renames it (#2630), alone; status changes
// what it answers (#2631, #2632), after any setting given with it.
func (t *Tool) setEnvironment(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
	out, err := t.changeEnvironment(ctx, a, in)
	res, ok := out.(*sitesvc.EnvironmentResult)
	if err != nil || !ok || res == nil {
		return out, err
	}
	t.ops().MarkUnmatched(ctx, res.Site)
	if name, _ := site.CanonicalEnvironment(in.Environment); len(in.Media) > 0 && res.Site != nil {
		if env := res.Site.Environment(name); env != nil {
			return environmentFolders{EnvironmentResult: res, FoldersOpenTo: env.FoldersOpen()}, nil
		}
	}
	return res, nil
}

// changeEnvironment is set_environment's change, its result not yet warned on.
func (t *Tool) changeEnvironment(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
	if in.RenameTo != "" {
		return t.renameEnvironment(ctx, a, in)
	}
	if in.Status != "" && !settingsGiven(in) {
		return t.setStatus(ctx, a, in)
	}
	return t.changeSettings(ctx, a, in)
}

// renameEnvironment is a set_environment call that gives rename_to, which
// renames the environment and changes nothing else.
func (t *Tool) renameEnvironment(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
	if settingsGiven(in) || in.Status != "" {
		return nil, &sitesvc.RefusedError{Msg: "rename_to renames the environment and nothing else: change its settings or status in another call"}
	}
	st, err := t.ops().RenameEnvironment(ctx, a, in.Site, in.Environment, in.RenameTo)
	if err != nil {
		return nil, err
	}
	return &sitesvc.EnvironmentResult{Site: st, Status: sitesvc.StatusDone}, nil
}

// changeSettings is a set_environment call that changes settings: then the
// status, when one is given, or the main address, when main is true.
func (t *Tool) changeSettings(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
	keep, err := site.ParseKeep(in.KeepReleases)
	if err != nil {
		return nil, &sitesvc.RefusedError{Msg: err.Error()}
	}
	res, err := t.ops().SetEnvironment(ctx, a, in.Site, in.Environment, sitesvc.EnvironmentChange{
		Public: in.Public, InternalView: in.InternalView, SharedCacheSeconds: in.SharedCacheSeconds, Folders: in.Media, Reason: in.Reason, Access: optional(in.Access),
		WhoMayRelease: optional(in.WhoMayRelease), Keep: keep.Keep, KeepDefault: keep.Default, Place: placeOf(in),
	})
	if err == nil && in.Status != "" {
		return t.setStatus(ctx, a, in)
	}
	if err != nil || in.Main == nil || !*in.Main {
		return res, err
	}
	if res.Site, err = t.Service.SetMainEnvironment(ctx, a, in.Site, in.Environment); err != nil {
		return nil, err
	}
	return res, nil
}

// settingsGiven reports whether a set_environment call changes a setting, not
// only the status.
func settingsGiven(in Input) bool {
	return in.Public != nil || in.InternalView != nil || in.SharedCacheSeconds != nil || len(in.Media) > 0 || in.WhoMayRelease != "" ||
		len(in.KeepReleases) > 0 || in.After != "" || in.Main != nil || in.Access != ""
}

// optional is v as a setting, nil when unset.
func optional(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

// setStatus takes the environment offline, redirects it, or brings it online.
func (t *Tool) setStatus(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
	c := siteenv.StatusChange{Status: in.Status, Message: in.Message, RedirectTo: in.RedirectTo, KeepPath: in.KeepPath != nil && *in.KeepPath, Reason: in.Reason}
	if in.BackAt != "" {
		at, err := time.Parse(time.RFC3339, in.BackAt)
		if err != nil {
			return nil, &sitesvc.RefusedError{Msg: "back_at: a time in RFC 3339 form, as 2026-11-14T14:00:00Z"}
		}
		c.BackAt = &at
	}
	return t.ops().SetStatus(ctx, a, in.Site, in.Environment, c)
}

// placeOf is the place a call names, nil for none.
func placeOf(in Input) *site.Place {
	if in.After == "" {
		return nil
	}
	return &site.Place{After: in.After}
}

// askTheOwner goes with the name and the owner of a site to someone who can
// open nothing of it.
const askTheOwner = "You can open none of this site's environments. Ask its owner to share the site with you."

// seen is a site as the caller may know it.
func (t *Tool) seen(ctx context.Context, actor sitesvc.Actor, ref string) (*sitesvc.Seen, error) {
	st, err := t.Service.Find(ctx, ref)
	if err != nil {
		return nil, err
	}
	return t.Service.See(ctx, actor, st)
}

// get is a site with where each environment answers, its domains with each
// one's access, and, for someone who manages it, who has access and its
// branches. Someone who does not manage it reads of the environments they can
// open, and of a site they can open nothing of its name and its owner.
func (t *Tool) get(ctx context.Context, actor sitesvc.Actor, in Input) (any, error) {
	st, err := t.Service.Find(ctx, in.Site)
	if errors.Is(err, site.ErrNotFound) {
		return nil, &sitesvc.RefusedError{Err: err, Msg: fmt.Sprintf("no such site: %q", in.Site)}
	}
	if err != nil {
		return nil, err
	}
	seen, err := t.Service.See(ctx, actor, st)
	if errors.Is(err, site.ErrNotFound) {
		return map[string]any{keySite: map[string]string{"name": st.Name, "owner_email": st.OwnerEmail}, fieldMessage: askTheOwner}, nil
	}
	if err != nil {
		return nil, err
	}
	return t.describe(ctx, actor, seen)
}

// describe is what get answers of a site the caller knows of.
func (t *Tool) describe(ctx context.Context, actor sitesvc.Actor, seen *sitesvc.Seen) (any, error) {
	st := &seen.Site
	t.ops().MarkUnmatched(ctx, st)
	domains, err := t.Service.Store.SiteDomains(ctx, st.ID)
	if err != nil {
		return nil, fmt.Errorf("listing domains: %w", err)
	}
	domains = siteenv.DomainsOf(st, domains)
	at := t.Service.Addressing()
	routed, pagesRouting := t.Routing.Site(ctx, actor.Admin, st, domains)
	out := map[string]any{
		keySite: st, "domains": routed, "addresses": at.Addresses(st, domains), "pages_addresses": at.PagesAddresses(st),
		"attributes": linkfilter.HeldBy(ctx, linkfilter.KindSite, st.Name),
	}
	if pagesRouting != nil {
		// The Site routing script's status for each pages address (#2659).
		out["pages_routing"] = pagesRouting
	}
	out["production_address"], _ = at.ProductionAddress(st, domains)
	if note := at.AddressNote(st); note != "" {
		out["address_note"] = note
	}
	if traffic := t.traffic(ctx, seen); traffic != nil {
		out["traffic"] = traffic
	}
	if guide := readGuide(ctx, t.Service, actor, st.Name); guide != nil {
		out[fieldGuide] = guide
	}
	if !seen.Perms.Manage {
		return out, nil
	}
	if dns := sitedns.ForManagers(t.Service.DNSFor, nil, t.Certificates.Decorate(ctx, domains)); dns.DNSInstructions != "" {
		out["dns_instructions"], out["domain_dns"] = dns.DNSInstructions, dns.DomainDNS
	}
	return out, t.addSharing(ctx, actor, st, out)
}

// addSharing puts in out who has access to a site and its branches, which the
// people who manage it read.
func (t *Tool) addSharing(ctx context.Context, actor sitesvc.Actor, st *site.Site, out map[string]any) (err error) {
	if out["grants"], err = t.Service.Store.Grants(ctx, st.ID); err != nil {
		return fmt.Errorf("listing grants: %w", err)
	}
	if t.Teams != nil {
		if out["team_grants"], err = t.Teams.List(ctx, actor, st.Name); err != nil {
			return fmt.Errorf("listing team grants: %w", err)
		}
	}
	if t.Branches != nil && st.Branch == nil {
		if out["branches"], err = t.Branches.List(ctx, actor, st.Name); err != nil {
			return fmt.Errorf("listing branches: %w", err)
		}
	}
	return nil
}

// TrafficSummary is what get reports of a site's last 24 hours (#2647):
// requests and latency for the whole site and for each environment, so an
// agent asked whether the site is slow answers from it.
type TrafficSummary struct {
	Range        string                        `json:"range"`
	Recording    bool                          `json:"recording"`
	Total        sitetraffic.Totals            `json:"total"`
	Environments map[string]sitetraffic.Totals `json:"environments"`
}

// traffic is the summary of the environments the caller sees, nil where there
// is no reader; a failed read is logged and left out rather than failing the
// read of the site.
func (t *Tool) traffic(ctx context.Context, seen *sitesvc.Seen) *TrafficSummary {
	if t.Traffic == nil {
		return nil
	}
	day, _ := sitetraffic.RangeOf("24h")
	by, _, err := t.Traffic.ByEnvironment(ctx, sitetraffic.KindSite, seen.Site.ID, day.Grain, day.Since(time.Now()))
	if err != nil {
		slog.WarnContext(ctx, "sites: reading a site's traffic failed", "error", logsan.SanitizeForLog(err.Error()))
		return nil
	}
	out := &TrafficSummary{Range: day.Name, Recording: t.Service.Config.Traffic.IsEnabled(), Environments: map[string]sitetraffic.Totals{}}
	if t.Service.Live != nil {
		out.Recording = t.Service.Live.Get().Traffic.IsEnabled()
	}
	var all sitetraffic.Counts
	for env, c := range by {
		if !seen.Perms.Manage && seen.Site.Environment(env) == nil {
			continue
		}
		out.Environments[env] = sitetraffic.TotalsOf(c)
		all.Add(c)
	}
	out.Total = sitetraffic.TotalsOf(all)
	return out
}

// listedRelease is a release as releases lists it, with the environments
// serving it now (#3091).
type listedRelease struct {
	site.Release
	ServedBy []string `json:"served_by"`
}

// releases is one page of a site's releases, newest first, each with where it
// is served now, and how many there are in all (#3091). Where a release came
// from and the names of its files are for the people who manage the site.
func (t *Tool) releases(ctx context.Context, actor sitesvc.Actor, in Input) (any, error) {
	if _, _, err := site.PageReleases(nil, in.Offset, in.Limit); err != nil {
		return nil, &sitesvc.RefusedError{Msg: err.Error()}
	}
	seen, err := t.seen(ctx, actor, in.Site)
	if err != nil {
		return nil, err
	}
	st := &seen.Site
	all, err := t.Service.Store.Releases(ctx, st.ID)
	if err != nil {
		return nil, fmt.Errorf("listing releases: %w", err)
	}
	list, page, _ := site.PageReleases(all, in.Offset, in.Limit)
	out := make([]listedRelease, 0, len(list))
	for _, rel := range list {
		if !seen.Perms.Manage {
			rel = *rel.ForViewers()
		}
		out = append(out, listedRelease{Release: rel, ServedBy: site.ServedBy(st, rel.Number)})
	}
	return map[string]any{keySite: st.Name, "releases": out, "total": page.Total, "limit": page.Limit, "offset": page.Offset}, nil
}

// deployments is the moves of the environments the caller sees.
func (t *Tool) deployments(ctx context.Context, actor sitesvc.Actor, in Input) (any, error) {
	seen, err := t.seen(ctx, actor, in.Site)
	if err != nil {
		return nil, err
	}
	st := &seen.Site
	list, err := t.Service.Store.Deployments(ctx, st.ID, in.Environment, 0)
	if err != nil {
		return nil, fmt.Errorf("listing deployments: %w", err)
	}
	if !seen.Perms.Manage {
		list = slices.DeleteFunc(list, func(d site.Deployment) bool { return st.Environment(d.Environment) == nil })
	}
	return map[string]any{keySite: st.Name, "deployments": list}, nil
}

// publish reads the one source the call names and publishes it. A source the
// platform reads (an archive, a folder, a bucket prefix) is read only for a
// caller who may publish to the site: who may not learns nothing of it, and
// nothing is read on their behalf.
func (t *Tool) publish(ctx context.Context, actor sitesvc.Actor, in Input) (any, error) {
	if in.Archive != "" || in.Folder != "" || in.FromBucket != nil || namesContentRef(in.Files) {
		if err := t.Service.MayPublish(ctx, actor, in.Site, in.Environment); err != nil {
			return nil, err
		}
	}
	set, err := t.filesOf(ctx, in)
	if err != nil {
		return nil, err
	}
	pub, err := t.Service.Publish(ctx, actor, sitesvc.PublishRequest{
		Site: in.Site, Environment: in.Environment, Source: set.source, Note: in.Note, Files: set.files, Base: in.Base, Remove: set.removed, DryRun: in.DryRun,
	})
	if err != nil {
		return nil, err
	}
	answer, err := publishAnswer(pub, in.Verbose)
	if err != nil {
		return nil, err
	}
	out := withGuide(answer, shownGuide(ctx, t.Service, actor, in.Site))
	if in.DryRun {
		return out, nil
	}
	return t.withTypecheck(ctx, withServedFrom(out, fromResources(set.refs), pub.Env), pub.Release), nil
}

// fileSet is what a publish was handed.
type fileSet struct {
	files   []sitesvc.InputFile
	removed []string
	source  string
	// refs is the files read from managed resources (#3095).
	refs []fileRef
}

func (t *Tool) filesOf(ctx context.Context, in Input) (*fileSet, error) {
	named := 0
	for _, set := range []bool{len(in.Files) > 0, in.Archive != "", in.Folder != "", in.FromBucket != nil} {
		if set {
			named++
		}
	}
	if named != 1 {
		return nil, &sitesvc.RefusedError{Msg: "publish names one source: files, archive, folder or from_bucket"}
	}
	if in.FromBucket != nil {
		return t.bucketFiles(ctx, *in.FromBucket)
	}
	if in.Archive == "" && in.Folder == "" {
		set, err := decodeFiles(in.Files)
		if err != nil {
			return nil, err
		}
		set.source = "files (" + strconv.Itoa(len(in.Files)) + ")"
		return set, t.readRefs(ctx, set.files, set.refs)
	}
	if t.Sources == nil {
		return nil, &sitesvc.RefusedError{Msg: "this deployment has no managed resources to publish from"}
	}
	if in.Archive != "" {
		files, err := t.Sources.Archive(ctx, in.Archive)
		return &fileSet{files: files, source: in.Archive}, err
	}
	files, err := t.Sources.Folder(ctx, in.Scope, in.ScopeID, in.Folder)
	return &fileSet{files: files, source: in.Folder}, err
}

// bucketFiles reads a publish's files from a bucket prefix.
func (t *Tool) bucketFiles(ctx context.Context, src bucketsource.Source) (*fileSet, error) {
	bs, ok := t.Sources.(BucketSources)
	if !ok {
		return nil, &sitesvc.RefusedError{Msg: "this deployment cannot publish from a bucket"}
	}
	files, err := bs.Bucket(ctx, src)
	return &fileSet{files: files, source: src.String()}, err
}

// decodeFiles reads a publish's file entries into the files it writes, the
// paths it removes and the files whose bytes a managed resource holds, read
// later (#3095). Every entry is checked before any resource is read. The
// set's source is the caller's to name.
func decodeFiles(in []File) (*fileSet, error) {
	set := &fileSet{files: make([]sitesvc.InputFile, 0, len(in))}
	for _, f := range in {
		if err := checkEntry(f); err != nil {
			return nil, err
		}
		switch {
		case f.Delete:
			set.removed = append(set.removed, f.Path)
			continue
		case strings.TrimSpace(f.ContentRef) != "":
			set.refs = append(set.refs, fileRef{index: len(set.files), path: f.Path, ref: strings.TrimSpace(f.ContentRef)})
			set.files = append(set.files, sitesvc.InputFile{Path: f.Path})
			continue
		}
		body := []byte(*f.Content)
		if f.Encoding == "base64" {
			decoded, err := base64.StdEncoding.DecodeString(*f.Content)
			if err != nil {
				return nil, &sitesvc.RefusedError{Msg: fmt.Sprintf("file %q: content is not base64", f.Path)}
			}
			body = decoded
		}
		set.files = append(set.files, sitesvc.InputFile{Path: f.Path, Body: body})
	}
	return set, nil
}

// checkEntry refuses a file entry that names more than one of content,
// content_ref and delete, or none of them.
func checkEntry(f File) error {
	ref := strings.TrimSpace(f.ContentRef) != ""
	switch {
	case f.Delete && f.Content != nil:
		return &sitesvc.RefusedError{Msg: fmt.Sprintf("file %q: send content or delete, not both", f.Path)}
	case f.Delete && ref:
		return &sitesvc.RefusedError{Msg: fmt.Sprintf("file %q: send content_ref or delete, not both", f.Path)}
	case f.Content != nil && ref:
		return &sitesvc.RefusedError{Msg: fmt.Sprintf("file %q: send content or content_ref, not both", f.Path)}
	case !f.Delete && f.Content == nil && !ref:
		return &sitesvc.RefusedError{Msg: fmt.Sprintf("file %q: content is required unless delete is true or content_ref names a resource", f.Path)}
	}
	return nil
}

// crawl copies a site and publishes it as a release.
func (t *Tool) crawl(ctx context.Context, actor sitesvc.Actor, in Input) (any, error) {
	if t.Crawler == nil {
		return nil, &sitesvc.RefusedError{Msg: "this deployment cannot crawl a site"}
	}
	if err := t.Service.MayPublish(ctx, actor, in.Site, in.Environment); err != nil {
		return nil, err
	}
	got, err := t.Crawler.Crawl(ctx, sitecrawl.Request{Start: in.URL, FormMap: in.FormMap, PortalURL: t.PortalURL})
	if err != nil {
		return nil, err
	}
	pub, err := t.Service.Publish(ctx, actor, sitesvc.PublishRequest{
		Site: in.Site, Environment: in.Environment, Source: "crawl " + sitecrawl.SourceOf(in.URL), Note: in.Note, Files: got.Files,
	})
	if err != nil {
		return nil, err
	}
	skipped := got.Skipped
	if skipped == nil {
		skipped = []site.Skipped{}
	}
	return map[string]any{"published": pub, "pages": got.Pages, "redirects": got.Redirects, "skipped": skipped}, nil
}

func message(err error) string {
	if refused, ok := errors.AsType[*sitesvc.RefusedError](err); ok {
		return refused.Msg
	}
	if errors.Is(err, site.ErrNotFound) {
		return "no such site, or one of which you can open nothing: manage_site get names the owner of a site, who can share it with you"
	}
	return err.Error()
}

func errorResult(msg string) (*mcp.CallToolResult, any, error) {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: msg}}}, nil, nil
}

func jsonResult(v any) (*mcp.CallToolResult, any, error) {
	data, err := wirejson.Marshal(v)
	if err != nil {
		return errorResult("failed to encode the result: " + err.Error())
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil, nil
}

// maxListLimit is the most sites one list answers.
const maxListLimit = 200

// list is the sites in.Query names of those the caller can open, in.Limit at a
// time from in.Offset, each with its production address (#2658): the sites the
// portal's list has.
func (t *Tool) list(ctx context.Context, actor sitesvc.Actor, in Input) (any, error) {
	if in.Limit < 0 || in.Limit > maxListLimit || in.Offset < 0 {
		return nil, fmt.Errorf("limit is 0 to %d and offset 0 or more", maxListLimit)
	}
	list, err := t.ops().Sites(ctx, actor)
	if err != nil {
		return nil, err
	}
	ids, narrows, err := in.IDs(ctx, linkfilter.KindSite)
	if err != nil {
		return nil, err
	}
	list = slices.DeleteFunc(list, func(l siteenv.Listed) bool {
		return !site.Matches(&l.Site, l.Domains, in.Query) || !linkfilter.Keep(ids, narrows, l.Site.Name)
	})
	total := len(list)
	list = pageOf(list, in.Offset, in.Limit)
	at := t.Service.Addressing()
	sites, addresses := make([]site.Site, len(list)), make(map[string]string, len(list))
	for i := range list {
		sites[i] = list[i].Site
		addresses[sites[i].Name], _ = at.ProductionAddress(&sites[i], list[i].Domains)
	}
	return map[string]any{"sites": sites, "total": total, "production_addresses": addresses}, nil
}

// pageOf is list from offset, at most limit of it when limit is set.
func pageOf(list []siteenv.Listed, offset, limit int) []siteenv.Listed {
	if offset >= len(list) {
		return nil
	}
	list = list[offset:]
	if limit > 0 && limit < len(list) {
		list = list[:limit]
	}
	return list
}

// setDomain changes a domain's access, its place among its environment's
// domains (#2687), or both.
func (t *Tool) setDomain(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
	res, err := t.ops().SetDomain(ctx, a, in.Hostname, siteenv.DomainChange{
		Public: in.Public, Reason: in.Reason, Role: siteenv.DomainRole{Primary: in.Primary, Mode: in.Mode},
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// known is the hostnames of the domains of listed, and by its id whether the
// caller manages each site.
func known(listed []siteenv.Listed) (hosts, manages map[string]bool) {
	hosts, manages = map[string]bool{}, map[string]bool{}
	for _, l := range listed {
		manages[l.Site.ID] = l.Perms.Manage
		for _, d := range l.Domains {
			hosts[d.Hostname] = true
		}
	}
	return hosts, manages
}

// domains lists the domains of the sites the caller can open, and those of
// applications, each with its routing status and the certificate it serves
// (#3114). With hostname it checks that domain's certificate again, for someone
// who may manage it, and answers the check.
func (t *Tool) domains(ctx context.Context, a sitesvc.Actor, in Input) (any, error) {
	if in.Hostname != "" && t.Certificates != nil {
		d, err := sitecert.Managed(ctx, t.Service, a, in.Hostname)
		if err != nil {
			return nil, err
		}
		return t.Certificates.CheckAgain(ctx, d.Hostname)
	}
	all, err := t.Service.Store.Domains(ctx)
	if err != nil {
		return nil, err
	}
	listed, err := t.ops().Sites(ctx, a)
	if err != nil {
		return nil, err
	}
	sees, manages := known(listed)
	list := slices.DeleteFunc(all, func(d site.Domain) bool { return d.SiteID != "" && !sees[d.Hostname] })
	list = t.Certificates.Decorate(ctx, t.Routing.Domains(ctx, a.Admin, list))
	for i := range list {
		// What a name resolves to can be an address inside the network, which
		// is for the people who manage the site and administrators to read.
		if !a.Admin && !manages[list[i].SiteID] {
			list[i].Certificate = nil
		}
	}
	return map[string]any{"domains": list}, nil
}
