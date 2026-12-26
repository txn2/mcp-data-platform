package settingfacts

import (
	"context"
	"database/sql"
	"regexp"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptlex"
)

// Sites is what the limits and addresses of sites apply to.
type Sites struct {
	// Sites and Applications have an address under the pages domain:
	// every site, and the applications with a page. A changed domain moves
	// them all; a domain of their own stays.
	Sites        int `json:"sites" example:"23"`
	Applications int `json:"applications" example:"9"`
	// LargestFiles and LargestBytes are the most files and the most bytes one
	// release has.
	LargestFiles int   `json:"largest_files" example:"4310"`
	LargestBytes int64 `json:"largest_bytes" example:"671088640"`
	// LastCleanup is the newest one of every site; absent before the first.
	LastCleanup *Cleanup `json:"last_cleanup,omitempty"`
}

// Cleanup is what one cleanup of old releases did.
type Cleanup struct {
	At time.Time `json:"at"`
	// Mode is delete, or report when it only said what it would delete.
	Mode     string `json:"mode" enums:"delete,report" example:"report"`
	Releases int    `json:"releases" example:"212"`
	Bytes    int64  `json:"bytes" example:"19756849561"`
	// Failed is how many sites or files it could not finish.
	Failed int `json:"failed" example:"0"`
}

// Sites reads them.
func (f Facts) Sites(ctx context.Context) (Sites, error) {
	out := Sites{}
	err := f.one(ctx, "the sites", `
		SELECT (SELECT COUNT(*) FROM sites),
		       (SELECT COUNT(DISTINCT p.application_id) FROM application_parts p JOIN script_endpoints e ON e.script_id::text = p.part_id
		         WHERE p.kind = 'script' AND e.response_mode = 'page'),
		       COALESCE(MAX(file_count), 0), COALESCE(MAX(total_bytes), 0) FROM site_releases WHERE pruned_at IS NULL`, nil,
		&out.Sites, &out.Applications, &out.LargestFiles, &out.LargestBytes)
	if err != nil {
		return Sites{}, err
	}
	last, err := each(ctx, f.on("the last cleanup"), `
		SELECT finished_at, mode, releases, bytes, failed FROM site_retention_sweeps WHERE scope = '' ORDER BY id DESC LIMIT 1`,
		func(r *sql.Rows, c *Cleanup) error { return r.Scan(&c.At, &c.Mode, &c.Releases, &c.Bytes, &c.Failed) })
	if err == nil && len(last) > 0 {
		out.LastCleanup = &last[0]
	}
	return out, err
}

// RegionsNotFetched is how many regions of the maps failed the last time they
// were fetched.
func (f Facts) RegionsNotFetched(ctx context.Context) (int, error) {
	var n int
	err := f.one(ctx, "the regions of the maps", `SELECT COUNT(*) FROM map_regions WHERE state = 'failed'`, nil, &n)
	return n, err
}

// scanningSQL finds what may have files checked for viruses.
const scanningSQL = `
	SELECT id::text, COALESCE(NULLIF(display_name, ''), name), is_form, source_code FROM scripts
	 WHERE enabled AND deprecated_at IS NULL AND (source_code LIKE '%platform.scan%' OR (is_form AND source_code ~ $1)) ORDER BY 2, 1`

// Scanning is the forms and automations that have files checked for viruses:
// the forms with a file field that asks for it, and the automations that call
// platform.scan. It is read from what each of them says now.
func (f Facts) Scanning(ctx context.Context) ([]Use, error) {
	type source struct {
		use  Use
		form bool
		code string
	}
	found, err := each(ctx, f.on("what scans files"), scanningSQL,
		func(r *sql.Rows, s *source) error { return r.Scan(&s.use.ID, &s.use.Name, &s.form, &s.code) }, scannedField.String())
	out := []Use{}
	for _, s := range found {
		s.use.Kind = "script"
		if s.form {
			s.use.Kind = "form"
		}
		// A comment or a text that names platform.scan is no call of it.
		if (s.form && scannedField.MatchString(s.code)) || strings.Contains(scriptlex.CodeOnly(s.code), "platform.scan") {
			out = append(out, s.use)
		}
	}
	return out, err
}

// scannedField is a form's file field that asks for a scan.
var scannedField = regexp.MustCompile(`["']scan["']\s*:\s*True`)

// BotChecks is the forms and addresses each bot check protects, by its name.
func (f Facts) BotChecks(ctx context.Context) (map[string][]Use, error) {
	type named struct {
		check string
		use   Use
	}
	found, err := each(ctx, f.on("what uses the bot checks"), `
		SELECT e.bot_check, CASE WHEN s.is_form THEN 'form' ELSE 'endpoint' END, e.name,
		       CASE WHEN s.is_form THEN COALESCE(NULLIF(s.display_name, ''), s.name) ELSE e.name END
		  FROM script_endpoints e JOIN scripts s ON s.id = e.script_id
		 WHERE e.bot_check IS NOT NULL ORDER BY 1, 4, 3`, func(r *sql.Rows, n *named) error {
		return r.Scan(&n.check, &n.use.Kind, &n.use.ID, &n.use.Name)
	})
	out := map[string][]Use{}
	for _, n := range found {
		out[n.check] = append(out[n.check], n.use)
	}
	return out, err
}
