package omnifuse

import (
	"context"
	"reflect"
)

// HookFunc accepts callbacks with an optional context and optional error.
type HookFunc interface {
	~func() | ~func() error | ~func(context.Context) | ~func(context.Context) error
}

func hookFunc[T HookFunc](fn T) func(context.Context) error {
	v := reflect.ValueOf(fn)
	if v.IsNil() {
		return nil
	}
	t := v.Type()
	switch {
	case t.NumIn() == 0 && t.NumOut() == 0:
		f := v.Convert(reflect.TypeFor[func()]()).Interface().(func())
		return func(context.Context) error { f(); return nil }
	case t.NumIn() == 0:
		f := v.Convert(reflect.TypeFor[func() error]()).Interface().(func() error)
		return func(context.Context) error { return f() }
	case t.NumOut() == 0:
		f := v.Convert(reflect.TypeFor[func(context.Context)]()).Interface().(func(context.Context))
		return func(ctx context.Context) error { f(ctx); return nil }
	default:
		return v.Convert(reflect.TypeFor[func(context.Context) error]()).Interface().(func(context.Context) error)
	}
}

func StartHook[T HookFunc](start T) Hook { return Hook{OnStart: hookFunc(start)} }
func StopHook[T HookFunc](stop T) Hook   { return Hook{OnStop: hookFunc(stop)} }
func StartStopHook[A, B HookFunc](start A, stop B) Hook {
	return Hook{OnStart: hookFunc(start), OnStop: hookFunc(stop)}
}
