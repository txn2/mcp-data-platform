package apicatalogs

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/apichange"
	"github.com/txn2/mcp-data-platform/internal/apiknowledge"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/undo"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

// How often the portal looks for changes: from an hour to 90 days, or never.
const (
	leastOften = 90 * daily
	mostOften  = 60 * 60
)

// Settings are what is set for an API description; nil leaves one as it is.
type Settings struct {
	BasePath *string `json:"base_path,omitempty" example:"/v2"`
	// Title and Summary are what people and assistants see. Empty uses what the
	// description says itself.
	Title   *string `json:"title,omitempty" example:"Shop API"`
	Summary *string `json:"summary,omitempty"`
	// EverySeconds is how often the portal looks for changes, 0 for never.
	EverySeconds *int  `json:"every_seconds,omitempty" example:"86400"`
	AskFirst     *bool `json:"ask_first,omitempty"`
	// VendorURL is where the vendor publishes a description that came from a
	// file or was pasted. As the page shows it, it stays as it is.
	VendorURL *string `json:"vendor_url,omitempty"`
}

type settled struct {
	basePath, title, summary string
	watch                    apichange.Watch
}

// apply is was with the settings changed, checked, for a description with the
// source and the format of entry.
func (in Settings) apply(was settled, entry apicatalog.SpecEntry) (settled, error) {
	out := was
	if in.BasePath != nil {
		path := strings.TrimSpace(*in.BasePath)
		normal, err := apicatalog.NormalizeBasePath(path)
		if err != nil || strings.ContainsAny(path, " \t") {
			return out, refuse(http.StatusBadRequest, "base_path", "Type a path that starts with /, without spaces.")
		}
		if normal != was.basePath && utf8.RuneCountInString(normal) > maxTitle {
			return out, refuse(http.StatusBadRequest, "base_path", "The path can have up to %d characters.", maxTitle)
		}
		out.basePath = normal
	}
	// Both are shown on one line to an assistant, so a line break is a space.
	if in.Title != nil {
		out.title = strings.Join(strings.Fields(*in.Title), " ")
	}
	if in.Summary != nil {
		out.summary = strings.Join(strings.Fields(*in.Summary), " ")
	}
	if over(was.title, out.title, maxTitle) {
		return out, refuse(http.StatusBadRequest, "title", "The title can have up to %d characters.", maxTitle)
	}
	if over(was.summary, out.summary, maxSummary) {
		return out, refuse(http.StatusBadRequest, "summary", "The description can have up to %s characters.", "2,000")
	}
	var err error
	out.watch, err = in.looks(was.watch, entry)
	return out, err
}

func (in Settings) looks(was apichange.Watch, entry apicatalog.SpecEntry) (apichange.Watch, error) {
	out := was
	if !entry.ServesOpenAPI() {
		if err := in.schema(); err != nil {
			return out, err
		}
		out.HoldChanges = false
	}
	if err := in.often(&out); err != nil {
		return out, err
	}
	if in.AskFirst != nil {
		out.HoldChanges = *in.AskFirst
	}
	if err := in.vendor(&out); err != nil {
		return out, err
	}
	if entry.SourceKind == apicatalog.SourceURL {
		out.UpstreamURL = "" // it is looked for at its own address
		return out, nil
	}
	out.HoldChanges = false // changes are only reported
	if out.UpstreamURL != "" {
		return out, nil
	}
	if in.EverySeconds != nil && *in.EverySeconds > 0 {
		return out, refuse(http.StatusBadRequest, "vendor_url", "Type the address where the vendor publishes the description.")
	}
	out.RefreshInterval = 0 // there is no address to look at
	return out, nil
}

// often puts in how often to look, 0 for never.
func (in Settings) often(out *apichange.Watch) error {
	if in.EverySeconds == nil {
		return nil
	}
	n := *in.EverySeconds
	if n != 0 && (n < mostOften || n > leastOften) {
		return refuse(http.StatusBadRequest, "every_seconds", "The portal can look every hour at the most and every 90 days at the least.")
	}
	out.RefreshInterval = time.Duration(n) * time.Second
	return nil
}

// vendor puts in the address of the vendor. One that stays is not checked
// again.
func (in Settings) vendor(out *apichange.Watch) error {
	if in.VendorURL == nil {
		return nil
	}
	was := out.UpstreamURL
	out.UpstreamURL = apiknowledge.Unmasked(*in.VendorURL, was)
	if out.UpstreamURL == "" || out.UpstreamURL == was {
		return nil
	}
	return checkURL("vendor_url", out.UpstreamURL)
}

// schema refuses what the portal does not do for a GraphQL schema: it does not
// hold one back, and does not compare one with the vendor's.
func (in Settings) schema() error {
	if in.AskFirst != nil && *in.AskFirst {
		return refuse(http.StatusBadRequest, "ask_first", "A changed GraphQL schema is used at once. The portal cannot ask first.")
	}
	if in.VendorURL != nil && strings.TrimSpace(*in.VendorURL) != "" {
		return refuse(http.StatusBadRequest, "vendor_url", "The portal cannot compare a GraphQL schema with the one of the vendor. Add it from its web address instead.")
	}
	return nil
}

// state is a saved description as a change begins from it.
type state struct {
	entry    *apicatalog.SpecEntry
	watch    apichange.Watch
	revision string
	by       string
	at       time.Time
}

func (s *Service) state(ctx context.Context, catalog, name string) (state, error) {
	var out state
	entry := apicatalog.SpecEntry{SpecName: name}
	var by string
	var changed, fetched sql.NullTime
	err := s.DB.QueryRowContext(ctx, `SELECT content, openapi_content, spec_format, source_kind, source_url, etag, base_path, title, description,
		last_fetched_at, operation_count, updated_at, changed_by, changed_at FROM api_catalog_specs WHERE catalog_id = $1 AND spec_name = $2`,
		catalog, name).Scan(&entry.Content, &entry.OpenAPIContent, &entry.SpecFormat, &entry.SourceKind, &entry.SourceURL, &entry.ETag,
		&entry.BasePath, &entry.Title, &entry.Description, &fetched, &entry.OperationCount, &entry.UpdatedAt, &by, &changed)
	if errors.Is(err, sql.ErrNoRows) {
		return out, errNoSpec
	}
	if err != nil {
		return out, fmt.Errorf("reading the API description: %w", err)
	}
	entry.LastFetchedAt = fetched.Time
	if out.watch, err = (apichange.Store{DB: s.DB}).GetWatch(ctx, apichange.SpecKey{CatalogID: catalog, SpecName: name}); err != nil {
		return out, fmt.Errorf("reading how the portal looks for changes: %w", err)
	}
	out.entry = &entry
	out.revision = revision(settled{basePath: entry.BasePath, title: entry.Title, summary: entry.Description, watch: out.watch},
		entry.SourceURL, entry.SpecFormat, hashOf(entry.Content))
	out.by, out.at = author(by, changed, entry.UpdatedAt), entry.UpdatedAt
	if out.watch.UpdatedBy != "" && out.watch.UpdatedAt.After(out.at) { // a look makes a row too, by nobody
		out.by, out.at = out.watch.UpdatedBy, out.watch.UpdatedAt
	}
	return out, nil
}

// change runs fn on the description when it is still the one the person saw,
// which same decides from its revision then and now.
func (s *Service) change(ctx context.Context, catalog, name string, same func(then, now string) bool, fn func(state) error) error {
	if apicatalog.BuiltIn(catalog) {
		return errBuiltIn
	}
	return s.locked(ctx, catalog, name, func() error {
		was, err := s.state(ctx, catalog, name)
		if err != nil {
			return err
		}
		current := was.revision
		if then, ok := basedon.Version(ctx); ok && same(then, current) {
			current = then
		}
		if err := basedon.Check(ctx, current, was.by, was.at); err != nil {
			return err
		}
		return fn(was)
	})
}

// Set changes the settings of a description. It leaves the text alone, so a
// text put in use meanwhile is no reason to refuse it.
func (s *Service) Set(ctx context.Context, catalog, name string, in Settings, by string) error {
	return s.change(ctx, catalog, name, sameSettings, func(was state) error {
		entry := *was.entry
		before := settled{basePath: entry.BasePath, title: entry.Title, summary: entry.Description, watch: was.watch}
		next, err := in.apply(before, entry)
		if err != nil {
			return err
		}
		if next.watch.RefreshInterval != was.watch.RefreshInterval || next.watch.HoldChanges != was.watch.HoldChanges ||
			next.watch.UpstreamURL != was.watch.UpstreamURL {
			next.watch.SpecKey = apichange.SpecKey{CatalogID: catalog, SpecName: name}
			if err := (apichange.Store{DB: s.DB}).SaveSettings(ctx, next.watch, by); err != nil {
				return fmt.Errorf("saving how to look for changes: %w", err)
			}
		}
		if next.basePath == before.basePath && next.title == before.title && next.summary == before.summary {
			return nil
		}
		if _, err := s.DB.ExecContext(ctx, `UPDATE api_catalog_specs SET base_path = $3, title = $4, description = $5, changed_by = $6,
			updated_at = NOW(), changed_at = NOW() WHERE catalog_id = $1 AND spec_name = $2`,
			catalog, name, next.basePath, next.title, next.summary, by); err != nil {
			return fmt.Errorf("saving the API description: %w", err)
		}
		s.Saved(ctx, catalog, name)
		return nil
	})
}

// ReplacedKind is the undo of a replaced description.
const ReplacedKind = "api_description_replaced"

// replaced is what the undo of a replacement needs. The text and the address
// stay in their own table: an address can carry a key.
type replaced struct {
	Catalog  string `json:"catalog"`
	Spec     string `json:"spec"`
	Kept     string `json:"kept"`
	Revision string `json:"revision"`
}

// keepSQL keeps what is replaced for as long as it can be taken back: the undo
// removes it, and else apichange.PruneReplaced.
const keepSQL = `INSERT INTO api_catalog_spec_replaced (id, catalog_id, spec_name, spec, watch)
	SELECT $3, s.catalog_id, s.spec_name, to_jsonb(s), COALESCE(to_jsonb(w), 'null'::jsonb)
	FROM api_catalog_specs s LEFT JOIN api_catalog_spec_watch w USING (catalog_id, spec_name)
	WHERE s.catalog_id = $1 AND s.spec_name = $2`

// Replace puts another text in the place of a description's, and answers how to
// take that back.
func (s *Service) Replace(ctx context.Context, catalog, name string, src Source, by string) (*undo.Ticket, error) {
	if apicatalog.BuiltIn(catalog) {
		return nil, errBuiltIn
	}
	was, err := s.spec(ctx, catalog, name)
	if err != nil {
		return nil, err
	}
	next, err := s.open(ctx, src, was.SourceURL)
	if err != nil {
		return nil, err
	}
	var ticket *undo.Ticket
	err = s.change(ctx, catalog, name, sameAll, func(was state) error {
		kept := rand.Text()
		if _, err := s.DB.ExecContext(ctx, keepSQL, catalog, name, kept); err != nil {
			return fmt.Errorf("keeping the text that was in use: %w", err)
		}
		next.SpecName, next.BasePath, next.Title, next.Description = name, was.entry.BasePath, was.entry.Title, was.entry.Description
		watch, err := Settings{}.apply(settled{watch: was.watch}, next)
		if err != nil {
			return err
		}
		if err := s.store(ctx, catalog, next, watch.watch, by); err != nil {
			return err
		}
		if err := Settle(ctx, s.DB, apichange.SpecKey{CatalogID: catalog, SpecName: name}, next.Content, by); err != nil {
			return err
		}
		now, err := s.state(ctx, catalog, name)
		if err != nil {
			return err
		}
		ticket, err = s.Steps.Keep(ctx, s.DB, undo.Step{
			Kind: ReplacedKind, Subject: catalog + "/" + name, By: by,
			Before: replaced{Catalog: catalog, Spec: name, Kept: kept, Revision: now.revision},
		})
		if err != nil {
			return fmt.Errorf("keeping how to undo it: %w", err)
		}
		return nil
	})
	return ticket, err
}

const (
	putBackSQL = `UPDATE api_catalog_specs s SET content = o.content, openapi_content = o.openapi_content, spec_format = o.spec_format,
		source_kind = o.source_kind, source_url = o.source_url, etag = o.etag, last_fetched_at = o.last_fetched_at,
		operation_count = o.operation_count, base_path = o.base_path, title = o.title, description = o.description,
		changed_by = $2, updated_at = NOW(), changed_at = NOW()
		FROM api_catalog_spec_replaced r, jsonb_populate_record(NULL::api_catalog_specs, r.spec) o
		WHERE r.id = $1 AND s.catalog_id = r.catalog_id AND s.spec_name = r.spec_name`
	watchBackSQL = `UPDATE api_catalog_spec_watch w SET refresh_interval_seconds = COALESCE(o.refresh_interval_seconds, 0),
		hold_changes = COALESCE(o.hold_changes, FALSE), upstream_url = COALESCE(o.upstream_url, ''), upstream_etag = COALESCE(o.upstream_etag, ''),
		upstream_content = COALESCE(o.upstream_content, ''), next_check_at = o.next_check_at, last_checked_at = o.last_checked_at,
		last_error = COALESCE(o.last_error, ''), updated_by = $2, updated_at = NOW()
		FROM api_catalog_spec_replaced r, jsonb_populate_record(NULL::api_catalog_spec_watch, NULLIF(r.watch, 'null'::jsonb)) o
		WHERE r.id = $1 AND w.catalog_id = r.catalog_id AND w.spec_name = r.spec_name`
	forgetSQL = `DELETE FROM api_catalog_spec_replaced WHERE id = $1`
)

// PutBack is the undo.Restore of a replacement.
func (s *Service) PutBack(ctx context.Context, by, _ string, before json.RawMessage) error {
	var was replaced
	if err := json.Unmarshal(before, &was); err != nil {
		return fmt.Errorf("reading what was replaced: %w", err)
	}
	return s.locked(ctx, was.Catalog, was.Spec, func() error { return s.useAgain(ctx, was, by) })
}

// useAgain puts the kept text and settings in use again, unless somebody
// changed the description since.
func (s *Service) useAgain(ctx context.Context, was replaced, by string) error {
	now, err := s.state(ctx, was.Catalog, was.Spec)
	if errors.Is(err, errNoSpec) {
		return undo.ErrChanged
	}
	if err != nil {
		return err
	}
	if now.revision != was.Revision {
		return undo.ErrChanged
	}
	if err := s.putAllBack(ctx, was.Kept, by); err != nil {
		return err
	}
	s.Saved(ctx, was.Catalog, was.Spec)
	return nil
}

// putAllBack puts the text and the settings back together, or neither, and
// removes what was kept of them.
func (s *Service) putAllBack(ctx context.Context, kept, by string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("putting the text back: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, putBackSQL, kept, by)
	if err != nil {
		return fmt.Errorf("putting the text back: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return undo.ErrChanged // it is not kept any more
	}
	if _, err := tx.ExecContext(ctx, watchBackSQL, kept, by); err != nil {
		return fmt.Errorf("putting back how to look for changes: %w", err)
	}
	if _, err := tx.ExecContext(ctx, forgetSQL, kept); err != nil {
		return fmt.Errorf("removing what was kept: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("putting the text back: %w", err)
	}
	return nil
}

// Settle ends the change that waits for a decision when a person has put
// another text in use: it was applied when that is the text it held.
func Settle(ctx context.Context, db *sql.DB, of apichange.SpecKey, content, by string) error {
	if _, err := db.ExecContext(ctx, `UPDATE api_catalog_spec_changes
		SET status = CASE WHEN pending_content = $3 THEN 'applied' ELSE 'superseded' END, decided_by = $4, decided_at = NOW(),
			pending_content = '', pending_etag = ''
		WHERE catalog_id = $1 AND spec_name = $2 AND status = 'pending'`, of.CatalogID, of.SpecName, content, by); err != nil {
		return fmt.Errorf("ending the change that waits: %w", err)
	}
	return nil
}
