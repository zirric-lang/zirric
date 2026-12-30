package dap

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"

	"code.knabel.dev/zirric-lang/zirric/pkg/runtime"
	"code.knabel.dev/zirric-lang/zirric/pkg/vm"
)

// expr is an expression a debugger evaluates against a paused frame: a breakpoint's condition, a log message's placeholder, or what a client asks to evaluate.
//
// It is a small part of Zirric, read without running anything: variables and their fields and elements, literals, arithmetic, comparison and logic. Calls are left out, since a call would run the program while it is meant to be paused.
type expr interface {
	eval(env scope) (runtime.RuntimeValue, error)
}

// scope finds the variables an expression names.
type scope func(name string) (runtime.RuntimeValue, error)

// frameScope finds a name among a frame's variables, then among the module-level values of its file.
func frameScope(machine *vm.VM, frame vm.DebugFrame) scope {
	return func(name string) (runtime.RuntimeValue, error) {
		for _, group := range [][]vm.DebugVariable{frame.Locals, frame.Free} {
			for _, v := range group {
				if v.Name == name {
					return v.Value, nil
				}
			}
		}
		if frame.Source != nil {
			for _, global := range machine.DebugTable().GlobalsOf(frame.Source.File) {
				if global.Name != name {
					continue
				}
				if value, ok := machine.PeekGlobal(global.Id); ok && value != nil {
					return value, nil
				}
				// Reading it would run its initializer, which is the program running while it is paused.
				return nil, fmt.Errorf("%s is not initialized yet", name)
			}
		}
		return nil, fmt.Errorf("%s is not a variable of this frame", name)
	}
}

type literal struct{ value runtime.RuntimeValue }

type variable struct{ name string }

type field struct {
	target expr
	name   string
}

type index struct {
	target expr
	key    expr
}

type unary struct {
	op      string
	operand expr
}

type binary struct {
	op          string
	left, right expr
}

func (e literal) eval(scope) (runtime.RuntimeValue, error) { return e.value, nil }

func (e variable) eval(env scope) (runtime.RuntimeValue, error) {
	return env(e.name)
}

func (e field) eval(env scope) (runtime.RuntimeValue, error) {
	target, err := e.target.eval(env)
	if err != nil {
		return nil, err
	}
	member := target.Lookup(e.name)
	if member == nil {
		return nil, fmt.Errorf("%s has no field %s", runtime.TypeName(target), e.name)
	}
	return member, nil
}

func (e index) eval(env scope) (runtime.RuntimeValue, error) {
	target, err := e.target.eval(env)
	if err != nil {
		return nil, err
	}
	key, err := e.key.eval(env)
	if err != nil {
		return nil, err
	}
	switch target := target.(type) {
	case runtime.Array:
		i, ok := key.(runtime.Int)
		if !ok {
			return nil, fmt.Errorf("an Array is indexed by an Int, not %s", runtime.TypeName(key))
		}
		if i < 0 || int(i) >= len(target) {
			return nil, fmt.Errorf("index %d is out of bounds, length is %d", i, len(target))
		}
		return target[i], nil
	case runtime.Dict:
		for k, v := range target {
			if vm.ValuesEqual(k, key) {
				return v, nil
			}
		}
		return nil, fmt.Errorf("the Dict has no key %s", key.Inspect())
	}
	return nil, fmt.Errorf("%s cannot be indexed", runtime.TypeName(target))
}

func (e unary) eval(env scope) (runtime.RuntimeValue, error) {
	operand, err := e.operand.eval(env)
	if err != nil {
		return nil, err
	}
	switch e.op {
	case "!":
		b, ok := operand.(runtime.Bool)
		if !ok {
			return nil, fmt.Errorf("! needs a Bool, got %s", runtime.TypeName(operand))
		}
		return !b, nil
	case "-":
		switch n := operand.(type) {
		case runtime.Int:
			return -n, nil
		case runtime.Float:
			return -n, nil
		}
		return nil, fmt.Errorf("- needs a number, got %s", runtime.TypeName(operand))
	}
	return nil, fmt.Errorf("unknown operator %s", e.op)
}

func (e binary) eval(env scope) (runtime.RuntimeValue, error) {
	left, err := e.left.eval(env)
	if err != nil {
		return nil, err
	}
	// && and || stop early, so `x != nil && x.y` style guards work as they do in a program.
	if e.op == "&&" || e.op == "||" {
		l, ok := left.(runtime.Bool)
		if !ok {
			return nil, fmt.Errorf("%s needs a Bool, got %s", e.op, runtime.TypeName(left))
		}
		if bool(l) == (e.op == "||") {
			return l, nil
		}
		right, err := e.right.eval(env)
		if err != nil {
			return nil, err
		}
		r, ok := right.(runtime.Bool)
		if !ok {
			return nil, fmt.Errorf("%s needs a Bool, got %s", e.op, runtime.TypeName(right))
		}
		return r, nil
	}
	right, err := e.right.eval(env)
	if err != nil {
		return nil, err
	}
	switch e.op {
	case "==":
		return runtime.Bool(vm.ValuesEqual(left, right)), nil
	case "!=":
		return runtime.Bool(!vm.ValuesEqual(left, right)), nil
	}
	if l, ok := left.(runtime.String); ok {
		r, ok := right.(runtime.String)
		if !ok {
			return nil, fmt.Errorf("%s cannot combine a String with %s", e.op, runtime.TypeName(right))
		}
		switch e.op {
		case "+":
			return l + r, nil
		case "<":
			return runtime.Bool(l < r), nil
		case "<=":
			return runtime.Bool(l <= r), nil
		case ">":
			return runtime.Bool(l > r), nil
		case ">=":
			return runtime.Bool(l >= r), nil
		}
		return nil, fmt.Errorf("%s does not apply to a String", e.op)
	}
	if l, ok := left.(runtime.Int); ok {
		if r, ok := right.(runtime.Int); ok {
			return intOperation(e.op, l, r)
		}
	}
	l, lok := asFloat(left)
	r, rok := asFloat(right)
	if !lok || !rok {
		return nil, fmt.Errorf("%s does not apply to %s and %s", e.op, runtime.TypeName(left), runtime.TypeName(right))
	}
	switch e.op {
	case "+":
		return l + r, nil
	case "-":
		return l - r, nil
	case "*":
		return l * r, nil
	case "/":
		return l / r, nil
	case "%":
		return runtime.Float(math.Mod(float64(l), float64(r))), nil
	case "<":
		return runtime.Bool(l < r), nil
	case "<=":
		return runtime.Bool(l <= r), nil
	case ">":
		return runtime.Bool(l > r), nil
	case ">=":
		return runtime.Bool(l >= r), nil
	}
	return nil, fmt.Errorf("unknown operator %s", e.op)
}

func intOperation(op string, l, r runtime.Int) (runtime.RuntimeValue, error) {
	switch op {
	case "+":
		return l + r, nil
	case "-":
		return l - r, nil
	case "*":
		return l * r, nil
	case "/", "%":
		if r == 0 {
			return nil, fmt.Errorf("division by zero")
		}
		if op == "/" {
			return l / r, nil
		}
		return l % r, nil
	case "<":
		return runtime.Bool(l < r), nil
	case "<=":
		return runtime.Bool(l <= r), nil
	case ">":
		return runtime.Bool(l > r), nil
	case ">=":
		return runtime.Bool(l >= r), nil
	}
	return nil, fmt.Errorf("unknown operator %s", op)
}

// asFloat widens a number, so an Int and a Float can be compared.
func asFloat(value runtime.RuntimeValue) (runtime.Float, bool) {
	switch n := value.(type) {
	case runtime.Int:
		return runtime.Float(n), true
	case runtime.Float:
		return n, true
	}
	return 0, false
}

// parseExpr reads an expression, failing on anything it does not understand rather than guessing.
func parseExpr(source string) (expr, error) {
	p := &exprParser{tokens: tokenize(source)}
	if p.err != nil {
		return nil, p.err
	}
	e := p.or()
	if p.err == nil && p.peek() != "" {
		p.fail("unexpected %q", p.peek())
	}
	if p.err != nil {
		return nil, p.err
	}
	return e, nil
}

type exprParser struct {
	tokens []string
	pos    int
	err    error
}

func (p *exprParser) peek() string {
	if p.pos >= len(p.tokens) {
		return ""
	}
	return p.tokens[p.pos]
}

func (p *exprParser) next() string {
	t := p.peek()
	p.pos++
	return t
}

func (p *exprParser) fail(format string, args ...any) {
	if p.err == nil {
		p.err = fmt.Errorf(format, args...)
	}
}

func (p *exprParser) expect(token string) {
	if got := p.next(); got != token {
		p.fail("expected %q, got %q", token, got)
	}
}

// Operators bind as tightly as they do in Zirric: || below &&, below comparison, below + and -, below *, / and %.
var precedence = [][]string{
	{"||"},
	{"&&"},
	{"==", "!=", "<", "<=", ">", ">="},
	{"+", "-"},
	{"*", "/", "%"},
}

func (p *exprParser) or() expr { return p.level(0) }

func (p *exprParser) level(n int) expr {
	if n == len(precedence) {
		return p.unary()
	}
	left := p.level(n + 1)
	for p.err == nil {
		op := p.peek()
		if !contains(precedence[n], op) {
			return left
		}
		p.next()
		left = binary{op: op, left: left, right: p.level(n + 1)}
	}
	return left
}

func contains(ops []string, op string) bool {
	for _, o := range ops {
		if o == op {
			return true
		}
	}
	return false
}

func (p *exprParser) unary() expr {
	if op := p.peek(); op == "!" || op == "-" {
		p.next()
		return unary{op: op, operand: p.unary()}
	}
	return p.postfix(p.primary())
}

func (p *exprParser) postfix(target expr) expr {
	for p.err == nil {
		switch p.peek() {
		case ".":
			p.next()
			name := p.next()
			if !isIdentifier(name) {
				p.fail("expected a field name after ., got %q", name)
				return target
			}
			target = field{target: target, name: name}
		case "[":
			p.next()
			key := p.or()
			p.expect("]")
			target = index{target: target, key: key}
		default:
			return target
		}
	}
	return target
}

func (p *exprParser) primary() expr {
	token := p.next()
	switch {
	case token == "":
		p.fail("the expression ends too early")
	case token == "(":
		e := p.or()
		p.expect(")")
		return e
	case token == "true" || token == "false":
		return literal{runtime.Bool(token == "true")}
	case strings.HasPrefix(token, `"`):
		text, err := strconv.Unquote(token)
		if err != nil {
			p.fail("invalid string %s", token)
		}
		return literal{runtime.String(text)}
	case token[0] >= '0' && token[0] <= '9':
		if i, err := strconv.ParseInt(token, 10, 64); err == nil {
			return literal{runtime.Int(i)}
		}
		f, err := strconv.ParseFloat(token, 64)
		if err != nil {
			p.fail("invalid number %s", token)
		}
		return literal{runtime.Float(f)}
	case isIdentifier(token):
		return variable{name: token}
	default:
		p.fail("unexpected %q", token)
	}
	return literal{runtime.Void{}}
}

// tokenize splits an expression into identifiers, numbers, strings and operators. A character it does not know is its own token, which the parser then rejects.
func tokenize(source string) []string {
	var tokens []string
	runes := []rune(source)
	for i := 0; i < len(runes); {
		r := runes[i]
		switch {
		case unicode.IsSpace(r):
			i++
		case r == '_' || unicode.IsLetter(r):
			start := i
			for i < len(runes) && (runes[i] == '_' || unicode.IsLetter(runes[i]) || unicode.IsDigit(runes[i])) {
				i++
			}
			tokens = append(tokens, string(runes[start:i]))
		case unicode.IsDigit(r):
			start := i
			for i < len(runes) && (unicode.IsDigit(runes[i]) || runes[i] == '.' && i+1 < len(runes) && unicode.IsDigit(runes[i+1])) {
				i++
			}
			tokens = append(tokens, string(runes[start:i]))
		case r == '"':
			start := i
			i++
			for i < len(runes) && runes[i] != '"' {
				if runes[i] == '\\' {
					i++
				}
				i++
			}
			i++
			tokens = append(tokens, string(runes[start:min(i, len(runes))]))
		default:
			if i+1 < len(runes) {
				if two := string(runes[i : i+2]); contains([]string{"==", "!=", "<=", ">=", "&&", "||"}, two) {
					tokens = append(tokens, two)
					i += 2
					continue
				}
			}
			tokens = append(tokens, string(r))
			i++
		}
	}
	return tokens
}

// hitCondition decides from how often a breakpoint was reached whether it pauses.
type hitCondition struct {
	op string
	n  int
}

// parseHitCondition reads `n`, `== n`, `> n`, `>= n`, `< n`, `<= n` or `% n`. A bare number pauses on that hit only.
func parseHitCondition(source string) (*hitCondition, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return nil, nil
	}
	op := "=="
	for _, candidate := range []string{">=", "<=", "==", ">", "<", "%"} {
		if rest, ok := strings.CutPrefix(source, candidate); ok {
			op, source = candidate, strings.TrimSpace(rest)
			break
		}
	}
	n, err := strconv.Atoi(source)
	if err != nil || n < 0 || op == "%" && n == 0 {
		return nil, fmt.Errorf("a hit count is a number, optionally after ==, >, >=, <, <= or %%")
	}
	return &hitCondition{op: op, n: n}, nil
}

func (h *hitCondition) matches(hits int) bool {
	if h == nil {
		return true
	}
	switch h.op {
	case ">":
		return hits > h.n
	case ">=":
		return hits >= h.n
	case "<":
		return hits < h.n
	case "<=":
		return hits <= h.n
	case "%":
		return hits%h.n == 0
	}
	return hits == h.n
}

// logMessage is a log point's text, with each {expression} filled in when it is reached.
type logMessage struct {
	parts []logPart
}

type logPart struct {
	text string
	expr expr
}

// parseLogMessage reads text with {expression} placeholders; {{ and }} stand for a brace.
func parseLogMessage(source string) (*logMessage, error) {
	if source == "" {
		return nil, nil
	}
	msg := &logMessage{}
	var text strings.Builder
	for i := 0; i < len(source); i++ {
		c := source[i]
		switch {
		case (c == '{' || c == '}') && i+1 < len(source) && source[i+1] == c:
			text.WriteByte(c)
			i++
		case c == '{':
			end := strings.IndexByte(source[i:], '}')
			if end < 0 {
				return nil, fmt.Errorf("a { in a log message is never closed")
			}
			e, err := parseExpr(source[i+1 : i+end])
			if err != nil {
				return nil, fmt.Errorf("in {%s}: %w", source[i+1:i+end], err)
			}
			msg.parts = append(msg.parts, logPart{text: text.String()}, logPart{expr: e})
			text.Reset()
			i += end
		default:
			text.WriteByte(c)
		}
	}
	msg.parts = append(msg.parts, logPart{text: text.String()})
	return msg, nil
}

// render fills in the placeholders. A placeholder that cannot be evaluated says why, rather than dropping the line.
func (m *logMessage) render(env scope) string {
	var out strings.Builder
	for _, part := range m.parts {
		if part.expr == nil {
			out.WriteString(part.text)
			continue
		}
		value, err := part.expr.eval(env)
		switch {
		case err != nil:
			fmt.Fprintf(&out, "<%s>", err)
		case isString(value):
			out.WriteString(string(value.(runtime.String)))
		default:
			out.WriteString(value.Inspect())
		}
	}
	return out.String()
}

func isString(value runtime.RuntimeValue) bool {
	_, ok := value.(runtime.String)
	return ok
}
