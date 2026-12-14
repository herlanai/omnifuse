package omnifuse

import (
	"fmt"
	"reflect"
	"sync"
)

// Local keeps a value or constructor private to its module and descendants.
// Values preserve their static type, including interfaces.
func Local[T any](value T) Option {
	return Option{raw: local{reflect.TypeFor[T](), value}}
}

type local supplied

// Component constructs a fresh T using its exported New method. The method
// can initialize *T in place or return *T, with an optional final error.
func Component[T any]() Option {
	t := reflect.TypeFor[T]()
	if t.Kind() != reflect.Struct {
		return Error(fmt.Errorf("Component: expected a struct, got %v", t))
	}
	if cached, ok := components.Load(t); ok {
		return Option{raw: cached}
	}
	ptr := reflect.PointerTo(t)
	method, ok := ptr.MethodByName("New")
	if !ok {
		return Error(fmt.Errorf("Component: %v has no exported New method", ptr))
	}
	ft := method.Type
	n := ft.NumOut()
	hasErr := n > 0 && ft.Out(n-1) == errorType
	if hasErr {
		n--
	}
	if n > 1 || n == 1 && ft.Out(0) != ptr || ft.IsVariadic() {
		return Error(fmt.Errorf("Component: %v.New must be non-variadic and return %v or nothing, optionally followed by error", ptr, ptr))
	}
	if n == 0 {
		if _, ok := t.MethodByName("New"); ok {
			return Error(fmt.Errorf("Component: %v.New needs a pointer receiver to initialize in place", t))
		}
	}
	c, _ := components.LoadOrStore(t, &component{ptr, method.Func, n == 0, hasErr})
	return Option{raw: c}
}

var components sync.Map

type component struct {
	typ          reflect.Type
	method       reflect.Value
	init, hasErr bool
}

// Adapt the unbound method for the scoped resolver. Allocate the receiver
// inside the call so validation and unused components never construct it.
func (c component) constructor() any {
	ft := c.method.Type()
	params := make([]reflect.Type, ft.NumIn()-1)
	for i := range params {
		params[i] = ft.In(i + 1)
	}
	results := []reflect.Type{c.typ}
	if c.hasErr {
		results = append(results, errorType)
	}
	return reflect.MakeFunc(reflect.FuncOf(params, results, false), func(args []reflect.Value) []reflect.Value {
		receiver := reflect.New(c.typ.Elem())
		out := c.method.Call(append([]reflect.Value{receiver}, args...))
		if c.init {
			return append([]reflect.Value{receiver}, out...)
		}
		return out
	}).Interface()
}
