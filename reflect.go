package omnifuse

import (
	"fmt"
	"reflect"
)

var errorType = reflect.TypeFor[error]()

func dynamicKey(t reflect.Type) key { return reflect.Zero(reflect.PointerTo(t)).Interface() }

// Provide registers constructors. Add Private to limit visibility to the module.
func Provide(fns ...any) Option {
	if len(fns) == 1 {
		return function(fns[0], true)
	}
	for _, fn := range fns {
		if _, ok := fn.(privateOption); ok {
			return configure(func(m *module) {
				for _, f := range fns {
					if _, private := f.(privateOption); !private {
						m.provide(f, true)
					}
				}
			})
		}
	}
	return functions(fns, true)
}

// Invoke runs functions in order after resolving their dependencies.
func Invoke(fns ...any) Option { return functions(fns, false) }

func functions(fns []any, provider bool) Option {
	if len(fns) == 1 {
		return function(fns[0], provider)
	}
	opts := make(bundle, len(fns))
	for i, fn := range fns {
		opts[i] = function(fn, provider)
	}
	return Option{raw: opts}
}

func function(fn any, provider bool) Option {
	if isAnnotation(fn) {
		return scopedFunction(fn, provider)
	}
	v := reflect.ValueOf(fn)
	if v.Kind() != reflect.Func || v.IsNil() {
		return Error(fmt.Errorf("expected non-nil function, got %T", fn))
	}
	t := v.Type()
	n := t.NumOut()
	hasErr := n > 0 && t.Out(n-1) == errorType
	if hasErr {
		n--
	}
	if provider && n == 0 {
		return Error(fmt.Errorf("expected at least one result from %v", t))
	}
	if t.IsVariadic() || n > 1 || (!provider && n > 0) {
		return scopedFunction(fn, provider)
	}
	for i := 0; i < t.NumIn(); i++ {
		if special(t.In(i)) {
			return scopedFunction(fn, provider)
		}
	}
	var out key
	if provider {
		if special(t.Out(0)) || t.Out(0).Implements(errorType) {
			return scopedFunction(fn, true)
		}
		out = dynamicKey(t.Out(0))
	}
	return Option{raw: fn, out: out, call: func(g *graph) (any, error) {
		var buf [4]reflect.Value
		args := buf[:]
		if t.NumIn() > len(args) {
			args = make([]reflect.Value, t.NumIn())
		}
		for i := 0; i < t.NumIn(); i++ {
			typ := t.In(i)
			value, err := g.resolve(dynamicKey(typ))
			if err != nil {
				return nil, err
			}
			if value == nil {
				args[i] = reflect.Zero(typ)
			} else {
				args[i] = reflect.ValueOf(value)
			}
		}
		results := v.Call(args[:t.NumIn()])
		if hasErr && !results[n].IsNil() {
			return nil, results[n].Interface().(error)
		}
		if provider {
			return results[0].Interface(), nil
		}
		return nil, nil
	}}
}

func scopedFunction(fn any, provide bool) Option {
	return configure(func(m *module) {
		if provide {
			m.provide(fn, false)
		} else {
			m.invokes = append(m.invokes, fn)
		}
	})
}
