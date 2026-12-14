package jmespath

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const shop = `{
  "total": 3, "big": 12345678901234567890, "empty": [], "none": null, "a.b": 1,
  "owner": {"name": "Ana", "city": "Lima"},
  "orders": [
    {"id": 1, "state": "open", "price": 9.5, "tags": ["new", "gift"], "to": {"city": "Lima"}},
    {"id": 2, "state": "paid", "price": 20, "tags": [], "to": {"city": "Quito"}},
    {"id": 3, "state": "open", "price": 4, "tags": ["late"], "to": null}
  ],
  "grid": [[1, 2], [3, [4]], 5]
}`

func run1(t *testing.T, expr, data string, limits Limits) (result any, size int64, err error) {
	t.Helper()
	e, err := Compile(expr)
	if err != nil {
		t.Fatalf("%s does not compile: %v", expr, err)
	}
	if e.String() != expr {
		t.Errorf("String = %q; want %q", e.String(), expr)
	}
	v, err := Decode([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return e.Search(context.Background(), v, limits)
}

func TestSearch(t *testing.T) {
	for expr, want := range map[string]string{
		// Fields, indexes, slices.
		"total": "3", "@.total": "3", "owner.city": `"Lima"`, "missing": "null", "missing.deeper": "null", "total.x": "null",
		`"a.b"`: "1", `"a\u002eb"`: "1", "big": "12345678901234567890",
		"orders[0].id": "1", "orders[-1].id": "3", "orders[9]": "null", "orders[-9]": "null", "owner[0]": "null",
		"orders[1:].id": "[2,3]", "orders[:2].id": "[1,2]", "orders[::-1].id": "[3,2,1]", "orders[::2].id": "[1,3]",
		"orders[-2:].id": "[2,3]", "orders[5:]": "[]", "orders[2:0:-1].id": "[3,2]", "orders[0:9223372036854775807:9223372036854775807].id": "[1]",
		"orders[::-9223372036854775808].id": "[3]", "owner[1:]": "null", "grid[0][1]": "2", "orders[ 0 ].id": "1",
		// Projections.
		"orders[*].id": "[1,2,3]", "orders[].id": "[1,2,3]", "orders[*].to.city": `["Lima","Quito"]`, "orders[*]": "", "empty[*].x": "[]",
		"owner[*]": "null", "owner.*": `["Lima","Ana"]`, "total.*": "null", "orders[*].tags[0]": `["new","late"]`,
		"orders[*].tags[]": `["new","gift","late"]`, "orders[].tags | [0]": `["new","gift"]`, "orders[*].tags | [0]": `["new","gift"]`,
		"grid[]": "[1,2,3,[4],5]", "grid[][]": "[1,2,3,4,5]", "owner[]": "null", "*.city": `["Lima"]`,
		"orders[*].{id: id, city: to.city}": `[{"city":"Lima","id":1},{"city":"Quito","id":2},{"city":null,"id":3}]`,
		"orders[].[id, state]":              `[[1,"open"],[2,"paid"],[3,"open"]]`, "owner.[name, city]": `["Ana","Lima"]`,
		"none.[a]": "null", "none.{a: a}": "null", "[total, owner.name]": `[3,"Ana"]`, "{n: total, \"two words\": owner.name}": `{"n":3,"two words":"Ana"}`,
		// Filters and comparisons.
		"orders[?state == 'open'].id": "[1,3]", "orders[?price > `5`].id": "[1,2]", "orders[?price >= `9.5` && state != 'paid'].id": "[1]",
		"orders[?price < `5` || id == `2`].id": "[2,3]", "orders[?!(state == 'open')].id": "[2]", "orders[?tags].id": "[1,3]",
		"orders[?to.city == 'Lima'] | [0].id": "1", "orders[?price <= `4`].tags[]": `["late"]`, "owner[?name]": "null",
		"orders[?contains(tags, 'gift')].id": "[1]", "orders[?tags][].tags[]": `["new","gift","late"]`,
		"'a' < 'b'": "null", "`1` == `1.0`": "true", "owner == {name: 'Ana', city: 'Lima'}": "true", "owner == {name: 'Ana', town: 'Lima'}": "false",
		"owner == {name: 'Ana', city: 'Cusco'}": "false", "owner == `{}`": "false", "grid[0] == `[1, 2]`": "true", "grid[0] == `[1, 3]`": "false", "grid[0] == `[1]`": "false",
		"big == `12345678901234567891`": "true", "`9007199254740993` == `9007199254740992`": "false", "`9007199254740993` > `9007199254740992`": "true",
		"none == `null`": "true", "`true` != `false`": "true", "total == '3'": "false",
		// Or, and, not, pipes, literals.
		"missing || total": "3", "empty || owner.name": `"Ana"`, "total && owner.name": `"Ana"`, "missing && total": "null", "!total": "false", "!empty": "true", "!`false`": "true", "!''": "true", "!owner": "false",
		"(missing || owner).city": `"Lima"`, "`{\"a\": [1, 2]}`.a[1]": "2", "'it\\'s'": `"it's"`, `'a\\b'`: `"a\\b"`, `'a\nb'`: `"a\\nb"`, "`\"a\\`b\"`": "\"a`b\"",
		"total == `3` && 'yes' || 'no'": `"yes"`,
		// Functions.
		"abs(`-2`)": "2", "ceil(`1.2`)": "2", "floor(`1.8`)": "1", "floor(big)": "12345678901234567890",
		"avg(orders[].price)": "11.166666666666666", "avg(empty)": "null", "sum(orders[].id)": "6", "sum(empty)": "0",
		"contains('abc', 'b')": "true", "contains(`[1, 2]`, `2`)": "true", "contains(`[1]`, `2`)": "false",
		"starts_with('abc', 'ab')": "true", "ends_with('abc', 'ab')": "false", "join(', ', orders[0].tags)": `"new, gift"`, "join('-', empty)": `""`,
		"keys(owner)": `["city","name"]`, "values(owner)": `["Lima","Ana"]`, "length(orders)": "3", "length('añb')": "3", "length(owner)": "2",
		"map(&to.city, orders)": `["Lima","Quito",null]`, "max(orders[].price)": "20", "min(orders[].state)": `"open"`, "max(empty)": "null",
		"max_by(orders, &price).id": "2", "min_by(orders, &price).id": "3", "merge(owner, {city: 'Cusco'})": `{"city":"Cusco","name":"Ana"}`,
		"not_null(missing, none, total)": "3", "not_null(missing)": "null", "reverse(orders[].id)": "[3,2,1]", "reverse('añb')": `"bña"`,
		"sort(orders[].price)": "[4,9.5,20]", "sort(orders[].state)": `["open","open","paid"]`, "sort_by(orders, &price)[].id": "[3,1,2]", "sort_by(orders, &state)[].id": "[1,3,2]",
		"to_array(total)": "[3]", "to_array(empty)": "[]", "to_number('3.5')": "3.5", "to_number('x')": "null", "to_number('\"3\"')": "null", "to_number(owner)": "null", "to_number(total)": "3",
		"to_string(owner)": `"{\"city\":\"Lima\",\"name\":\"Ana\"}"`, "to_string('<a>')": `"<a>"`, "type(none)": `"null"`, "type(`true`)": `"boolean"`, "type(owner)": `"object"`, "type(empty)": `"array"`, "type('')": `"string"`, "type(total)": `"number"`,
		"owner.keys(@)": `["city","name"]`, "orders[].id.to_string(@)": `["1","2","3"]`,
	} {
		got, size, err := run1(t, expr, shop, Limits{})
		if err != nil {
			t.Errorf("%s: %v", expr, err)
			continue
		}
		raw, err := Encode(got)
		if err != nil {
			t.Fatal(err)
		}
		if want != "" && string(raw) != want {
			t.Errorf("%s = %s; want %s", expr, raw, want)
		}
		if size != int64(len(raw)) {
			t.Errorf("%s: size %d; want the %d bytes it is written as", expr, size, len(raw))
		}
	}
}

func TestSearch_SizeCountsEscapes(t *testing.T) {
	text := "a\"\\\n\r\t\b\f\x01<>&é\u2028\u2029"
	e, err := Compile("@")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []any{text, map[string]any{text: 1.5}, []any{nil, true, 1e300}} {
		raw, _ := Encode(v)
		if _, size, err := e.Search(context.Background(), v, Limits{}); err != nil || size != int64(len(raw)) {
			t.Errorf("%s: size %d, err %v; want %d", raw, size, err, len(raw))
		}
	}
}

func TestCompile_Refusals(t *testing.T) {
	for expr, want := range map[string]string{
		"": "an empty expression", "  ": "an empty expression", strings.Repeat("a", MaxLength+1): "longer than 4096 characters",
		"a.": "expected a name", "a..b": "expected a name", "a b": `unexpected "b"`, "a[": "in brackets", "[": "the expression ends", "a[0": "a closing ]", "a[*": "a closing ]", "a[0:1": "after a slice", "a[0:1:2:3]": "after a slice",
		"a[::0]": "a step of 0", "a[b]": "in brackets", "[a": "a , or a closing ]", "{a}": "a : after the name", "{a: b": "a , or a closing }", "{'a': b}": "expected a name for the value", "{a:}": "unexpected",
		"a[?b": "a closing ]", "a[?]": "unexpected", "(a": "a closing )", "a)": "unexpected", "a ||": "the expression ends", "!": "the expression ends", "'a' 'b'": "unexpected literal",
		"a = b": "written ==", "a # b": "unexpected character '#'", "'a": "a string that is not closed", "\"a": "a quoted name that is not closed", "`a": "a literal that is not closed", "`a`": "is not JSON", "`1 2`": "is not JSON", "\"\\q\"": "is not a JSON string",
		"-": "is not a whole number", "a[99999999999999999999]": "is not a whole number", "&a": "unexpected", "1": "unexpected",
		"nope(a)": "there is no function nope()", "\"length\"(a)": "is not quoted", "length()": "takes 1 argument, not 0", "length(a, b)": "takes 1 argument, not 2", "join('a')": "takes 2 arguments, not 1", "merge()": "takes 1 arguments or more",
		"length(a": "a , or a closing )", "length(&a)": "takes a value", "map(a, b)": "takes an expression", "sort_by(a, b)": "argument 2",
		strings.Repeat("(", 101) + "a" + strings.Repeat(")", 101): "nested more than 100 deep", strings.Repeat("(", MaxLength): "nested more than 100 deep", strings.Repeat("!", MaxLength): "nested more than 100 deep", strings.Repeat("[", MaxLength): "nested more than 100 deep", strings.Repeat("a[?", 1000): "nested more than 100 deep",
	} {
		_, err := Compile(expr)
		var syntax *SyntaxError
		if err == nil || !errors.As(err, &syntax) || !strings.Contains(err.Error(), want) {
			t.Errorf("%.40s: err = %v; want %q", expr, err, want)
		}
		if err != nil && len(err.Error()) > 400 {
			t.Errorf("%.40s: an error of %d characters", expr, len(err.Error()))
		}
	}
}

// An error on the data's own types names the types, and never a value.
func TestSearch_ErrorsHoldNoValue(t *testing.T) {
	data := `{"secret": "hunter2-value", "list": ["hunter2-value", 7], "objects": [{"k": "hunter2-value"}, {"k": null}], "huge": [1e308, 1e308]}`
	for expr, want := range map[string]string{
		"abs(secret)": "takes number as argument 1, not string", "sum(list)": "one holding string", "avg(list)": "one holding string", "join('', list)": "one holding number",
		"sort(list)": "all of one type, not number", "sort_by(objects, &k)": "not null", "max(list)": "not number", "max_by(objects, &k)": "not null", "keys(secret)": "takes object", "contains(secret, `1`)": "not number",
		"length(`1`)": "string or array or object", "sum(huge)": "not a number JSON holds", "map(&abs(@), list)": "not string", "list[?abs(@) > `1`]": "not string", "list[*].abs(@)": "not string",
		"*.abs(@)": "not", "[abs(secret)]": "not string", "{a: abs(secret)}": "not string", "abs(secret) || `1`": "not string", "`1` || abs(secret)": "", "`1` && abs(secret)": "not string", "!abs(secret)": "not string",
		"abs(secret) == `1`": "not string", "`1` == abs(secret)": "not string", "abs(secret)[]": "not string", "abs(secret)[*]": "not string", "abs(secret).*": "not string", "abs(secret).a": "not string", "merge(secret)": "takes object", "merge(`{}`, secret)": "argument 2",
	} {
		got, _, err := run1(t, expr, data, Limits{})
		if want == "" {
			if err != nil {
				t.Errorf("%s: %v", expr, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s = %v, err %v; want %q", expr, got, err, want)
			continue
		}
		if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: the error holds a value: %v", expr, err)
		}
	}
}

// Expressions written to cost far more than they are long stop at a limit:
// each of these, run without one, takes gigabytes or hours.
func TestSearch_HostileExpressionsStop(t *testing.T) {
	numbers := make([]string, 2000)
	for i := range numbers {
		numbers[i] = fmt.Sprintf(`"%s%d"`, strings.Repeat("x", 200), i)
	}
	data := "[" + strings.Join(numbers, ",") + "]"
	nest := strings.Repeat
	for name, expr := range map[string]string{
		"doubling a list":           "@" + nest(" | [@,@][]", 60),
		"doubling by sharing":       "@" + nest(" | [@,@]", 60),
		"doubling an object":        "@" + nest(" | {a:@,b:@}", 60),
		"doubling text":             "'abcdefgh'" + nest(" | [@,@] | join('',@)", 60),
		"text of shared values":     "@" + nest(" | [@,@]", 40) + " | to_string(@)",
		"equality of shared values": "[@" + nest(" | [@,@]", 30) + ", @" + nest(" | [@,@]", 30) + "] | [0] == [1]",
		"a filter in a filter":      "@[?length(@) > `0`] | map(&length(@), @) | [@,@,@,@,@,@,@,@][] " + nest(" | [@,@,@,@][]", 10),
		"parsing text as a number":  "[@[0]" + nest(" | [@,@][]", 14) + "] | [0][].to_number(@)",
		"reading a long number":     "`" + nest("7", 3500) + "` | [@,@]" + nest(" | [@,@][]", 12) + " | sum(@)",
		"ordering a long number":    "`" + nest("7", 3500) + "` | [@,@]" + nest(" | [@,@][]", 12) + " | sort(@)",
		"sorting copies":            "@" + nest(" | [@,@][]", 12) + " | sort(@)",
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := run1(t, expr, data, Limits{Steps: 3_000_000, Memory: 16 << 20, Result: 1 << 20})
			if !errors.Is(err, ErrLimit) {
				t.Errorf("err = %v; want it stopped at a limit", err)
			}
		})
	}
}

// Every place a run builds or reads stops at the limit, not only the ones a
// short expression reaches: each expression is run under every smaller budget.
func TestSearch_EveryStepIsCharged(t *testing.T) {
	for _, expr := range []string{
		"orders[*].{id: id, t: tags[]} | sort_by(@, &id)", "owner.* | join('', @)", "merge(owner, owner) | [keys(@), values(@)]",
		"map(&to_string(@), orders) | reverse(@)", "orders[::-1] | [max_by(@, &price), min_by(@, &state)]", "orders[?tags == `[\"late\"]` || contains(tags, 'new')].to_array(id)",
		"reverse(owner.name) == 'anA' && owner == owner && orders == orders", "[sum(orders[].price), avg(orders[].id), length(owner.name)]", "starts_with(owner.name, 'A') && `1` < `2` && `1` <= `2` && `1` > `2` || `1` >= `2`",
		"grid[][] | [not_null(@), abs(`1`), type(@)]", "!missing || none.[a]",
	} {
		e, err := Compile(expr)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := Decode([]byte(shop))
		measured := &run{ctx: context.Background(), limits: withDefaults(Limits{})}
		v, err := e.root.eval(measured, data)
		if err != nil {
			t.Fatalf("%s: %v", expr, err)
		}
		if _, err := measured.measure(v, DefaultResult, "a result"); err != nil {
			t.Fatal(err)
		}
		for steps := 1; steps < measured.steps; steps++ {
			if _, _, err := e.Search(context.Background(), data, Limits{Steps: steps}); !errors.Is(err, ErrLimit) {
				t.Fatalf("%s under %d of its %d steps: err = %v", expr, steps, measured.steps, err)
			}
		}
		for memory := int64(1); memory < measured.memory; memory++ {
			if _, _, err := e.Search(context.Background(), data, Limits{Memory: memory}); !errors.Is(err, ErrLimit) {
				t.Fatalf("%s under %d of its %d bytes: err = %v", expr, memory, measured.memory, err)
			}
		}
	}
}

func TestSearch_StopsWithItsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	items := make([]any, checkEvery)
	e, err := Compile("[*]")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.Search(ctx, items, Limits{}); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v; want the context's", err)
	}
}

func TestSearch_LeavesTheDataAlone(t *testing.T) {
	data, _ := Decode([]byte(shop))
	for _, expr := range []string{"sort_by(orders, &price)", "reverse(orders)", "merge(owner, {name: 'x'})", "orders[].tags[]", "to_array(orders) | reverse(@)"} {
		e, err := Compile(expr)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := e.Search(context.Background(), data, Limits{}); err != nil {
			t.Fatal(err)
		}
		if again, _ := Decode([]byte(shop)); !reflect.DeepEqual(data, again) {
			t.Fatalf("%s changed the data", expr)
		}
	}
}

func TestEncode_RefusesWhatJSONCannotHold(t *testing.T) {
	if raw, err := Encode(make(chan int)); err == nil {
		t.Errorf("= %s; want it refused", raw)
	}
}

func TestDecode(t *testing.T) {
	for _, bad := range []string{"", "{", "1 2", `{"a":1}x`} {
		if v, err := Decode([]byte(bad)); err == nil {
			t.Errorf("%q = %v; want it refused", bad, v)
		}
	}
}

func TestNumbersThatAreFloats(t *testing.T) {
	// A value encoding/json decoded without UseNumber holds float64s.
	e, err := Compile("[a == b, a < `2`, sum([a, b])]")
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := e.Search(context.Background(), map[string]any{"a": 1.5, "b": 1.5}, Limits{})
	if raw, _ := Encode(got); err != nil || string(raw) != "[true,true,3]" {
		t.Errorf("= %s, %v", raw, err)
	}
}

func TestReferenceIsNotAValue(t *testing.T) {
	if _, err := (reference{}).eval(nil, nil); err == nil {
		t.Error("a reference was evaluated")
	}
}

func TestProjection(t *testing.T) {
	for expr, want := range map[string]*Projection{
		"rows[].{n: name}": {Path: []string{"rows"}, Opens: true}, "rows[*].name": {Path: []string{"rows"}}, "a.b[?x].y": {Path: []string{"a", "b"}},
		"[].name": {Opens: true}, "@[*]": {}, "{rows: data.rows[].id, total: total}": {Path: []string{"data", "rows"}, Key: "rows", Opens: true},
		"rows": nil, "rows[:5].name": nil, "sort_by(rows, &n)[].n": nil, "rows[].n | [0]": nil, "{a: a[].x, b: b[].x}": nil, "{a: a}": nil, "{a: length(a), b: b[].x}": nil, "a[0].b[].c": nil, "rows[0][].x": nil,
	} {
		e, err := Compile(expr)
		if err != nil {
			t.Fatal(err)
		}
		got, ok := e.Projection()
		if ok != (want != nil) || ok && !reflect.DeepEqual(got, *want) {
			t.Errorf("%s = %+v, %v; want %+v", expr, got, ok, want)
		}
	}
}
