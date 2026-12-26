package catalogcuration

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// TakenError refuses a name another definition of the kind has: in the same
// group for a term or a group, anywhere for the others. For the new name of a
// tag it is enough that tables carry it.
type TakenError struct{ Reference, Name string }

func (*TakenError) Error() string {
	return "This name is already in use. Enter another name or open the existing entry."
}

// IntoItselfError refuses moving a group into itself.
type IntoItselfError struct{}

func (IntoItselfError) Error() string {
	return "A group cannot go into itself or into a group inside it."
}

// Create is a definition to make.
type Create struct {
	Kind                      catalog.Kind
	Name, Parent, Description string
	By                        string
}

// Create makes a definition. Two terms may have one name in two groups.
func (s *Store) Create(ctx context.Context, in Create) (*catalog.Definition, error) {
	var out *catalog.Definition
	err := s.run(ctx, func(ctx context.Context) error {
		name, err := s.freeName(ctx, in.Kind, in.Name, "", in.Parent)
		if err != nil {
			return err
		}
		slug, err := s.freeSlug(ctx, in.Kind, name, "")
		if err != nil {
			return err
		}
		def, err := s.catalog.PutDefinition(ctx, catalog.DefinitionInput{Kind: in.Kind, Slug: slug, Name: name, Parent: in.Parent})
		if err != nil {
			return err
		}
		if err := s.takeKey(ctx, in.Kind, slug); err != nil {
			return err
		}
		if err := s.record(ctx, entry{id: def.ID}, ownChange{what: whatName, value: name, by: in.By}); err != nil {
			return err
		}
		if err := s.describe(ctx, def.Reference, in.Description, "", in.By); err != nil {
			return err
		}
		out, err = s.catalog.GetDefinition(ctx, catalog.KeyRef(in.Kind, slug))
		return err
	})
	return out, err
}

// describe writes what a definition means, when there is something to write.
func (s *Store) describe(ctx context.Context, reference, description, base, by string) error {
	ref, err := catalog.ParseRef(reference)
	if err != nil {
		return err
	}
	if description == "" && base == "" {
		return nil
	}
	var value json.RawMessage
	if description != "" {
		value, _ = json.Marshal(description) // a string always encodes
	}
	_, err = s.catalog.WriteAspects(ctx, []catalog.AspectEdit{{Ref: ref, Aspect: catalog.AspectDescription, Value: value, Base: base}}, by)
	return err
}

// Edit is a change of a definition. What is nil stays as it is.
type Edit struct {
	Ref                       catalog.Ref
	Name, Parent, Description *string
	// Base has the version each change began from, by name, parent and
	// description. One that is left out is not compared.
	Base map[string]string
	By   string
}

// Edit renames, moves and describes a definition, all of it or nothing.
func (s *Store) Edit(ctx context.Context, in Edit) (*catalog.Definition, error) {
	var out *catalog.Definition
	err := s.run(ctx, func(ctx context.Context) error {
		e, err := s.findOrDeclare(ctx, in.Ref, in.By)
		if err != nil {
			return err
		}
		if err := s.applyEdit(ctx, &e, in); err != nil {
			return err
		}
		ref, err := catalog.ParseRef(e.reference)
		if err != nil {
			return err
		}
		out, err = s.catalog.GetDefinition(ctx, ref)
		return err
	})
	return out, err
}

func (s *Store) applyEdit(ctx context.Context, e *entry, in Edit) error {
	group := e.parent
	// Moved first, so that the name is looked for in the group it ends in.
	if in.Parent != nil {
		if err := s.move(ctx, e, *in.Parent, in); err != nil {
			return err
		}
	}
	if in.Name != nil || in.Parent != nil {
		if err := s.rename(ctx, e, group, in); err != nil {
			return err
		}
	}
	if in.Description == nil {
		return nil
	}
	return s.setDescription(ctx, *e, strings.TrimSpace(*in.Description), in)
}

func (s *Store) setDescription(ctx context.Context, e entry, description string, in Edit) error {
	base := in.Base[string(catalog.AspectDescription)]
	if description != "" || base != "" {
		return s.describe(ctx, e.reference, description, base, in.By)
	}
	_, err := s.rewrite(ctx, rewriting{aspect: catalog.AspectDescription, ids: []string{e.id}, by: in.By},
		func(carrier) (json.RawMessage, error) { return nil, nil })
	return err
}

// findOrDeclare reads a definition, and makes the entry of a tag that is only
// on tables so far.
func (s *Store) findOrDeclare(ctx context.Context, ref catalog.Ref, by string) (entry, error) {
	e, err := s.find(ctx, ref)
	if !errors.Is(err, catalog.ErrNotFound) || ref.Kind != catalog.KindTag {
		return e, err
	}
	ids, _, err := s.carriers(ctx, entry{kind: ref.Kind, name: ref.Key}, Reach{All: true})
	if err != nil {
		return e, err
	}
	if len(ids) == 0 {
		return e, catalog.ErrNotFound
	}
	if _, err := s.catalog.PutDefinition(ctx, catalog.DefinitionInput{Kind: ref.Kind, Name: ref.Key}); err != nil {
		return e, err
	}
	if e, err = s.find(ctx, ref); err != nil {
		return e, err
	}
	return e, s.record(ctx, e, ownChange{what: whatName, value: e.name, by: by})
}

// move puts a term or a group into another group, or into none.
func (s *Store) move(ctx context.Context, e *entry, parent string, in Edit) error {
	if err := s.checkBase(ctx, *e, whatParent, in.Base[whatParent]); err != nil {
		return err
	}
	if e.kind != catalog.KindGlossaryTerm && e.kind != catalog.KindGlossaryNode {
		return fmt.Errorf("a %s is in no group: %w", e.kind, catalog.ErrInvalidDefinition)
	}
	was, err := s.referenceOf(ctx, e.parent)
	if err != nil {
		return err
	}
	var to sql.NullString
	if parent != "" {
		up, err := s.groupFor(ctx, *e, parent)
		if err != nil {
			return err
		}
		parent, to = up.reference, sql.NullString{String: up.id, Valid: true}
	}
	if was == parent {
		return nil
	}
	if err := s.exec(ctx, "moving it", `UPDATE catalog_entities SET parent_id = $2, updated_at = NOW() WHERE id = $1`, e.id, to); err != nil {
		return err
	}
	e.parent = to
	return s.record(ctx, *e, ownChange{whatParent, emptyIsNil(was), emptyIsNil(parent), in.By})
}

// groupFor reads the group that an entry is moved into.
func (s *Store) groupFor(ctx context.Context, e entry, parent string) (entry, error) {
	ref, err := catalog.ParseRef(parent)
	if err != nil || ref.Kind != catalog.KindGlossaryNode {
		return entry{}, fmt.Errorf("the group %q is not a glossary group: %w", parent, catalog.ErrInvalidDefinition)
	}
	up, err := s.find(ctx, ref)
	if err != nil {
		return entry{}, fmt.Errorf("the group: %w", err)
	}
	return up, s.refuseLoop(ctx, e, up)
}

func emptyIsNil(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func (s *Store) referenceOf(ctx context.Context, id sql.NullString) (string, error) {
	if !id.Valid {
		return "", nil
	}
	got, err := s.column(ctx, `SELECT reference FROM catalog_entities WHERE id = $1`, id.String)
	if err != nil || len(got) == 0 {
		return "", err
	}
	return got[0], nil
}

// refuseLoop refuses a group that would end inside itself.
func (s *Store) refuseLoop(ctx context.Context, e, into entry) error {
	above, err := s.column(ctx, `
		WITH RECURSIVE up AS (
		    SELECT id, parent_id FROM catalog_entities WHERE id = $1
		    UNION SELECT p.id, p.parent_id FROM catalog_entities p JOIN up ON p.id = up.parent_id
		) SELECT id::text FROM up WHERE id = $2`, into.id, e.id)
	if err != nil {
		return err
	}
	if len(above) > 0 {
		return IntoItselfError{}
	}
	return nil
}

// rename gives a definition its new name, everywhere it is used. The old name
// still finds it. A move alone comes here too: the name must be free there.
// group is the one it was in. While it stays there with its name, another one
// of that name, which came out of a deleted group, is no reason to refuse.
func (s *Store) rename(ctx context.Context, e *entry, group sql.NullString, in Edit) error {
	wanted := e.name
	if in.Name != nil {
		if err := s.checkBase(ctx, *e, whatName, in.Base[whatName]); err != nil {
			return err
		}
		wanted = *in.Name
	}
	parent, err := s.referenceOf(ctx, e.parent)
	if err != nil {
		return err
	}
	name := strings.TrimSpace(wanted)
	if e.parent != group || !strings.EqualFold(name, e.name) {
		if name, err = s.freeName(ctx, e.kind, wanted, e.id, parent); err != nil {
			return err
		}
	}
	if name == e.name {
		return nil
	}
	if err := s.refuseCarried(ctx, e.kind, name, e.name); err != nil {
		return err
	}
	slug, err := s.freeSlug(ctx, e.kind, name, e.id)
	if err != nil {
		return err
	}
	return s.setName(ctx, e, name, slug, in.By)
}

func (s *Store) setName(ctx context.Context, e *entry, name, slug, by string) error {
	was, reference := *e, e.reference
	if e.kind == catalog.KindTag {
		reference = catalog.KeyRef(catalog.KindTag, name).String()
	}
	if err := s.exec(ctx, "renaming it", `UPDATE catalog_entities SET name = $2, slug = $3, reference = $4, updated_at = NOW() WHERE id = $1`,
		e.id, name, slug, reference); err != nil {
		return err
	}
	if err := s.takeKey(ctx, e.kind, slug); err != nil {
		return err
	}
	e.name, e.slug, e.reference = name, slug, reference
	if was.slug != slug {
		if err := s.keepKey(ctx, *e, was.slug, was.reference); err != nil {
			return err
		}
	}
	if e.kind == catalog.KindTag {
		if err := s.replaceOn(ctx, was, *e, by); err != nil {
			return err
		}
	}
	return s.record(ctx, *e, ownChange{whatName, was.name, name, by})
}

// replaceOn puts a definition in the place of another one wherever that is.
func (s *Store) replaceOn(ctx context.Context, old, next entry, by string) error {
	ids, _, err := s.carriers(ctx, old, Reach{All: true})
	if err != nil {
		return err
	}
	name, was := carriedIn(old)
	_, now := carriedIn(next)
	_, err = s.rewrite(ctx, rewriting{aspect: name, ids: ids, by: by}, func(c carrier) (json.RawMessage, error) { return swap(name, c.was, was, now) })
	return err
}

// keepKey remembers what a definition was called.
func (s *Store) keepKey(ctx context.Context, e entry, key, reference string) error {
	return s.exec(ctx, "keeping the former name", `INSERT INTO catalog_former_keys (kind, key, reference, entity_id) VALUES ($1, $2, $3, $4)
		ON CONFLICT (kind, key) DO UPDATE SET reference = EXCLUDED.reference, entity_id = EXCLUDED.entity_id, since = NOW()`,
		string(e.kind), key, reference, e.id)
}

// takeKey forgets that something else was called key: it is in use again.
func (s *Store) takeKey(ctx context.Context, kind catalog.Kind, key string) error {
	return s.exec(ctx, "taking the name", `DELETE FROM catalog_former_keys WHERE kind = $1 AND key = $2`, string(kind), key)
}

// NameFree checks a name as Create and Edit do: except is the reference of the
// definition that is being renamed. It returns nil, a *TakenError or
// catalog.ErrInvalidDefinition.
func (s *Store) NameFree(ctx context.Context, kind catalog.Kind, name, parent, except string) error {
	id, own := "", ""
	if except != "" {
		ref, err := catalog.ParseRef(except)
		if err != nil {
			return err
		}
		own = ref.Key
		if def, err := s.catalog.GetDefinition(ctx, ref); err == nil {
			id, own = def.ID, def.Name
			if trimmed := strings.TrimSpace(name); def.Parent == parent && strings.EqualFold(trimmed, own) {
				return s.refuseCarried(ctx, kind, trimmed, own)
			}
		}
	}
	return s.run(ctx, func(ctx context.Context) error {
		free, err := s.freeName(ctx, kind, name, id, parent)
		if err != nil || except == "" {
			return err
		}
		return s.refuseCarried(ctx, kind, free, own)
	})
}

// carriedTags are the tags that tables and columns carry, as they spell them.
const carriedTags = `SELECT t.tag FROM catalog_aspects a JOIN catalog_entities e ON e.id = a.entity_id AND e.kind IN ('dataset', 'column')
	 CROSS JOIN LATERAL jsonb_array_elements_text(CASE jsonb_typeof(a.value) WHEN 'array' THEN a.value ELSE '[]' END) t(tag)
	 WHERE a.aspect = 'tags'`

// refuseCarried refuses renaming the tag own to a name that tables or columns
// carry, also when no definition has it: the two would be one tag from then
// on, and taking the rename back could not tell them apart. Merging says what
// it does to the tables, and asks for the reach. Tables keep a tag as it is
// spelled, so its own name in another case is free until one has it like that,
// or a definition does.
func (s *Store) refuseCarried(ctx context.Context, kind catalog.Kind, name, own string) error {
	if kind != catalog.KindTag || name == own {
		return nil
	}
	got, err := s.column(ctx, `
		SELECT name FROM catalog_entities WHERE kind = 'tag' AND name = $1
		 UNION ALL (`+carriedTags+` AND (t.tag = $1 OR NOT $2 AND lower(t.tag) = lower($1)) LIMIT 1) LIMIT 1`, name, strings.EqualFold(name, own))
	if err != nil {
		return err
	}
	if len(got) > 0 {
		return &TakenError{Reference: catalog.KeyRef(kind, got[0]).String(), Name: name}
	}
	return nil
}

// freeName is the name as it will be stored, refused when it is empty, too
// long or taken. It keeps a second change of names of the kind out until this
// one is done.
func (s *Store) freeName(ctx context.Context, kind catalog.Kind, name, exceptID, parent string) (string, error) {
	name = strings.TrimSpace(name)
	limit := catalog.MaxName
	if kind == catalog.KindTag {
		limit = catalog.MaxTag
	}
	if name == "" {
		return "", fmt.Errorf("a definition needs a name: %w", catalog.ErrInvalidDefinition)
	}
	if err := s.exec(ctx, "holding the names", `SELECT pg_advisory_xact_lock(hashtextextended('catalog names:' || $1, 0))`, string(kind)); err != nil {
		return "", err
	}
	var had string
	if exceptID != "" {
		got, err := s.column(ctx, `SELECT name FROM catalog_entities WHERE id = $1`, exceptID)
		if err != nil {
			return "", err
		}
		had = strings.Join(got, "")
	}
	if n := utf8.RuneCountInString(name); n > limit && name != had {
		return "", fmt.Errorf("the name has %d characters. It can have at most %d: %w", n, limit, catalog.ErrInvalidDefinition)
	}
	return name, s.refuseTaken(ctx, kind, name, exceptID, parent)
}

func (s *Store) refuseTaken(ctx context.Context, kind catalog.Kind, name, exceptID, parent string) error {
	inGroups := kind == catalog.KindGlossaryTerm || kind == catalog.KindGlossaryNode
	parentKey := ""
	if parent != "" {
		ref, err := catalog.ParseRef(parent)
		if err != nil {
			return err
		}
		parentKey = ref.Key
	}
	got, err := s.column(ctx, `
		SELECT e.reference FROM catalog_entities e LEFT JOIN catalog_entities p ON p.id = e.parent_id
		 WHERE e.kind = $1 AND lower(e.name) = lower($2) AND e.id::text <> $3
		   AND (NOT $4 OR ($5 = '' AND e.parent_id IS NULL) OR ($5 <> '' AND (p.reference = $6 OR p.slug = $5)))
		 LIMIT 1`, string(kind), name, exceptID, inGroups, parentKey, parent)
	if err != nil {
		return err
	}
	if len(got) > 0 {
		return &TakenError{Reference: got[0], Name: name}
	}
	return nil
}

// maxSlugTries is how many names alike get a key of their own.
const maxSlugTries = 1000

// freeSlug is the readable key of a name: a number is added when another
// definition of the kind has it, as a term of the same name in another group.
func (s *Store) freeSlug(ctx context.Context, kind catalog.Kind, name, exceptID string) (string, error) {
	if kind == catalog.KindTag {
		return name, nil
	}
	slug := catalog.Slug(name)
	if slug == "" {
		return "", fmt.Errorf("the name needs a letter or a digit: %w", catalog.ErrInvalidDefinition)
	}
	got, err := s.column(ctx, `
		SELECT c.key FROM (SELECT n, CASE n WHEN 1 THEN $2 ELSE $2 || '-' || n END AS key FROM generate_series(1, $4::int) n) c
		 WHERE NOT EXISTS (SELECT 1 FROM catalog_entities e WHERE e.kind = $1 AND e.slug = c.key AND e.id::text <> $3)
		 ORDER BY c.n LIMIT 1`, string(kind), slug, exceptID, maxSlugTries)
	if err != nil {
		return "", err
	}
	if len(got) == 0 {
		return "", &TakenError{Name: name}
	}
	return got[0], nil
}
