package omnifuse

import (
	"errors"
	"fmt"
	"reflect"
)

// Supply registers values. The first argument preserves its static type for Supply[T].
func Supply[T any](v T, more ...any) Option {
	if len(more) == 0 && !isAnnotation(v) {
		if _, private := any(v).(privateOption); !private {
			return Provide0(func() T { return v })
		}
	}
	args := []any{v}
	args = append(args, more...)
	for i, arg := range args {
		if _, ok := arg.(privateOption); ok {
			continue
		}
		if i == 0 && !isAnnotation(arg) {
			args[i] = func() T { return v }
		} else {
			args[i] = constant(arg)
		}
	}
	return Provide(args...)
}

func constant(v any) any {
	switch x := v.(type) {
	case Annotated:
		x.Target = constant(x.Target)
		return x
	case *annotated:
		if x == nil {
			return nil
		}
		a := *x
		a.target = constant(a.target)
		return &a
	case nil:
		return nil
	}
	t := reflect.FuncOf(nil, []reflect.Type{reflect.TypeOf(v)}, false)
	return reflect.MakeFunc(t, func([]reflect.Value) []reflect.Value { return []reflect.Value{reflect.ValueOf(v)} }).Interface()
}

// Populate fills non-nil pointers, including In structs and Annotate targets.
func Populate[T any](dst *T, more ...any) Option {
	if dst == nil {
		return Error(errors.New("nil Populate destination"))
	}
	if len(more) == 0 && !isAnnotation(dst) {
		return Invoke1(func(v T) { *dst = v })
	}
	targets := append([]any{dst}, more...)
	types := make([]reflect.Type, len(targets))
	tags := make([]string, len(targets))
	for i, d := range targets {
		if a, ok := d.(*annotated); ok {
			if a == nil || a.err != nil || len(a.params) != 1 {
				return Error(fmt.Errorf("invalid Populate annotation %d", i))
			}
			targets[i], tags[i] = a.target, a.params[0]
		}
		v := reflect.ValueOf(targets[i])
		if v.Kind() != reflect.Pointer || v.IsNil() {
			return Error(fmt.Errorf("Populate destination %d must be a non-nil pointer", i))
		}
		types[i] = v.Type().Elem()
	}
	input := object(inType, types, tags)
	f := reflect.MakeFunc(reflect.FuncOf([]reflect.Type{input}, nil, false), func(args []reflect.Value) []reflect.Value {
		for i, target := range targets {
			reflect.ValueOf(target).Elem().Set(args[0].Field(i + 1))
		}
		return nil
	})
	return Invoke(f.Interface())
}

// Extract fills exported fields of a struct pointer.
func Extract(target any) Option {
	v := reflect.ValueOf(target)
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return Error(errors.New("Extract expects a non-nil struct pointer"))
	}
	v = v.Elem()
	var opts []Option
	for i := 0; i < v.NumField(); i++ {
		f := v.Type().Field(i)
		if f.IsExported() {
			opts = append(opts, Populate(Annotate(v.Field(i).Addr().Interface(), ParamTags(string(f.Tag)))))
		}
	}
	return Options(opts...)
}
