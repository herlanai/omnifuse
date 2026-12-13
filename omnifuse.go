// Package omnifuse wires Go constructors into application-scoped singletons.
package omnifuse

import (
	"fmt"
	"reflect"
)

// Option describes a provider or an invocation. Options can be reused across apps.
type Option struct {
	out  key // nil for invocations
	call func(*graph) (any, error)
	raw  any // original function or an extended option
}

// In and Out describe tagged parameter and result objects.
type In struct{}
type Out struct{}

// special reports types requiring the scoped resolver.
func special(t reflect.Type) bool {
	return t == dotType || t.Kind() == reflect.Struct && (IsIn(t) || IsOut(t))
}

func extended[T any]() bool { return special(reflect.TypeFor[T]()) }

func provider[T any](fn any) Option { return Option{out: keyOf[T](), raw: fn} }

type graph struct {
	options []Option
	nodes   []node
	index   map[key]int
	app     *App
}

type node struct {
	value           any
	visiting, ready bool
}

// A typed nil *T is comparable even when T is a slice, map or interface.
// Distinct types fail equality at the interface type check.
type key any

func keyOf[T any]() key          { return (*T)(nil) }
func keyType(k key) reflect.Type { return reflect.TypeOf(k).Elem() }

var lifeKey = keyOf[*Lifecycle]()

// New registers all providers, then runs invocations in order. Only reachable
// constructors run. If initialization fails, discard any partially populated values.
func New(options ...Option) (*App, error) {
	for _, o := range options {
		if o.call == nil {
			if _, ok := o.raw.(bundle); ok {
				return New(flatten(options)...)
			}
			return build(options, false)
		}
	}
	app := newApp()
	g := graph{options: options, nodes: make([]node, len(options)), app: app}
	if len(options) > 32 {
		g.index = make(map[key]int, len(options))
	}
	for i, o := range options {
		if o.out == nil {
			continue
		}
		if o.out == lifeKey || o.out == shutdownKey || g.find(o.out, i) >= 0 {
			return nil, fmt.Errorf("omnifuse: duplicate provider for %v", keyType(o.out))
		}
		if g.index != nil {
			g.index[o.out] = i
		}
	}
	defer app.life.seal()
	for i, o := range options {
		if o.out != nil {
			continue
		}
		if _, err := o.call(&g); err != nil {
			return nil, resolutionError(options, fmt.Errorf("omnifuse: invocation %d: %w", i, err))
		}
	}
	return app, nil
}

// Linear scans avoid building a map for small graphs.
func (g *graph) find(t key, limit int) int {
	if g.index != nil {
		if i, ok := g.index[t]; ok {
			return i
		}
	} else {
		for i := 0; i < limit; i++ {
			if g.options[i].out == t {
				return i
			}
		}
	}
	return -1
}

func (g *graph) resolve(t key) (any, error) {
	if t == lifeKey {
		return &g.app.life, nil
	}
	if t == shutdownKey {
		return g.app, nil
	}
	i := g.find(t, len(g.options))
	if i < 0 {
		return nil, fmt.Errorf("missing provider for %v", keyType(t))
	}
	n := &g.nodes[i]
	if n.ready {
		return n.value, nil
	}
	if n.visiting {
		return nil, fmt.Errorf("dependency cycle at %v", keyType(t))
	}
	n.visiting = true
	v, err := g.options[i].call(g)
	if err != nil {
		return nil, fmt.Errorf("building %v: %w", keyType(t), err)
	}
	n.value, n.ready, n.visiting = v, true, false
	return v, nil
}
