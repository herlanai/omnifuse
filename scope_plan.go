package omnifuse

import (
	"fmt"
	"reflect"
	"sync/atomic"
)

// Cache only the types and edges of small, flat scopes. Use fresh values and
// functions for each app, including bound methods and captured variables.
const maxBindings = 32

type scopeKey struct {
	typ   reflect.Type
	owner int
	kind  itemKind
}

type itemKind byte

const (
	plainItem itemKind = iota
	localItem
	componentItem
)

type scopeInputs struct {
	keys   [maxBindings]scopeKey
	values [maxBindings]reflect.Value
	n      int
}
type scopeCall struct {
	index     int
	args      []int
	out       reflect.Type
	component *component
	hasError  bool
}
type scopePlan struct {
	keys  []scopeKey
	calls []scopeCall
}

var scopePlans [maxBindings + 1]atomic.Pointer[scopePlan]

func buildFallback(items []any) (*App, error) {
	var in scopeInputs
	if in.collect(items, 0) {
		if p := in.plan(); p != nil {
			return p.run(&in)
		}
	}
	return build(items, false)
}

func (in *scopeInputs) collect(items []any, owner int) bool {
	for i, item := range items {
		if in.n == maxBindings || item == nil {
			return false
		}
		k := scopeKey{typ: reflect.TypeOf(item), owner: owner}
		v := reflect.ValueOf(item)
		if x, ok := item.(Option); ok {
			switch o := x.raw.(type) {
			case scope:
				if owner != 0 || !in.collect(o.items, i+1) {
					return false
				}
				continue
			case local:
				if o.typ.Kind() == reflect.Func {
					return false
				}
				k.kind, k.typ = localItem, o.typ
				v = reflect.ValueOf(o.value)
				if !v.IsValid() {
					v = reflect.Zero(o.typ)
				}
			case *component:
				k.kind, k.typ = componentItem, o.typ
				v = reflect.ValueOf(o)
			default:
				return false
			}
		}
		if k.kind == plainItem && v.Kind() == reflect.Func && v.IsNil() {
			return false
		}
		in.keys[in.n], in.values[in.n] = k, v
		in.n++
	}
	return true
}

func (in *scopeInputs) plan() *scopePlan {
	slot := &scopePlans[in.n]
	if p := slot.Load(); p != nil && p.matches(in) {
		return p
	}
	p := in.compile()
	if p != nil {
		slot.Store(p)
	}
	return p
}

func (p *scopePlan) matches(in *scopeInputs) bool {
	for i, k := range p.keys {
		if in.keys[i] != k {
			return false
		}
	}
	return true
}

// Use the normal module resolver to select each binding. Only specialize
// single-result constructors with plain parameters and root invocations.
func (in *scopeInputs) compile() *scopePlan {
	p := &plan{app: newApp(), dry: true}
	root := &module{plan: p}
	p.root = root
	owners := map[int]*module{0: root}
	var invokes []*callSite
	for i, k := range in.keys[:in.n] {
		m := owners[k.owner]
		if m == nil {
			m = &module{plan: p, parent: root}
			owners[k.owner] = m
		}
		target := in.values[i].Interface()
		kind := provide
		switch k.kind {
		case localItem:
			target = supplied{k.typ, target}
		case plainItem:
			if k.typ.Kind() != reflect.Func {
				target = supplied{k.typ, target}
			} else if initializer(k.typ) {
				if k.owner != 0 {
					return nil
				}
				kind = invoke
			}
		}
		c, err := m.add(target, kind, k.kind == localItem)
		if err != nil {
			return nil
		}
		t := c.fn.Type()
		n := t.NumOut()
		if c.hasError {
			n--
			if t.Out(n) != errorType {
				return nil
			}
		}
		if n > 1 || t.IsVariadic() {
			return nil
		}
		if n == 1 {
			out := t.Out(0)
			if special(out) || out == reflect.TypeFor[*Lifecycle]() || out == reflect.TypeFor[Shutdowner]() {
				return nil
			}
		}
		for j := 0; j < t.NumIn(); j++ {
			arg := t.In(j)
			if special(arg) || arg == reflect.TypeFor[Shutdowner]() || arg == reflect.TypeFor[*Lifecycle]() {
				return nil
			}
		}
		if kind == invoke {
			invokes = append(invokes, c)
		}
	}
	result := &scopePlan{keys: append([]scopeKey(nil), in.keys[:in.n]...)}
	var visit func(*callSite) bool
	visit = func(c *callSite) bool {
		if c.ready {
			return true
		}
		if c.visiting {
			return false
		}
		c.visiting = true
		k := in.keys[c.id]
		if k.kind == componentItem || k.kind == plainItem && k.typ.Kind() == reflect.Func {
			call := scopeCall{index: c.id, hasError: c.hasError, args: make([]int, 0, len(c.inputs))}
			if k.kind == componentItem {
				call.component = in.values[c.id].Interface().(*component)
			}
			if c.kind == provide {
				call.out = c.fn.Type().Out(0)
			}
			for _, arg := range c.inputs {
				entries := c.lookup(arg.dep)
				if len(entries) != 1 || !visit(entries[0].site) {
					return false
				}
				call.args = append(call.args, entries[0].site.id)
			}
			result.calls = append(result.calls, call)
		}
		c.ready = true
		return true
	}
	for _, inv := range invokes {
		if !visit(inv) {
			return nil
		}
	}
	return result
}

func (p *scopePlan) run(in *scopeInputs) (*App, error) {
	app := newApp()
	defer app.life.seal()
	var buf [9]reflect.Value
	for _, c := range p.calls {
		fn := in.values[c.index]
		args := buf[:0]
		if c.component != nil {
			fn = c.component.method
			args = append(args, reflect.New(c.component.typ.Elem()))
		}
		for _, idx := range c.args {
			args = append(args, in.values[idx])
		}
		out := fn.Call(args)
		if c.hasError && !out[len(out)-1].IsNil() {
			err := out[len(out)-1].Interface().(error)
			if c.out != nil {
				return nil, fmt.Errorf("omnifuse: building %v: %w", c.out, err)
			}
			return nil, fmt.Errorf("omnifuse: invocation %d: %w", c.index, err)
		}
		if c.component != nil && c.component.init {
			in.values[c.index] = args[0]
		} else if c.out != nil {
			in.values[c.index] = out[0]
		}
	}
	return app, nil
}
