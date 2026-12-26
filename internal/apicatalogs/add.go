package apicatalogs

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/apichange"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

// firstName is the name of the description a catalog is added with.
const firstName = "default"

const daily = 24 * 60 * 60

// New is a catalog to add, with its first API description when there is one.
type New struct {
	// ID is made of the name and the version when it is empty.
	ID          string `json:"id,omitempty" example:"courier-2-1"`
	Name        string `json:"name" example:"Courier API" validate:"required"`
	Version     string `json:"version,omitempty" example:"2.1"`
	Description string `json:"description,omitempty"`
	// APIDescription is nil for a catalog that gets it later. Without other
	// words the portal looks at a web address every day and asks first.
	APIDescription *NewDescription `json:"api_description,omitempty"`
}

// NewDescription is an API description to add to a catalog.
type NewDescription struct {
	Source
	Settings
	// Name is "default" for the first one of a catalog when it is empty.
	Name string `json:"name,omitempty" example:"default"`
}

// Add adds a catalog and answers its ID.
func (s *Service) Add(ctx context.Context, in New, by string) (string, error) {
	c := apicatalog.Catalog{
		ID: strings.TrimSpace(in.ID), DisplayName: strings.TrimSpace(in.Name), Version: strings.TrimSpace(in.Version),
		Description: strings.TrimSpace(in.Description), CreatedBy: by,
	}
	if err := check(apicatalog.Catalog{}, c); err != nil {
		return "", err
	}
	var spec apicatalog.SpecEntry
	var watch apichange.Watch
	if in.APIDescription != nil {
		var err error
		if spec, watch, err = s.make(ctx, *in.APIDescription); err != nil {
			return "", err
		}
	}
	var err error
	if c.ID, err = s.insert(ctx, c, ""); err != nil {
		return "", err
	}
	if in.APIDescription == nil {
		return c.ID, nil
	}
	if err := s.store(ctx, c.ID, spec, watch, by); err != nil {
		// The person tries again with what they typed, so nothing is left of it.
		_, gone := s.DB.ExecContext(context.WithoutCancel(ctx), `DELETE FROM api_catalogs WHERE id = $1`, c.ID)
		if gone != nil {
			return "", fmt.Errorf("saving the API description: %w; removing the catalog again: %w", err, gone)
		}
		return "", err
	}
	return c.ID, nil
}

// insert adds the catalog, with copies of the descriptions of the catalog from
// when it is one's new version. The portal's own descriptions become pasted
// ones: nothing renews a copy.
func (s *Service) insert(ctx context.Context, c apicatalog.Catalog, from string) (string, error) {
	var err error
	if c.ID == "" {
		if c.ID, err = s.propose(ctx, c.DisplayName, c.Version); err != nil {
			return "", err
		}
	}
	if err := s.idFree(ctx, c.ID); err != nil {
		return "", err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("adding the catalog: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockNames(ctx, tx); err != nil {
		return "", err
	}
	if err := free(ctx, tx, c.DisplayName, c.Version, ""); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO api_catalogs (id, name, version, display_name, description, created_by)
		VALUES ($1, $2, $3, $2, $4, $5)`, c.ID, c.DisplayName, c.Version, c.Description, c.CreatedBy); err != nil {
		return "", taken(err, c.DisplayName, c.Version)
	}
	if err := copyDescriptions(ctx, tx, from, c.ID); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("adding the catalog: %w", err)
	}
	return c.ID, nil
}

// copyDescriptions copies nothing for a catalog that is not a copy.
func copyDescriptions(ctx context.Context, tx *sql.Tx, from, to string) error {
	if from == "" {
		return nil
	}
	for _, q := range copySQL {
		if _, err := tx.ExecContext(ctx, q, from, to); err != nil {
			return fmt.Errorf("copying the API descriptions: %w", err)
		}
	}
	return nil
}

var copySQL = []string{
	`INSERT INTO api_catalog_specs (catalog_id, spec_name, content, source_kind, source_url, etag, base_path, title, description,
		last_fetched_at, operation_count, spec_format, openapi_content)
	SELECT $2, spec_name, content, CASE source_kind WHEN 'embedded' THEN 'inline' ELSE source_kind END, source_url, etag, base_path,
		title, description, last_fetched_at, operation_count, spec_format, openapi_content FROM api_catalog_specs WHERE catalog_id = $1`,
	`INSERT INTO api_catalog_operation_embeddings (catalog_id, spec_name, operation_id, text_hash, embedding, model, dim)
	SELECT $2, spec_name, operation_id, text_hash, embedding, model, dim FROM api_catalog_operation_embeddings WHERE catalog_id = $1`,
}

// taken words a write that another catalog's name, version or ID refused.
func taken(err error, name, version string) error {
	const unique = "23505"
	var pg *pq.Error
	if !errors.As(err, &pg) || pg.Code != unique {
		return fmt.Errorf("saving the catalog: %w", err)
	}
	if strings.Contains(pg.Constraint, "pkey") {
		return errIDTaken
	}
	return nameTaken(name, version)
}

// Copy is a new version of a catalog.
type Copy struct {
	Version string `json:"version" example:"4" validate:"required"`
	// ID is made of the name and the version when it is empty.
	ID string `json:"id,omitempty" example:"shop-4"`
}

// Copy copies a catalog to a new version and answers its ID. The change that
// waits, the knowledge and how the portal looks for changes are not copied.
func (s *Service) Copy(ctx context.Context, id string, in Copy, by string) (string, error) {
	c := apicatalog.Catalog{ID: strings.TrimSpace(in.ID), Version: strings.TrimSpace(in.Version), CreatedBy: by}
	if c.Version == "" {
		return "", refuse(http.StatusBadRequest, "version", "Enter a version.")
	}
	if err := s.there(ctx, id); err != nil {
		return "", err
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(NULLIF(display_name, ''), name), description FROM api_catalogs WHERE id = $1`, id).
		Scan(&c.DisplayName, &c.Description); err != nil {
		return "", fmt.Errorf("reading the catalog: %w", err)
	}
	if err := check(apicatalog.Catalog{DisplayName: c.DisplayName, Description: c.Description}, c); err != nil {
		return "", err
	}
	made, err := s.insert(ctx, c, id)
	if err != nil {
		return "", err
	}
	specs, err := s.specNames(ctx, made)
	if err != nil {
		return "", err
	}
	s.Saved(ctx, made, specs...)
	return made, nil
}

func (s *Service) specNames(ctx context.Context, catalog string) ([]string, error) {
	var out []string
	if err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(array_agg(spec_name), '{}') FROM api_catalog_specs WHERE catalog_id = $1`,
		catalog).Scan(pq.Array(&out)); err != nil {
		return nil, fmt.Errorf("reading the API descriptions: %w", err)
	}
	return out, nil
}

// make is a new description ready to be saved, with how to look for changes.
func (s *Service) make(ctx context.Context, in NewDescription) (apicatalog.SpecEntry, apichange.Watch, error) {
	var set settled
	name := cmp.Or(strings.TrimSpace(in.Name), firstName)
	if apicatalog.ValidateSpecName(name) != nil {
		return apicatalog.SpecEntry{}, set.watch, refuse(http.StatusBadRequest, "name",
			"Use lowercase letters, numbers, hyphens and underscores, up to 64 characters. The name must begin and end with a letter or number.")
	}
	entry, err := s.open(ctx, in.Source, "")
	if err != nil {
		return entry, set.watch, err
	}
	if entry.SourceKind == apicatalog.SourceURL && in.EverySeconds == nil && in.AskFirst == nil {
		every, ask := daily, entry.ServesOpenAPI()
		in.EverySeconds, in.AskFirst = &every, &ask
	}
	if set, err = in.apply(settled{}, entry); err != nil {
		return entry, set.watch, err
	}
	entry.SpecName, entry.BasePath, entry.Title, entry.Description = name, set.basePath, set.title, set.summary
	return entry, set.watch, nil
}

// AddDescription adds an API description to a catalog and answers its name.
func (s *Service) AddDescription(ctx context.Context, catalog string, in NewDescription, by string) (string, error) {
	if apicatalog.BuiltIn(catalog) {
		return "", errBuiltIn
	}
	if err := s.there(ctx, catalog); err != nil {
		return "", err
	}
	entry, watch, err := s.make(ctx, in)
	if err != nil {
		return "", err
	}
	return entry.SpecName, s.locked(ctx, catalog, entry.SpecName, func() error {
		names, err := s.specNames(ctx, catalog)
		if err != nil {
			return err
		}
		for _, name := range names {
			if name == entry.SpecName {
				return refuse(http.StatusConflict, "name", "This catalog already has a description named “%s”. Enter another name.", name)
			}
		}
		return s.store(ctx, catalog, entry, watch, by)
	})
}

// store puts a description in use and keeps how to look for its changes.
func (s *Service) store(ctx context.Context, catalog string, entry apicatalog.SpecEntry, watch apichange.Watch, by string) error {
	if err := s.Write(ctx, catalog, entry); err != nil {
		return fmt.Errorf("saving the API description: %w", err)
	}
	ctx = context.WithoutCancel(ctx) // the text is in use, so the rest of the change follows
	watch.SpecKey = apichange.SpecKey{CatalogID: catalog, SpecName: entry.SpecName}
	if err := (apichange.Store{DB: s.DB}).SaveSettings(ctx, watch, by); err != nil {
		return fmt.Errorf("saving how to look for changes: %w", err)
	}
	return s.signed(ctx, catalog, entry.SpecName, by)
}

// signed notes who made the state a description is in now.
func (s *Service) signed(ctx context.Context, catalog, spec, by string) error {
	if _, err := s.DB.ExecContext(ctx, `UPDATE api_catalog_specs SET changed_by = $3, changed_at = updated_at
		WHERE catalog_id = $1 AND spec_name = $2`, catalog, spec, by); err != nil {
		return fmt.Errorf("noting who changed the API description: %w", err)
	}
	return nil
}

// locked runs fn while nobody else changes the description.
func (s *Service) locked(ctx context.Context, catalog, spec string, fn func() error) error {
	return apichange.Store{DB: s.DB}.Alone(ctx, apichange.SpecKey{CatalogID: catalog, SpecName: spec}, fn)
}
