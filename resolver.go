package omnifuse

import (
	"fmt"
	"reflect"
)

type operation string

const (
	provide        operation = "provide"
	decorate       operation = "decorate"
	invoke         operation = "invoke"
	logConstructor operation = "logger"
)

// One site owns all results of a function. Exporting one of its outputs
// never changes the scope used to resolve its inputs.
type callSite struct {
	owner           *module
	kind            operation
	id              int
	fn              reflect.Value
	inputs          []slot
	results         []reflect.Value
	hasError        bool
	visiting, ready bool
}

type binding struct {
	site   *callSite
	output slot
}

func (m *module) add(target any, kind operation, private bool) (*callSite, error) {
	switch v := target.(type) {
	case *component:
		target = v.constructor()
	case supplied:
		target = v.constructor()
	}
	fn := reflect.ValueOf(target)
	if fn.Kind() != reflect.Func || fn.IsNil() {
		return nil, fmt.Errorf("%s %s: expected non-nil function, got %T", m.name, kind, target)
	}
	c := &callSite{owner: m, kind: kind, id: len(m.plan.sites), fn: fn}
	m.plan.sites = append(m.plan.sites, c)
	t := c.fn.Type()
	for i := 0; i < fixedArgs(t); i++ {
		args, err := fields(t.In(i), i, false, false)
		if err != nil {
			return nil, fmt.Errorf("%s %s parameter %d: %w", m.name, kind, i, err)
		}
		c.inputs = append(c.inputs, args...)
	}
	n := t.NumOut()
	c.hasError = n > 0 && t.Out(n-1).Implements(errorType)
	if c.hasError {
		n--
	}
	switch kind {
	case invoke:
		return c, nil
	case logConstructor:
		if n != 1 || !t.Out(0).Implements(reflect.TypeFor[EventLogger]()) {
			return nil, fmt.Errorf("logger must return EventLogger and an optional error")
		}
		return c, nil
	}
	dest := m
	if !private && kind == provide {
		dest = m.plan.root
	}
	count := 0
	for i := 0; i < n; i++ {
		outputs, err := fields(t.Out(i), i, true, kind == decorate)
		if err != nil {
			return nil, fmt.Errorf("%s %s result %d: %w", m.name, kind, i, err)
		}
		for _, out := range outputs {
			if err := dest.bind(binding{c, out}); err != nil {
				return nil, fmt.Errorf("%s: %w", m.name, err)
			}
			if kind == provide && out.name == "" && out.group == "" && out.typ.Kind() != reflect.Interface && out.typ.NumMethod() > 0 {
				dest.candidates = append(dest.candidates, binding{c, out})
			}
			count++
		}
	}
	if count == 0 {
		return nil, fmt.Errorf("%s %s: expected at least one result", m.name, kind)
	}
	return c, nil
}

func fixedArgs(t reflect.Type) int {
	if t.IsVariadic() {
		return t.NumIn() - 1
	}
	return t.NumIn()
}

func (m *module) bind(b binding) error {
	d := b.output.dep
	if b.site.kind == decorate {
		if m.changes == nil {
			m.changes = make(map[dep]binding)
		}
		if _, exists := m.changes[d]; exists {
			return fmt.Errorf("duplicate decorator for %s", d)
		}
		m.changes[d] = b
		return nil
	}
	if m.values == nil {
		m.values = make(map[dep][]binding)
	}
	if len(m.values[d]) > 0 && d.group == "" {
		return fmt.Errorf("duplicate provider for %s", d)
	}
	m.values[d] = append(m.values[d], b)
	return nil
}

// A decorator reads its own unmodified inputs from the enclosing scope.
// Other dependencies see the nearest decorator, then the nearest provider.
func (c *callSite) lookup(d dep) []binding {
	var group []binding
	for m := c.owner; m != nil; m = m.parent {
		if b, ok := m.changes[d]; ok && b.site != c {
			return []binding{b}
		}
	}
	for m := c.owner; m != nil; m = m.parent {
		entries := m.values[d]
		if d.group != "" {
			group = append(group, entries...)
		} else if len(entries) > 0 {
			return entries
		}
	}
	if d.name == "" && d.group == "" && d.typ.Kind() == reflect.Interface && d.typ.NumMethod() != 0 {
		for m := c.owner; m != nil; m = m.parent {
			var matches []binding
			for _, b := range m.candidates {
				if b.output.typ.Implements(d.typ) {
					// Use the same decorated instance as a concrete lookup.
					matches = append(matches, c.lookup(b.output.dep)...)
				}
			}
			if len(matches) != 0 {
				return matches
			}
		}
	}
	return group
}

func (c *callSite) fill(s slot, args []reflect.Value) error {
	entries := c.lookup(s.dep)
	if s.group == "" && len(entries) > 1 {
		return fmt.Errorf("ambiguous provider for %s: both %v and %v implement it, bind the interface explicitly", s.dep, entries[0].output.typ, entries[1].output.typ)
	}
	if len(entries) == 0 && s.group == "" && !s.optional {
		return fmt.Errorf("missing provider for %s", s.dep)
	}
	dst := s.value(args)
	if s.group != "" {
		dst.Set(reflect.MakeSlice(dst.Type(), 0, len(entries)))
	}
	for _, b := range entries {
		if s.soft && !b.site.ready {
			continue
		}
		if err := b.site.execute(); err != nil {
			return fmt.Errorf("building %s: %w", s.dep, err)
		}
		if c.owner.plan.dry {
			continue
		}
		value := b.output.value(b.site.results)
		switch {
		case s.group == "":
			dst.Set(value)
		case b.output.flatten:
			dst.Set(reflect.AppendSlice(dst, value))
		default:
			dst.Set(reflect.Append(dst, value))
		}
	}
	return nil
}

func (c *callSite) execute() (err error) {
	if c.ready {
		return nil
	}
	if c.visiting {
		return fmt.Errorf("dependency cycle at %s %v", c.owner.name, c.fn.Type())
	}
	c.visiting = true
	defer func() { c.visiting = false }()
	t := c.fn.Type()
	args := make([]reflect.Value, fixedArgs(t))
	for i := range args {
		args[i] = reflect.New(t.In(i)).Elem()
	}
	// Soft groups observe all hard dependencies in this call, regardless of field order.
	for _, soft := range []bool{false, true} {
		for _, s := range c.inputs {
			if s.soft == soft {
				if err := c.fill(s, args); err != nil {
					return fmt.Errorf("%s %s argument %d: %w", c.owner.name, c.kind, s.index, err)
				}
			}
		}
	}
	if !c.owner.plan.dry {
		if c.owner.plan.recover {
			defer func() {
				if r := recover(); r != nil {
					if cause, ok := r.(error); ok {
						err = fmt.Errorf("%s %s panic: %w", c.owner.name, c.kind, cause)
					} else {
						err = fmt.Errorf("%s %s panic: %v", c.owner.name, c.kind, r)
					}
				}
			}()
		}
		c.results = c.fn.Call(args)
		if c.hasError {
			if cause, _ := c.results[len(c.results)-1].Interface().(error); cause != nil {
				return fmt.Errorf("%s %s: %w", c.owner.name, c.kind, cause)
			}
		}
	}
	c.ready = true
	return nil
}
