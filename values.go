package omnifuse

import "reflect"

// Bind registers a value by its static type. Use it to select an interface
// implementation or to inject a function as data.
func Bind[T any](value T) Option {
	return Option{raw: supplied{reflect.TypeFor[T](), value}}
}

// Into captures a dependency during Build. The destination must be non-nil.
func Into[T any](dst *T) func(T) {
	if dst == nil {
		return nil
	}
	return func(value T) { *dst = value }
}

type supplied struct {
	typ   reflect.Type
	value any
}

func (v supplied) constructor() any {
	t := reflect.FuncOf(nil, []reflect.Type{v.typ}, false)
	value := reflect.ValueOf(v.value)
	if !value.IsValid() {
		value = reflect.Zero(v.typ)
	}
	return reflect.MakeFunc(t, func([]reflect.Value) []reflect.Value { return []reflect.Value{value} }).Interface()
}
