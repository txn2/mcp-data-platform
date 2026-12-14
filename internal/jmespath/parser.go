package jmespath

import (
	"fmt"
	"strings"
)

// maxDepth is how deep an expression may nest: brackets, braces, parentheses,
// and the right sides of operators.
const maxDepth = 100

// How tightly each token binds what is on its left. A token not here ends the
// expression before it.
var binding = map[kind]int{
	tPipe: 1, tOr: 2, tAnd: 3,
	tEQ: 5, tNE: 5, tLT: 5, tLTE: 5, tGT: 5, tGTE: 5,
	tFlatten: 9, tFilter: 21, tDot: 40, tLBracket: 55,
}

// The rest of the bindings the grammar is written with.
const (
	// bindStop is the loosest binding a projection goes on through.
	bindStop = 10
	bindStar = 20
	bindNot  = 45
)

// Expression is a compiled expression, safe to run from several goroutines.
type Expression struct {
	source string
	root   node
}

// String is the expression as it was written.
func (e *Expression) String() string { return e.source }

// Compile reads an expression. An unknown function, and a call with the wrong
// number of arguments, do not compile.
func Compile(expr string) (*Expression, error) {
	if strings.TrimSpace(expr) == "" {
		return nil, &SyntaxError{Expression: expr, Message: "an empty expression"}
	}
	if len(expr) > MaxLength {
		return nil, &SyntaxError{Expression: expr, At: MaxLength, Message: fmt.Sprintf("an expression longer than %d characters", MaxLength)}
	}
	lex := &lexer{src: expr}
	tokens, err := lex.tokens()
	if err != nil {
		return nil, err
	}
	p := &parser{lexer: lex, tokens: tokens}
	root, err := p.expression(0)
	if err != nil {
		return nil, err
	}
	if t := p.peek(); t.kind != tEOF {
		return nil, p.unexpected(t)
	}
	return &Expression{source: expr, root: root}, nil
}

type parser struct {
	*lexer
	tokens []token
	pos    int
	depth  int
}

func (p *parser) peek() token { return p.tokens[p.pos] }

// take returns the current token and moves past it, staying on the last.
func (p *parser) take() token {
	t := p.tokens[p.pos]
	if t.kind != tEOF {
		p.pos++
	}
	return t
}

// accept takes the current token when it is of kind k.
func (p *parser) accept(k kind) bool {
	if p.peek().kind != k {
		return false
	}
	p.take()
	return true
}

func (p *parser) expect(k kind, what string) error {
	if t := p.peek(); !p.accept(k) {
		return p.fail(t.at, "expected %s", what)
	}
	return nil
}

func (p *parser) unexpected(t token) error {
	switch t.kind {
	case tEOF:
		return p.fail(t.at, "the expression ends where a value was expected")
	case tLiteral:
		return p.fail(t.at, "unexpected literal")
	}
	return p.fail(t.at, "unexpected %q", t.text)
}

// expression reads as much as binds more tightly than least.
func (p *parser) expression(least int) (node, error) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > maxDepth {
		return nil, p.fail(p.peek().at, "an expression nested more than %d deep", maxDepth)
	}
	left, err := p.start()
	for err == nil && binding[p.peek().kind] > least {
		left, err = p.extend(left)
	}
	return left, err
}

// What an error says was missing.
const closeBracket = "a closing ]"

// start reads what an expression can begin with.
func (p *parser) start() (node, error) {
	switch t := p.take(); t.kind {
	case tLiteral:
		return literal{t.value}, nil
	case tName, tQuoted:
		return p.named(t)
	case tCurrent:
		return identity{}, nil
	case tStar:
		right, err := p.projection(bindStar)
		return eachValue{identity{}, right}, err
	case tFilter, tFlatten:
		return p.project(identity{}, t)
	case tNot:
		of, err := p.expression(bindNot)
		return not{of}, err
	default:
		return p.enclosed(t)
	}
}

// enclosed reads an expression that begins with an opening bracket.
func (p *parser) enclosed(t token) (node, error) {
	switch t.kind {
	case tLBracket:
		return p.startBracket()
	case tLBrace:
		return p.object()
	case tLParen:
		return p.group()
	default:
		return nil, p.unexpected(t)
	}
}

// named reads a field, or the function call a name with a ( after it starts.
func (p *parser) named(t token) (node, error) {
	if p.peek().kind != tLParen {
		return field{t.text}, nil
	}
	if t.kind == tQuoted {
		return nil, p.fail(t.at, "a function name is not quoted")
	}
	p.take()
	return p.call(t)
}

// group reads what is between parentheses.
func (p *parser) group() (node, error) {
	inner, err := p.expression(0)
	if err != nil {
		return nil, err
	}
	return inner, p.expect(tRParen, "a closing )")
}

// extend reads the operator after left, and its right side.
func (p *parser) extend(left node) (node, error) {
	t := p.take()
	switch t.kind {
	case tDot:
		return p.dot(left)
	case tFilter, tFlatten:
		return p.project(left, t)
	case tLBracket:
		return p.bracket(left)
	}
	right, err := p.expression(binding[t.kind])
	switch t.kind {
	case tPipe:
		return chain{left, right}, err
	case tOr:
		return or{left, right}, err
	case tAnd:
		return and{left, right}, err
	default:
		return compare{t.kind, left, right}, err
	}
}

func (p *parser) dot(left node) (node, error) {
	if p.accept(tStar) {
		right, err := p.projection(binding[tDot])
		return eachValue{left, right}, err
	}
	right, err := p.afterDot(binding[tDot])
	return chain{left, right}, err
}

// afterDot reads what may follow a dot.
func (p *parser) afterDot(least int) (node, error) {
	switch t := p.peek(); t.kind {
	case tName, tQuoted, tStar:
		return p.expression(least)
	case tLBracket:
		p.take()
		return p.list()
	case tLBrace:
		p.take()
		return p.object()
	default:
		return nil, p.fail(t.at, "expected a name, *, [ or { after a dot")
	}
}

// projection reads what a projection applies to each item: the steps that
// follow it, up to what binds more loosely.
func (p *parser) projection(least int) (node, error) {
	switch t := p.peek(); {
	case binding[t.kind] < bindStop:
		return identity{}, nil
	case t.kind == tDot:
		p.take()
		return p.afterDot(least)
	default: // [ or [?
		return p.expression(least)
	}
}

// project reads a filter or a flatten, t, over left.
func (p *parser) project(left node, t token) (node, error) {
	if t.kind == tFlatten {
		right, err := p.projection(binding[tFlatten])
		return each{left: flatten{left}, right: right}, err
	}
	cond, err := p.expression(0)
	if err != nil {
		return nil, err
	}
	if err := p.expect(tRBracket, closeBracket); err != nil {
		return nil, err
	}
	right, err := p.projection(binding[tFilter])
	return each{left: left, cond: cond, right: right}, err
}

// startBracket reads what follows a [ with nothing on its left: an index, a
// slice, [*], or a list of expressions.
func (p *parser) startBracket() (node, error) {
	switch p.peek().kind {
	case tNumber, tColon:
		return p.bracket(identity{})
	case tStar:
		if p.tokens[p.pos+1].kind == tRBracket {
			return p.bracket(identity{})
		}
	}
	return p.list()
}

// bracket reads an index, a slice or [*] over left.
func (p *parser) bracket(left node) (node, error) {
	over := left
	switch t := p.peek(); {
	case t.kind == tStar:
		p.take()
		if err := p.expect(tRBracket, closeBracket); err != nil {
			return nil, err
		}
	case t.kind == tNumber && p.tokens[p.pos+1].kind != tColon:
		p.take()
		at, _ := t.value.(int)
		return chain{left, index{at}}, p.expect(tRBracket, closeBracket)
	case t.kind == tNumber || t.kind == tColon:
		s, err := p.slice()
		if err != nil {
			return nil, err
		}
		over = chain{left, s}
	default:
		return nil, p.fail(t.at, "expected a number, a slice or * in brackets")
	}
	right, err := p.projection(bindStar)
	return each{left: over, right: right}, err
}

// slice reads start:stop:step to the closing bracket, each part optional.
func (p *parser) slice() (node, error) {
	const most = 3
	var parts [most]*int
	for i := 0; ; i++ {
		if t := p.peek(); p.accept(tNumber) {
			n, _ := t.value.(int)
			parts[i] = &n
		}
		if i == most-1 || !p.accept(tColon) {
			break
		}
	}
	at := p.peek().at
	if err := p.expect(tRBracket, "a closing ] after a slice"); err != nil {
		return nil, err
	}
	s := slice{start: parts[0], stop: parts[1], step: 1}
	if parts[2] != nil {
		s.step = *parts[2]
	}
	if s.step == 0 {
		return nil, p.fail(at, "a slice with a step of 0")
	}
	return s, nil
}

// expressions reads one or more expressions between commas, to end.
func (p *parser) expressions(end kind, what string, read func() error) error {
	for {
		if err := read(); err != nil {
			return err
		}
		if !p.accept(tComma) {
			return p.expect(end, what)
		}
	}
}

func (p *parser) list() (node, error) {
	var out list
	err := p.expressions(tRBracket, "a , or a closing ]", func() error {
		item, err := p.expression(0)
		out.items = append(out.items, item)
		return err
	})
	return out, err
}

func (p *parser) object() (node, error) {
	var out object
	err := p.expressions(tRBrace, "a , or a closing }", func() error {
		key := p.take()
		if key.kind != tName && key.kind != tQuoted {
			return p.fail(key.at, "expected a name for the value: {name: expression}")
		}
		if err := p.expect(tColon, "a : after the name"); err != nil {
			return err
		}
		value, err := p.expression(0)
		out.keys, out.values = append(out.keys, key.text), append(out.values, value)
		return err
	})
	return out, err
}

// call reads a function's arguments and holds them to what it takes.
func (p *parser) call(name token) (node, error) {
	fn, ok := functions[name.text]
	if !ok {
		return nil, p.fail(name.at, "there is no function %s()", name.text)
	}
	out := call{fn: fn}
	if !p.accept(tRParen) {
		err := p.expressions(tRParen, "a , or a closing )", func() error {
			arg, err := p.argument()
			out.args = append(out.args, arg)
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return out, p.checkArguments(name, fn, out.args)
}

func (p *parser) argument() (node, error) {
	if !p.accept(tExpref) {
		return p.expression(0)
	}
	of, err := p.expression(0)
	return reference{of}, err
}

func (p *parser) checkArguments(name token, fn *function, args []node) error {
	if len(args) < len(fn.takes) || len(args) > len(fn.takes) && !fn.variadic {
		return p.fail(name.at, "%s() takes %s, not %d", name.text, fn.count(), len(args))
	}
	for i, a := range args {
		_, isReference := a.(reference)
		if wants := fn.param(i) == isExpression; wants != isReference {
			if wants {
				return p.fail(name.at, "%s() takes an expression (&name) as argument %d", name.text, i+1)
			}
			return p.fail(name.at, "%s() takes a value, not an expression (&name), as argument %d", name.text, i+1)
		}
	}
	return nil
}
