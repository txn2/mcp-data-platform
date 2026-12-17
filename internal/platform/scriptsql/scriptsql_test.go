package scriptsql

import (
	"testing"

	"github.com/txn2/mcp-data-platform/internal/platform/starlarkconv"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"
)

// binding is one name/value pair a test binds into a params dict.
type binding struct {
	name  string
	value any
}

// params builds a Starlark params dict, in the order given, so a test can
// express a binding the way a script would.
func params(t *testing.T, bindings ...binding) *starlark.Dict {
	t.Helper()
	d := starlark.NewDict(len(bindings))
	for _, b := range bindings {
		v, err := starlarkconv.ToStarlark(b.value)
		require.NoError(t, err)
		require.NoError(t, d.SetKey(starlark.String(b.name), v))
	}
	return d
}

// bound is shorthand for one binding.
func bound(name string, value any) binding { return binding{name: name, value: value} }

func TestBindSQL_Literals(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		args []binding
		want string
	}{
		{"string quoted", "WHERE r = :r", []binding{bound("r", "west")}, "WHERE r = 'west'"},
		{"quote doubled", "WHERE r = :r", []binding{bound("r", "o'brien")}, "WHERE r = 'o''brien'"},
		{"injection is a value", "WHERE r = :r", []binding{bound("r", "x' OR '1'='1")}, "WHERE r = 'x'' OR ''1''=''1'"},
		{"int", "LIMIT :n", []binding{bound("n", int64(5))}, "LIMIT 5"},
		{"float", "WHERE f > :f", []binding{bound("f", 1.5)}, "WHERE f > 1.5"},
		{"bool", "WHERE b = :b", []binding{bound("b", true)}, "WHERE b = TRUE"},
		{"false", "WHERE b = :b", []binding{bound("b", false)}, "WHERE b = FALSE"},
		{"none", "WHERE x IS :x", []binding{bound("x", nil)}, "WHERE x IS NULL"},
		{"list", "WHERE r IN :rs", []binding{bound("rs", []any{"a", "b"})}, "WHERE r IN ('a', 'b')"},
		{"list of ints", "WHERE n IN :ns", []binding{bound("ns", []any{int64(1), int64(2)})}, "WHERE n IN (1, 2)"},
		{"repeated placeholder", "WHERE a = :v OR b = :v", []binding{bound("v", "x")}, "WHERE a = 'x' OR b = 'x'"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Bind(tc.sql, params(t, tc.args...))
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

// TestBindSQL_SkipsNonCode is the correctness half: text that merely looks like
// a placeholder must survive untouched, or binding would silently rewrite a
// literal or a comment.
func TestBindSQL_SkipsNonCode(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		args []binding
		want string
	}{
		{"string literal", "SELECT ':r' , :r", []binding{bound("r", "x")}, "SELECT ':r' , 'x'"},
		{"escaped quote in literal", "SELECT 'it''s :r', :r", []binding{bound("r", "x")}, "SELECT 'it''s :r', 'x'"},
		{"quoted identifier", `SELECT ":r", :r`, []binding{bound("r", "x")}, `SELECT ":r", 'x'`},
		{"line comment", "-- :r\nSELECT :r", []binding{bound("r", "x")}, "-- :r\nSELECT 'x'"},
		{"block comment", "/* :r */ SELECT :r", []binding{bound("r", "x")}, "/* :r */ SELECT 'x'"},
		{"cast is not a placeholder", "SELECT x::varchar, :r", []binding{bound("r", "x")}, "SELECT x::varchar, 'x'"},
		{"bare colon", "SELECT 1 : 2", nil, "SELECT 1 : 2"},
		{"unterminated literal swallows the rest", "SELECT ':r", nil, "SELECT ':r"},
		{"unterminated comment swallows the rest", "SELECT /* :r", nil, "SELECT /* :r"},
		{"unterminated line comment", "SELECT 1 -- :r", nil, "SELECT 1 -- :r"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Bind(tc.sql, params(t, tc.args...))
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestBindSQL_Refusals(t *testing.T) {
	cases := []struct {
		name    string
		sql     string
		args    []binding
		wantErr string
	}{
		{"unbound placeholder", "WHERE r = :r", nil, "has no bound value"},
		{"unused value", "SELECT 1", []binding{bound("r", "x")}, "no :r placeholder"},
		{"empty list", "WHERE r IN :rs", []binding{bound("rs", []any{})}, "empty list"},
		{"nested list", "WHERE r IN :rs", []binding{bound("rs", []any{[]any{"a"}})}, "may not contain lists"},
		{"nul byte", "WHERE r = :r", []binding{bound("r", "a\x00b")}, "NUL byte"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Bind(tc.sql, params(t, tc.args...))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}

	t.Run("oversize list", func(t *testing.T) {
		big := make([]any, maxBindListLen+1)
		for i := range big {
			big[i] = int64(i)
		}
		_, err := Bind("WHERE n IN :ns", params(t, bound("ns", big)))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "bind limit")
	})

	t.Run("non-string key", func(t *testing.T) {
		d := starlark.NewDict(1)
		require.NoError(t, d.SetKey(starlark.MakeInt(1), starlark.String("x")))
		_, err := Bind("SELECT 1", d)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "keys must be strings")
	})

	t.Run("unbindable value", func(t *testing.T) {
		d := starlark.NewDict(1)
		require.NoError(t, d.SetKey(starlark.String("t"), starlark.Tuple{starlark.String("a")}))
		_, err := Bind("WHERE x = :t", d)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "cannot leave the script")
	})
}

func TestBindSQL_NilParams(t *testing.T) {
	got, err := Bind("SELECT 1", nil)
	require.NoError(t, err)
	assert.Equal(t, "SELECT 1", got)
}

// TestBindSQL_ATableRecordBindsAsItsName is #1948: the record register=
// hands back binds as the table's name, every part quoted so it is an
// identifier and nothing else; anything short of a registered table's record
// is refused, naming why.
func TestBindSQL_ATableRecordBindsAsItsName(t *testing.T) {
	record := map[string]any{"connection": "scratch", "query_table": "scratch.analyst.orders", "follow": true}
	got, err := Bind("SELECT count(*) FROM :t", params(t, bound("t", record)))
	require.NoError(t, err)
	assert.Equal(t, `SELECT count(*) FROM "scratch"."analyst"."orders"`, got)

	odd := map[string]any{"query_table": `scratch.x.a"b`}
	got, err = Bind("FROM :t", params(t, bound("t", odd)))
	require.NoError(t, err)
	assert.Equal(t, `FROM "scratch"."x"."a""b"`, got, "an embedded quote cannot end the identifier")

	for name, tc := range map[string]struct {
		record map[string]any
		want   string
	}{
		"a draft's preview":   {map[string]any{"connection": "scratch", "preview": true}, "a draft without allow_writes registers nothing"},
		"any other dict":      {map[string]any{"a": int64(1)}, `pass the record platform.export(..., register=...) returned`},
		"two parts":           {map[string]any{"query_table": "analyst.orders"}, "is not catalog.schema.table"},
		"an empty part":       {map[string]any{"query_table": "scratch..orders"}, "is not catalog.schema.table"},
		"a NUL in the name":   {map[string]any{"query_table": "scratch.a.b\x00"}, "is not catalog.schema.table"},
		"not a string at all": {map[string]any{"query_table": int64(3)}, `pass the record`},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Bind("FROM :t", params(t, bound("t", tc.record)))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

// TestBindSQL_InParenthesizedList is #3107: IN (:name) and IN :name bound to a
// list render the same statement, and a single value inside IN (:name) is
// unchanged.
func TestBindSQL_InParenthesizedList(t *testing.T) {
	regions := bound("rs", []any{"west", "north"})
	cases := []struct {
		name string
		sql  string
		args []binding
		want string
	}{
		{"bare", "WHERE r IN :rs", []binding{regions}, "WHERE r IN ('west', 'north')"},
		{"wrapped", "WHERE r IN (:rs)", []binding{regions}, "WHERE r IN ('west', 'north')"},
		{"wrapped with spaces", "WHERE r in ( :rs\n)", []binding{regions}, "WHERE r in ( 'west', 'north'\n)"},
		{"not in", "WHERE r NOT IN (:rs)", []binding{regions}, "WHERE r NOT IN ('west', 'north')"},
		{"single value", "WHERE r IN (:r)", []binding{bound("r", "west")}, "WHERE r IN ('west')"},
		{"one of several", "WHERE r IN (:a, :rs)", []binding{bound("a", "x"), regions}, "WHERE r IN ('x', ('west', 'north'))"},
		{"not after IN", "WHERE f((:rs))", []binding{regions}, "WHERE f((('west', 'north')))"},
		{"join word", "WHERE r JOIN (:rs)", []binding{regions}, "WHERE r JOIN (('west', 'north'))"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Bind(tc.sql, params(t, tc.args...))
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
	_, bareErr := Bind("WHERE r IN :rs", params(t, bound("rs", []any{})))
	_, wrappedErr := Bind("WHERE r IN (:rs)", params(t, bound("rs", []any{})))
	require.Error(t, bareErr)
	assert.Equal(t, bareErr, wrappedErr, "an empty list is answered the same in both forms")
}
