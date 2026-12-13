// Package omnifuse wires Go constructors into application-scoped singletons.
package omnifuse

import (
	"errors"
	"fmt"
	"reflect"
)

// Option describes a provider or an invocation. Options can be reused across apps.
type Option struct {
	out  key // nil for invocations
	call func(*graph) (any, error)
	err  error
}

// Supply registers an existing value by its static type, including interface types.
func Supply[T any](v T) Option {
	return Option{out: keyOf[T](), call: func(*graph) (any, error) { return v, nil }}
}

// Populate assigns the resolved singleton to dst during New.
func Populate[T any](dst *T) Option {
	if dst == nil {
		return Option{err: errors.New("nil Populate destination")}
	}
	return Invoke1(func(v T) { *dst = v })
}

type graph struct {
	options []Option
	nodes   []node
	index   map[key]int
	life    *Lifecycle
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
	app := new(App)
	g := graph{options: options, nodes: make([]node, len(options)), life: &app.life}
	if len(options) > 32 {
		g.index = make(map[key]int, len(options))
	}
	for i, o := range options {
		if o.err != nil {
			return nil, fmt.Errorf("omnifuse: option %d: %w", i, o.err)
		}
		if o.call == nil {
			return nil, fmt.Errorf("omnifuse: invalid option %d", i)
		}
		if o.out == nil {
			continue
		}
		if o.out == lifeKey || g.find(o.out, i) >= 0 {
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
			return nil, fmt.Errorf("omnifuse: invocation %d: %w", i, err)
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
		return g.life, nil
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
