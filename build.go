package omnifuse

import (
	"fmt"
	"reflect"
)

// Build accepts existing values, constructors, invocations and Options in any
// order. Functions returning no values or only error are invocations. Other
// functions are constructors. Use Supply for a function-valued dependency or
// an explicit interface type, and Invoke to discard non-error results.
//
// On gc/amd64 and gc/arm64, small pointer-only graphs use an unsafe direct
// call path. Build with -tags purego to use portable calls throughout.
func Build(items ...any) (*App, error) {
	return buildItems(items)
}

// Resolve builds a fresh graph and returns its T. It does not start lifecycle
// hooks. Use Build when you need to manage the application's lifetime.
func Resolve[T any](items ...any) (T, error) {
	var value T
	args := make([]any, len(items)+1)
	copy(args, items)
	args[len(items)] = func(v T) { value = v }
	if _, err := Build(args...); err != nil {
		var zero T
		return zero, err
	}
	return value, nil
}

// Run builds an application and runs it until shutdown. Use Build and
// app.Run(ctx) to control cancellation with a context.
func Run(items ...any) error {
	app, err := Build(items...)
	if err != nil {
		return err
	}
	return app.Run()
}

func optionsFor(items []any) []Option {
	opts := make([]Option, len(items))
	for i, item := range items {
		switch v := item.(type) {
		case Option:
			opts[i] = v
		case privateOption:
			opts[i] = Error(fmt.Errorf("item %d: use Private inside Provide or Supply", i))
		case nil:
			opts[i] = Error(fmt.Errorf("item %d: untyped nil, use Supply[T](nil)", i))
		case *annotated:
			if v == nil {
				opts[i] = Error(fmt.Errorf("item %d: nil annotation", i))
			} else {
				opts[i] = infer(item, v.target)
			}
		case Annotated:
			opts[i] = infer(item, v.Target)
		default:
			opts[i] = infer(item, item)
		}
	}
	return opts
}

func infer(item, target any) Option {
	t := reflect.TypeOf(target)
	if t == nil {
		return Error(fmt.Errorf("cannot infer type of nil target"))
	}
	if t.Kind() != reflect.Func {
		if isAnnotation(item) || special(t) || t.Implements(errorType) {
			return Provide(constant(item))
		}
		// Only the scoped resolver needs a synthetic constructor.
		return Option{
			out:  dynamicKey(t),
			call: func(*graph) (any, error) { return item, nil },
			raw:  directive(func(m *module) { m.provide(constant(item), false) }),
		}
	}
	invoke := t.NumOut() == 0 || t.NumOut() == 1 && t.Out(0).Implements(errorType)
	return function(item, !invoke)
}
