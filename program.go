//go:build gc && (amd64 || arm64) && !purego

package omnifuse

import (
	"fmt"
	"reflect"
)

// The stack-local program validates the whole call sequence before executing
// user code. If planning fails, New can safely handle the original graph.
type program struct {
	inputs [maxItems + 1]input // slot 0 is the built-in lifecycle
	steps  [maxItems]step
	count  int
}

type step struct {
	index              int
	args               [3]int
	arity              int
	provider, fallible bool
}

const maxItems = 32

type input struct {
	data           ptr
	fn             reflect.Type
	out            key
	visiting, done bool
	fallible       bool
}

func buildItems(items []any) (*App, error) {
	var p program
	if !p.plan(items) {
		return New(optionsFor(items)...)
	}
	app := newApp()
	defer app.life.seal()
	p.inputs[0].data = ptr(&app.life)
	for _, c := range p.steps[:p.count] {
		in := &p.inputs[c.index]
		v, err := c.call(in.data, p.inputs[c.args[0]].data, p.inputs[c.args[1]].data, p.inputs[c.args[2]].data)
		if err != nil {
			if c.provider {
				return nil, fmt.Errorf("omnifuse: building %v: %w", in.fn.Out(0), err)
			}
			return nil, fmt.Errorf("omnifuse: invocation %d: %w", c.index-1, err)
		}
		in.data = v
	}
	return app, nil
}

// Only ordinary pointer dependencies and a trailing error qualify. Delegate
// everything else (including diagnostics for invalid graphs) to New.
func (p *program) plan(items []any) bool {
	if len(items) > maxItems {
		return false
	}
	inputs := p.inputs[:len(items)+1]
	inputs[0] = input{out: (*Lifecycle)(nil), done: true}
	for i, item := range items {
		t := reflect.TypeOf(item)
		if t == nil {
			return false
		}
		in := input{data: directData(item)}
		switch t.Kind() {
		case reflect.Pointer:
			if t == reflect.TypeFor[*annotated]() || t.Implements(errorType) {
				return false
			}
			in.out, in.done = reflect.Zero(t).Interface(), true
		case reflect.Func:
			if in.data == nil || t.NumIn() > 3 || t.IsVariadic() {
				return false
			}
			in.fn = t
			n := t.NumOut()
			if n > 0 && t.Out(n-1) == errorType {
				n--
				in.fallible = true
			}
			if n > 1 {
				return false
			}
			if n == 1 {
				out := t.Out(0)
				if out.Kind() != reflect.Pointer || out.Implements(errorType) {
					return false
				}
				in.out = reflect.Zero(out).Interface()
			}
		default:
			return false
		}
		if in.out != nil && findInput(inputs[:i+1], in.out) >= 0 {
			return false
		}
		inputs[i+1] = in
	}
	for i := 1; i <= len(items); i++ {
		if inputs[i].out == nil && !p.visit(inputs, i) {
			return false
		}
	}
	return true
}

// A typed nil pointer compares by exact Go type, independently of its value.
func findInput(inputs []input, t key) int {
	for i := range inputs {
		if inputs[i].out == t {
			return i
		}
	}
	return -1
}

func (p *program) visit(inputs []input, i int) bool {
	in := &inputs[i]
	if in.done {
		return true
	}
	if in.visiting {
		return false
	}
	in.visiting = true
	c := step{index: i, arity: in.fn.NumIn(), provider: in.out != nil, fallible: in.fallible}
	for j := 0; j < c.arity; j++ {
		t := in.fn.In(j)
		if t.Kind() != reflect.Pointer {
			return false
		}
		source := findInput(inputs, reflect.Zero(t).Interface())
		if source < 0 || !p.visit(inputs, source) {
			return false
		}
		c.args[j] = source
	}
	in.done = true
	p.steps[p.count] = c
	p.count++
	return true
}
