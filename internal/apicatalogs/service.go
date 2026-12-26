package apicatalogs

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/apichange"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/gqluse"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/undo"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

const (
	maxName        = 200
	maxVersion     = 100
	maxDescription = 2000
)

// Service reads and changes API catalogs for their pages.
type Service struct {
	DB *sql.DB
	// ByMeaning is false on a server without search by meaning.
	ByMeaning bool
	// Connections are the connections that use each catalog, by its id: the
	// stored ones, those of the configuration file and the portal's own.
	Connections func(ctx context.Context) (map[string][]apicatalog.UsingConnection, error)
	// Prepare checks a description and counts its operations, Write puts it in
	// use, and Saved does what follows a save that Write did not make.
	Prepare func(*apicatalog.SpecEntry) error
	Write   func(ctx context.Context, catalog string, spec apicatalog.SpecEntry) error
	Saved   func(ctx context.Context, catalog string, specs ...string)
	// Fetch opens a web address by the rules of every fetch of a description.
	Fetch func(ctx context.Context, url string, opts apicatalog.FetchOptions) (*apicatalog.FetchResult, error)
	Steps *undo.Steps
}

func (s *Service) usage() apichange.Usage { return apichange.Usage{DB: s.DB} }
func (s *Service) graphql() gqluse.Reader { return gqluse.Reader{DB: s.DB} }

// RefusedError is a change that was not made, in words for the person.
type RefusedError struct {
	Status int
	// Field is the field the words belong to, empty for none.
	Field, Text string
}

func (e *RefusedError) Error() string { return e.Text }

func refuse(status int, field, format string, args ...any) error {
	return &RefusedError{Status: status, Field: field, Text: fmt.Sprintf(format, args...)}
}

var (
	errGone    = &RefusedError{Status: http.StatusNotFound, Text: "API catalog not found. It may have been deleted, or the link is incorrect."}
	errNoSpec  = &RefusedError{Status: http.StatusNotFound, Text: "API description not found. It may have been deleted, or the link is incorrect."}
	errBuiltIn = &RefusedError{
		Status: http.StatusConflict,
		Text:   "This catalog is built in and is updated automatically, so it cannot be changed.",
	}
)

// Version is another catalog of the same API.
type Version struct {
	ID          string `json:"id" example:"shop-2"`
	Version     string `json:"version,omitempty" example:"2"`
	Operations  int    `json:"operations" example:"9"`
	Connections int    `json:"connections" example:"1"`
}

// Detail is a catalog with all its page shows.
type Detail struct {
	Catalog
	APIDescriptions []Description `json:"api_descriptions"`
	// Versions are the other catalogs with the same name, the newest first.
	Versions []Version `json:"versions"`
	// Knowledge is set when pages or automations about the API are kept.
	Knowledge bool            `json:"knowledge"`
	Place     listquery.Place `json:"place"`
}

const knowledgeSQL = `SELECT EXISTS (SELECT 1 FROM api_catalog_knowledge WHERE catalog_id = $1)
	OR EXISTS (SELECT 1 FROM api_catalog_knowledge_items WHERE catalog_id = $1)`

// Detail reads one catalog and where it stands in the list req asks for.
func (s *Service) Detail(ctx context.Context, id string, req listquery.Request) (Detail, error) {
	readOwn(ctx, s.DB, []string{id})
	all, of, err := s.read(ctx)
	if err != nil {
		return Detail{}, err
	}
	out := Detail{Versions: []Version{}}
	for _, c := range all {
		if c.ID == id {
			out.Catalog = c
		}
	}
	if out.ID == "" {
		return Detail{}, errGone
	}
	out.APIDescriptions = append([]Description{}, of[id]...)
	ofName := make([]Catalog, 0, 1)
	for _, c := range all {
		if c.ID != id && strings.EqualFold(c.Name, out.Name) {
			ofName = append(ofName, c)
		}
	}
	sortVersions(ofName)
	for _, c := range ofName {
		out.Versions = append(out.Versions, Version{ID: c.ID, Version: c.Version, Operations: c.Operations, Connections: len(c.Connections)})
	}
	out.Place = s.catalogs().Place(all, req, func(c Catalog) string { return c.ID }, id)
	if err := s.DB.QueryRowContext(ctx, knowledgeSQL, id).Scan(&out.Knowledge); err != nil {
		return Detail{}, fmt.Errorf("reading whether there is knowledge about the API: %w", err)
	}
	return out, nil
}

// Edit is a change to what a catalog is called; nil leaves a field as it is.
type Edit struct {
	Name        *string `json:"name,omitempty" example:"Shop"`
	Version     *string `json:"version,omitempty" example:"3"`
	Description *string `json:"description,omitempty"`
}

// Edit changes a catalog.
func (s *Service) Edit(ctx context.Context, id string, in Edit, by string) error {
	if apicatalog.BuiltIn(id) {
		return errBuiltIn
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("changing the catalog: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockNames(ctx, tx); err != nil {
		return err
	}
	was, err := unchanged(ctx, tx, id)
	if err != nil {
		return err
	}
	next := in.of(was)
	if err := check(was, next); err != nil {
		return err
	}
	if err := renamable(ctx, tx, id, was, next); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE api_catalogs SET display_name = $2, version = $3, description = $4, changed_by = $5,
		name = CASE WHEN display_name = $2 THEN name ELSE $2 END, updated_at = NOW(), changed_at = NOW() WHERE id = $1`,
		id, next.DisplayName, next.Version, next.Description, by); err != nil {
		return taken(err, next.DisplayName, next.Version)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("changing the catalog: %w", err)
	}
	s.Saved(ctx, id)
	return nil
}

// unchanged locks the catalog and reads it, when it is still the one the person
// saw.
func unchanged(ctx context.Context, tx *sql.Tx, id string) (apicatalog.Catalog, error) {
	var was apicatalog.Catalog
	var changed sql.NullTime
	var by string
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(NULLIF(display_name, ''), name), version, description, updated_at, changed_by, changed_at
		FROM api_catalogs WHERE id = $1 FOR UPDATE`, id).Scan(&was.DisplayName, &was.Version, &was.Description, &was.UpdatedAt, &by, &changed)
	if errors.Is(err, sql.ErrNoRows) {
		return was, errGone
	}
	if err != nil {
		return was, fmt.Errorf("reading the catalog: %w", err)
	}
	return was, basedon.Check(ctx, catalogRevision(was.UpdatedAt), author(by, changed, was.UpdatedAt), was.UpdatedAt)
}

// renamable refuses a new name and version that another catalog has.
func renamable(ctx context.Context, tx *sql.Tx, id string, was, next apicatalog.Catalog) error {
	if strings.EqualFold(next.DisplayName, was.DisplayName) && next.Version == was.Version {
		return nil
	}
	return free(ctx, tx, next.DisplayName, next.Version, id)
}

// of is was with the edit made.
func (in Edit) of(was apicatalog.Catalog) apicatalog.Catalog {
	next := was
	for field, value := range map[*string]*string{&next.DisplayName: in.Name, &next.Version: in.Version, &next.Description: in.Description} {
		if value != nil {
			*field = strings.TrimSpace(*value)
		}
	}
	return next
}

// author is who made the state of a row, "" when a writer that does not say
// changed it after them.
func author(by string, at sql.NullTime, updated time.Time) string {
	if at.Valid && at.Time.Equal(updated) {
		return by
	}
	return ""
}

// check refuses a text over its limit, unless it was there before.
func check(was, next apicatalog.Catalog) error {
	switch {
	case next.DisplayName == "":
		return refuse(http.StatusBadRequest, "name", "Enter a name.")
	case over(was.DisplayName, next.DisplayName, maxName):
		return refuse(http.StatusBadRequest, "name", "The name can have up to %d characters.", maxName)
	case over(was.Version, next.Version, maxVersion):
		return refuse(http.StatusBadRequest, "version", "The version can have up to %d characters.", maxVersion)
	case over(was.Description, next.Description, maxDescription):
		return refuse(http.StatusBadRequest, "description", "The description can have up to %s characters.", "2,000")
	}
	return nil
}

func over(was, next string, most int) bool { return was != next && utf8.RuneCountInString(next) > most }

// lockNames keeps a second change of names out until this one is done.
func lockNames(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('api_catalogs.names'))`); err != nil {
		return fmt.Errorf("waiting for another change to the catalogs: %w", err)
	}
	return nil
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// free refuses a name and version another catalog than except has.
func free(ctx context.Context, on querier, name, version, except string) error {
	var found bool
	if err := on.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM api_catalogs WHERE id <> $3 AND version = $2
		AND (lower(COALESCE(NULLIF(display_name, ''), name)) = lower($1) OR name = $1))`, name, version, except).Scan(&found); err != nil {
		return fmt.Errorf("looking for the name: %w", err)
	}
	if found {
		return nameTaken(name, version)
	}
	return nil
}

func nameTaken(name, version string) error {
	if version == "" {
		return refuse(http.StatusConflict, "version", "A catalog named “%s” without a version already exists. Enter a version.", name)
	}
	return refuse(http.StatusConflict, "version", "“%s” already has a version %s. Enter another version.", name, version)
}

// Names is whether a new or changed catalog can have a name, a version and an
// ID, and the ID to propose.
type Names struct {
	Available bool `json:"available"`
	// Field is what Reason belongs to: name, version or id.
	Field  string `json:"field,omitempty" example:"version" enums:"name,version,id"`
	Reason string `json:"reason,omitempty"`
	// Versions is how many catalogs with this name there are already.
	Versions int `json:"versions" example:"2"`
	// ID is the ID to propose, one that no catalog has.
	ID string `json:"id" example:"shop-4"`
}

// Names answers for a catalog with the ID except, or a new one without it. An
// empty id is not judged.
func (s *Service) Names(ctx context.Context, name, version, id, except string) (Names, error) {
	name, version, id = strings.TrimSpace(name), strings.TrimSpace(version), strings.TrimSpace(id)
	var out Names
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM api_catalogs WHERE id <> $2
		AND lower(COALESCE(NULLIF(display_name, ''), name)) = lower($1)`, name, except).Scan(&out.Versions); err != nil {
		return out, fmt.Errorf("counting the versions: %w", err)
	}
	var err error
	if out.ID, err = s.propose(ctx, name, version); err != nil {
		return out, err
	}
	err = check(apicatalog.Catalog{}, apicatalog.Catalog{DisplayName: name, Version: version})
	if err == nil {
		err = free(ctx, s.DB, name, version, except)
	}
	if err == nil && id != "" {
		err = s.idFree(ctx, id)
	}
	if no, ok := errors.AsType[*RefusedError](err); ok {
		out.Field, out.Reason = no.Field, no.Text
		return out, nil
	}
	out.Available = err == nil
	return out, err
}

func (s *Service) idFree(ctx context.Context, id string) error {
	if apicatalog.ValidateID(id) != nil {
		return refuse(http.StatusBadRequest, "id",
			"Use lowercase letters, numbers and hyphens, up to 100 characters. The ID must begin and end with a letter or number.")
	}
	var found bool
	if err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM api_catalogs WHERE id = $1)`, id).Scan(&found); err != nil {
		return fmt.Errorf("looking for the ID: %w", err)
	}
	if found || apicatalog.BuiltIn(id) {
		return errIDTaken
	}
	return nil
}

var errIDTaken = &RefusedError{Status: http.StatusConflict, Field: "id", Text: "Another catalog already uses this ID. Enter another ID."}

// propose is an ID made of the name and the version that no catalog has.
func (s *Service) propose(ctx context.Context, name, version string) (string, error) {
	const room, tries = 94, 50
	base := slug(strings.TrimSpace(name + " " + version))
	if len(base) > room {
		base = strings.TrimRight(base[:room], "-")
	}
	base = cmp.Or(base, "api")
	for n := 1; n <= tries; n++ {
		id := base
		if n > 1 {
			id = fmt.Sprintf("%s-%d", base, n)
		}
		err := s.idFree(ctx, id)
		if err == nil {
			return id, nil
		}
		if _, ok := errors.AsType[*RefusedError](err); !ok {
			return "", err
		}
	}
	return "", nil
}

func slug(text string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			_, _ = b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			_ = b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}
