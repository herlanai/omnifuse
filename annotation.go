package omnifuse

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strconv"
)

// Annotated assigns a name or a group to all results of Target.
type Annotated struct {
	Name, Group string
	Target      any
}

type annotated struct {
	target          any
	params, results []string
	as              [][]any
	from            []any
	start, stop     any
	err             error
}

// Annotation configures a function or value wrapped by Annotate.
type Annotation func(*annotated)

func Annotate(target any, anns ...Annotation) *annotated {
	a := &annotated{target: target}
	for _, apply := range anns {
		if apply == nil {
			a.err = errors.New("nil annotation")
			break
		}
		apply(a)
	}
	return a
}

func isAnnotation(v any) bool {
	switch v.(type) {
	case *annotated, Annotated:
		return true
	}
	return false
}

func ParamTags(tags ...string) Annotation {
	return func(a *annotated) {
		if a.params != nil {
			a.err = errors.New("duplicate ParamTags")
		}
		a.params = tags
	}
}
func ResultTags(tags ...string) Annotation {
	return func(a *annotated) {
		if a.results != nil {
			a.err = errors.New("duplicate ResultTags")
		}
		a.results = tags
	}
}
func As(types ...any) Annotation { return func(a *annotated) { a.as = append(a.as, types) } }

type self struct{}

// Self retains the concrete type alongside an As interface binding.
func Self() any { return self{} }
func From(types ...any) Annotation {
	return func(a *annotated) {
		if a.from != nil {
			a.err = errors.New("duplicate From")
		}
		a.from = types
	}
}
func OnStart(fn any) Annotation {
	return func(a *annotated) {
		if a.start != nil || fn == nil {
			a.err = errors.New("invalid OnStart")
		}
		a.start = fn
	}
}
func OnStop(fn any) Annotation {
	return func(a *annotated) {
		if a.stop != nil || fn == nil {
			a.err = errors.New("invalid OnStop")
		}
		a.stop = fn
	}
}

func compile(target any, lc *Lifecycle) (any, error) {
	switch v := target.(type) {
	case Annotated:
		if v.Group != "" && v.Name != "" {
			return nil, errors.New("cannot combine name and group")
		}
		var tag string
		if v.Name != "" {
			tag = "name:" + strconv.Quote(v.Name)
		}
		if v.Group != "" {
			tag = "group:" + strconv.Quote(v.Group)
		}
		t := reflect.TypeOf(v.Target)
		if t == nil || t.Kind() != reflect.Func {
			return nil, fmt.Errorf("expected function, got %T", v.Target)
		}
		tags := make([]string, t.NumOut())
		for i := range tags {
			tags[i] = tag
		}
		return Annotate(v.Target, ResultTags(tags...)).wrap(lc)
	case *annotated:
		if v == nil {
			return nil, errors.New("nil annotation")
		}
		return v.wrap(lc)
	}
	v := reflect.ValueOf(target)
	if v.Kind() != reflect.Func || v.IsNil() {
		return nil, fmt.Errorf("expected non-nil function, got %T", target)
	}
	return target, nil
}

var inType = reflect.TypeFor[In]()
var outType = reflect.TypeFor[Out]()

// A tagged parameter/result list is represented as a single In/Out struct.
func object(marker reflect.Type, types []reflect.Type, tags []string) reflect.Type {
	fields := []reflect.StructField{{Name: marker.Name(), Type: marker, Anonymous: true}}
	for i, t := range types {
		f := reflect.StructField{Name: fmt.Sprintf("Field%d", i), Type: t}
		if i < len(tags) {
			f.Tag = reflect.StructTag(tags[i])
		}
		fields = append(fields, f)
	}
	return reflect.StructOf(fields)
}

func (a *annotated) wrap(lc *Lifecycle) (any, error) {
	if a.err != nil {
		return nil, a.err
	}
	fn := reflect.ValueOf(a.target)
	if fn.Kind() != reflect.Func || fn.IsNil() {
		return nil, fmt.Errorf("expected non-nil function, got %T", a.target)
	}
	t := fn.Type()
	params := make([]reflect.Type, t.NumIn())
	for i := range params {
		params[i] = t.In(i)
		if i < len(a.from) {
			p := reflect.TypeOf(a.from[i])
			if p == nil || p.Kind() != reflect.Pointer || !p.Elem().AssignableTo(params[i]) {
				return nil, fmt.Errorf("From: invalid source for %v", params[i])
			}
			params[i] = p.Elem()
		}
	}
	inputs := params
	if len(a.params) > 0 {
		for _, p := range params {
			if IsIn(p) {
				return nil, errors.New("ParamTags cannot be used with In")
			}
		}
		inputs = []reflect.Type{object(inType, params, a.params)}
	}
	n := t.NumOut()
	hasErr := n > 0 && t.Out(n-1) == errorType
	if hasErr {
		n--
	}
	var outputs []reflect.Type
	var indexes []int
	var tags []string
	for i := 0; i < n; i++ {
		typ := t.Out(i)
		if typ == errorType {
			return nil, errors.New("error must be the last result")
		}
		if (len(a.as) > 0 || len(a.results) > 0) && IsOut(typ) {
			return nil, errors.New("cannot annotate Out results")
		}
		add := func(rt reflect.Type) {
			outputs = append(outputs, rt)
			indexes = append(indexes, i)
			tag := ""
			if i < len(a.results) {
				tag = a.results[i]
			}
			tags = append(tags, tag)
		}
		bound := false
		for _, row := range a.as {
			if i >= len(row) {
				continue
			}
			bound = true
			if _, ok := row[i].(self); ok {
				add(typ)
				continue
			}
			p := reflect.TypeOf(row[i])
			if p == nil || p.Kind() != reflect.Pointer || p.Elem().Kind() != reflect.Interface || !typ.Implements(p.Elem()) {
				return nil, fmt.Errorf("As: %v does not implement requested interface", typ)
			}
			add(p.Elem())
		}
		if !bound {
			add(typ)
		}
	}
	tagged := len(a.as) > 0 || len(a.results) > 0
	if tagged {
		outputs = []reflect.Type{object(outType, outputs, tags)}
	}
	start, err := a.bindHook(a.start, params, t, n)
	if err != nil {
		return nil, err
	}
	stop, err := a.bindHook(a.stop, params, t, n)
	if err != nil {
		return nil, err
	}
	if hasErr {
		outputs = append(outputs, errorType)
	}
	ft := reflect.FuncOf(inputs, outputs, false)
	return reflect.MakeFunc(ft, func(in []reflect.Value) []reflect.Value {
		args := in
		if len(a.params) > 0 {
			args = make([]reflect.Value, len(params))
			for i := range args {
				args[i] = in[0].Field(i + 1)
			}
		}
		var out []reflect.Value
		if t.IsVariadic() {
			out = fn.CallSlice(args)
		} else {
			out = fn.Call(args)
		}
		if (start != nil || stop != nil) && (!hasErr || out[n].IsNil()) {
			lc.Append(Hook{OnStart: start.callback(args, out), OnStop: stop.callback(args, out)})
		}
		if !tagged {
			return out
		}
		obj := reflect.New(outputs[0]).Elem()
		for i, idx := range indexes {
			obj.Field(i + 1).Set(out[idx])
		}
		result := []reflect.Value{obj}
		if hasErr {
			result = append(result, out[n])
		}
		return result
	}).Interface(), nil
}

// Hook arguments are bound to this constructor's own values. They must
// never trigger new dependency resolution during startup or shutdown.
type hookArg func(context.Context, []reflect.Value, []reflect.Value) reflect.Value
type hookBinding struct {
	fn   reflect.Value
	args []hookArg
}

func (a *annotated) bindHook(h any, params []reflect.Type, t reflect.Type, n int) (*hookBinding, error) {
	if h == nil {
		return nil, nil
	}
	v := reflect.ValueOf(h)
	if v.Kind() != reflect.Func || v.IsNil() {
		return nil, errors.New("expected hook function")
	}
	ft := v.Type()
	if ft.IsVariadic() || ft.NumOut() > 1 || ft.NumOut() == 1 && ft.Out(0) != errorType {
		return nil, errors.New("hook must return nothing or error")
	}
	b := &hookBinding{fn: v}
	type source struct {
		typ reflect.Type
		tag reflect.StructTag
		get hookArg
	}
	var sources []source
	add := func(typ reflect.Type, i int, tags []string, get hookArg) {
		var tag reflect.StructTag
		if i < len(tags) {
			tag = reflect.StructTag(tags[i])
		}
		sources = append(sources, source{typ, tag, get})
		if IsIn(typ) || IsOut(typ) {
			for j := 0; j < typ.NumField(); j++ {
				f := typ.Field(j)
				if f.Type == inType || f.Type == outType || !f.IsExported() {
					continue
				}
				sources = append(sources, source{f.Type, f.Tag, func(c context.Context, in, out []reflect.Value) reflect.Value { return get(c, in, out).Field(j) }})
			}
		}
	}
	for i, p := range params {
		add(p, i, a.params, func(_ context.Context, in, out []reflect.Value) reflect.Value { return in[i] })
	}
	for i := 0; i < n; i++ {
		add(t.Out(i), i, a.results, func(_ context.Context, in, out []reflect.Value) reflect.Value { return out[i] })
	}
	find := func(dep reflect.Type, tag reflect.StructTag) (hookArg, error) {
		if dep == reflect.TypeFor[context.Context]() {
			return func(c context.Context, in, out []reflect.Value) reflect.Value { return reflect.ValueOf(c) }, nil
		}
		for i := len(sources) - 1; i >= 0; i-- {
			s := sources[i]
			if s.typ.AssignableTo(dep) && s.tag.Get("name") == tag.Get("name") && s.tag.Get("group") == tag.Get("group") {
				return s.get, nil
			}
		}
		if tag.Get("optional") == "true" {
			return func(context.Context, []reflect.Value, []reflect.Value) reflect.Value { return reflect.Zero(dep) }, nil
		}
		return nil, fmt.Errorf("hook dependency %v %s is not an input or result", dep, tag)
	}
	for i := 0; i < ft.NumIn(); i++ {
		dep := ft.In(i)
		if !IsIn(dep) {
			get, err := find(dep, "")
			if err != nil {
				return nil, err
			}
			b.args = append(b.args, get)
			continue
		}
		fields := make([]hookArg, dep.NumField())
		for j := range fields {
			f := dep.Field(j)
			if f.Type == inType {
				continue
			}
			if !f.IsExported() {
				return nil, fmt.Errorf("unexported hook parameter %s", f.Name)
			}
			get, err := find(f.Type, f.Tag)
			if err != nil {
				return nil, err
			}
			fields[j] = get
		}
		b.args = append(b.args, func(c context.Context, in, out []reflect.Value) reflect.Value {
			v := reflect.New(dep).Elem()
			for j, get := range fields {
				if get != nil {
					v.Field(j).Set(get(c, in, out))
				}
			}
			return v
		})
	}
	return b, nil
}

func (b *hookBinding) callback(in, out []reflect.Value) func(context.Context) error {
	if b == nil {
		return nil
	}
	return func(ctx context.Context) error {
		args := make([]reflect.Value, len(b.args))
		for i, get := range b.args {
			args[i] = get(ctx, in, out)
		}
		result := b.fn.Call(args)
		if len(result) > 0 && !result[0].IsNil() {
			return result[0].Interface().(error)
		}
		return nil
	}
}
