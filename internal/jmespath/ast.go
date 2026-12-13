package jmespath

// node is one part of a compiled expression.
type node interface {
	eval(r *run, current any) (any, error)
}

type (
	// identity is @, and the right side of a projection that has none.
	identity struct{}
	field    struct{ name string }
	index    struct{ at int }
	slice    struct {
		start, stop *int
		step        int
	}
	literal struct{ value any }
	// chain is left.right and left | right: right over what left gives.
	chain struct{ left, right node }
	// each is a list projection: right over every item left gives, the nulls
	// left out, for the items cond holds for when it is set.
	each struct{ left, cond, right node }
	// eachValue is an object projection: right over every value.
	eachValue struct{ left, right node }
	// flatten is left's items with those that are lists opened one level.
	flatten struct{ left node }
	list    struct{ items []node }
	object  struct {
		keys   []string
		values []node
	}
	or      struct{ left, right node }
	and     struct{ left, right node }
	not     struct{ of node }
	compare struct {
		op          kind
		left, right node
	}
	call struct {
		fn   *function
		args []node
	}
	// reference is &expression, which a function runs over each item.
	reference struct{ of node }
)

// Projection is an expression that gives one value for each item of one list
// in the data, in its order, whenever it gives as many as the list holds.
type Projection struct {
	// Path is the fields that lead to the list; empty for the data itself.
	Path []string
	// Key is the field of the result the values are in, when the expression
	// gives an object holding them beside plain fields of the data.
	Key string
	// Opens is set when an item that is itself a list is opened, and so gives
	// more than one value.
	Opens bool
}

// Projection is how the expression projects over one list, or false when it
// does not: it sorts, joins or counts, say, or holds two projections.
func (e *Expression) Projection() (Projection, bool) {
	obj, isObject := e.root.(object)
	if !isObject {
		return projected(e.root, "")
	}
	var found Projection
	ok := false
	for i, v := range obj.values {
		if _, plain := fieldPath(v); plain {
			continue
		}
		one, projects := projected(v, obj.keys[i])
		if !projects || ok {
			return Projection{}, false
		}
		found, ok = one, true
	}
	return found, ok
}

func projected(n node, key string) (Projection, bool) {
	p, ok := n.(each)
	if !ok {
		return Projection{}, false
	}
	left, opens := p.left, false
	if f, flat := left.(flatten); flat {
		left, opens = f.left, true
	}
	path, ok := fieldPath(left)
	return Projection{Path: path, Key: key, Opens: opens}, ok
}

// fieldPath is the keys of a node that only follows fields.
func fieldPath(n node) ([]string, bool) {
	switch n := n.(type) {
	case identity:
		return nil, true
	case field:
		return []string{n.name}, true
	case chain:
		left, ok := fieldPath(n.left)
		if !ok {
			return nil, false
		}
		right, ok := fieldPath(n.right)
		return append(left, right...), ok
	}
	return nil, false
}
