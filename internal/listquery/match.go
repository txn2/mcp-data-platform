package listquery

import (
	"fmt"
	"slices"
	"strings"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/pkg/user"
)

// Owner is the person a thing belongs to, or who made it, as a search among the
// things finds them: by the name, or by the address as far as its @. What
// follows is the same for everybody of one company, so it is compared only for
// a word that has an @ itself.
//
// For a list in memory the fields hold the values, and for one in the database
// the expressions that read them. A list of people compares the whole address,
// and names it among its texts.
type Owner struct {
	Address string
	// Name may be the address again for somebody without a name, or the id of a
	// caller, such as an API key, who may have no address. Left empty in a list
	// in the database, it is read from the directory of people.
	Name string
}

const at = "@"

// has reports whether a word in small letters finds the owner.
func (o Owner) has(word string) bool {
	return slices.ContainsFunc([]string{o.Address, o.Name}, func(text string) bool {
		if !strings.Contains(word, at) {
			text, _, _ = strings.Cut(text, at)
		}
		return strings.Contains(strings.ToLower(text), word)
	})
}

// columns are the expressions a word is looked for in.
func (o Owner) columns() []string {
	if o.Name != "" {
		return []string{o.Address, o.Name}
	}
	return []string{o.Address, NameOf(o.Address)}
}

// Found reports whether every word of text is in one of the texts or finds one
// of the owners, in any letters: Owned for one thing in memory.
func Found(text string, owners []Owner, texts ...string) bool {
	return holdsAll(strings.Fields(strings.ToLower(text)), owners, texts)
}

// holdsAll is Found for words in small letters.
func holdsAll(words []string, owners []Owner, texts []string) bool {
	all := strings.ToLower(strings.Join(texts, "\n"))
	return !slices.ContainsFunc(words, func(w string) bool {
		return !strings.Contains(all, w) && !slices.ContainsFunc(owners, func(o Owner) bool { return o.has(w) })
	})
}

// Owned is the condition that every word of text is in one of the columns or
// finds one of the owners, in any letters. A percent sign and an underscore
// stand for themselves.
func Owned(text string, owners []Owner, columns ...string) sq.Sqlizer {
	whole, before := slices.Clone(columns), slices.Clone(columns)
	for _, o := range owners {
		for _, column := range o.columns() {
			whole = append(whole, column)
			before = append(before, "split_part("+column+", '"+at+"', 1)")
		}
	}
	words := strings.Fields(text)
	and := make(sq.And, 0, len(words))
	for _, w := range words {
		in := before
		if strings.Contains(w, at) {
			in = whole
		}
		and = append(and, sq.Expr("concat_ws(E'\\n', "+strings.Join(in, ", ")+") ILIKE ?", "%"+likeText.Replace(w)+"%"))
	}
	return and
}

// Contains is Owned for things nobody owns.
func Contains(text string, columns ...string) sq.Sqlizer { return Owned(text, nil, columns...) }

var likeText = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// How well the name of a thing matches what was typed, the best first. The
// portal puts the lists it searches itself in the same order (#3734).
const (
	isName = iota
	startsName
	inName
	elsewhere
	ranks
)

// typedName is what was typed as a name is written, with one space between the
// words.
func typedName(text string) string { return strings.Join(strings.Fields(text), " ") }

// rank is how well one of a thing's names matches typed, a typedName in small
// letters.
func rank(names []string, typed string) int {
	low := make([]string, len(names))
	for i, name := range names {
		low[i] = strings.ToLower(name)
	}
	all := strings.Join(low, "\n")
	switch {
	case slices.Contains(low, typed):
		return isName
	case slices.ContainsFunc(low, func(name string) bool { return strings.HasPrefix(name, typed) }):
		return startsName
	case !slices.ContainsFunc(strings.Fields(typed), func(word string) bool { return !strings.Contains(all, word) }):
		return inName
	default:
		return elsewhere
	}
}

// bestFirst is found, in the order it has, with the best matches before the
// others.
func (m Memory[T]) bestFirst(found []T, text string) []T {
	typed := strings.ToLower(typedName(text))
	var by [ranks][]T
	for _, item := range found {
		n := rank(m.Name(item), typed)
		by[n] = append(by[n], item)
	}
	found = found[:0]
	for _, same := range by {
		found = append(found, same...)
	}
	return found
}

// BestNamed is the order of the best match by name for the columns of a list in
// the database, for a statement put together outside SQL and for a second name,
// such as that of the file a table was made from.
func BestNamed(text string, names ...string) sq.Sqlizer {
	typed := typedName(text)
	low, starts := make([]string, len(names)), make(sq.Or, len(names))
	for i, name := range names {
		low[i] = "lower(" + name + ")"
		starts[i] = sq.Expr("starts_with("+low[i]+", lower(?))", typed)
	}
	order := fmt.Sprintf("CASE WHEN lower(?) = ANY(ARRAY[%s]) THEN %d WHEN ? THEN %d WHEN ? THEN %d ELSE %d END",
		strings.Join(low, ", "), isName, startsName, inName, elsewhere)
	return sq.Expr(order, typed, starts, Contains(text, names...))
}

// bestFirst is q with the best matches of text first.
func (l SQL) bestFirst(q sq.SelectBuilder, text string) sq.SelectBuilder {
	if len(l.Named) > 0 {
		q = q.OrderByClause(BestNamed(text, l.Named...))
	}
	if l.Best == nil {
		return q
	}
	if by := l.Best(text); by != nil {
		q = q.OrderByClause(by)
	}
	return q
}

// ByName is the order of a list by the person whose address column holds: by
// the name the pages show, first name first, or the address of somebody the
// directory has no name for.
func ByName(column string) string { return "lower(" + NameOf(column) + ")" }

// NameOf is the name the pages show of the person whose address column holds,
// as user.Shown writes it: an address the platform made for somebody whose own
// is not confirmed is never the name.
func NameOf(column string) string {
	name := "(SELECT NULLIF(TRIM(named.first_name || ' ' || named.last_name), '') FROM users named WHERE named.email = " +
		"COALESCE((SELECT other.email FROM user_aliases other WHERE other.alias = lower(" + column + ")), lower(" + column + ")))"
	return "CASE WHEN lower(" + column + ") LIKE '%@" + user.UnconfirmedDomain + "' THEN " +
		"COALESCE(" + name + ", 'Someone') || ' (address not confirmed)' ELSE COALESCE(" + name + ", " + column + ") END"
}
