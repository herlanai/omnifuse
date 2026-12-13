package omnifuse

import (
	"fmt"
	"reflect"
)

var errorType = reflect.TypeFor[error]()

func dynamicKey(t reflect.Type) key { return reflect.Zero(reflect.PointerTo(t)).Interface() }

// Provide registers a constructor returning T or (T, error).
func Provide(fn any) Option { return function(fn, true) }

// Invoke runs a function returning nothing or error after resolving its arguments.
func Invoke(fn any) Option { return function(fn, false) }

func function(fn any, provider bool) Option {
	v := reflect.ValueOf(fn)
	if v.Kind() != reflect.Func || v.IsNil() || v.Type().IsVariadic() {
		return Option{err: fmt.Errorf("expected a non-nil, non-variadic function, got %T", fn)}
	}
	t := v.Type()
	n := t.NumOut()
	hasErr := n > 0 && t.Out(n-1) == errorType
	if hasErr {
		n--
	}
	var out key
	if provider {
		if n != 1 || t.Out(0) == errorType {
			return Option{err: fmt.Errorf("expected T or (T, error) from %v", t)}
		}
		out = dynamicKey(t.Out(0))
	} else if n != 0 {
		return Option{err: fmt.Errorf("expected no result or error from %v", t)}
	}
	return Option{out: out, call: func(g *graph) (any, error) {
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
