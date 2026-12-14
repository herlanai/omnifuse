package omnifuse

import (
	"errors"
	"fmt"
	"reflect"
	"time"
)

// DotGraph is the application's dependency graph in Graphviz DOT format.
type DotGraph string

var dotType = reflect.TypeFor[DotGraph]()

type registration struct {
	target  any
	private bool
}
type module struct {
	name                string
	plan                *plan
	children            []*module
	providers           []registration
	decorators, invokes []any
	parent              *module

	candidates []binding
	values     map[dep][]binding
	changes    map[dep]binding
	calls      []*callSite
	loggerCall *callSite
	logger     any
	log        EventLogger
}
type plan struct {
	app      *App
	root     *module
	errs     []error
	handlers []ErrorHandler
	recover  bool
	dry      bool
	sites    []*callSite
}

type directive func(*module)

func configure(f directive) Option { return Option{raw: f} }
func (m *module) provide(fn any, private bool) {
	m.providers = append(m.providers, registration{fn, private})
}

// Module uses the same declarations as Build. Its initializers run before
// those of its parent. Only Local dependencies stay inside the module.
func Module(name string, items ...any) Option { return Option{raw: scope{name, items}} }

type scope struct {
	name  string
	items []any
}

func (m *module) apply(items []any) {
	for i, item := range items {
		switch v := item.(type) {
		case Option:
			switch o := v.raw.(type) {
			case scope:
				child := &module{name: o.name, parent: m, plan: m.plan}
				child.apply(o.items)
				m.children = append(m.children, child)
			case local:
				if o.typ.Kind() == reflect.Func {
					m.provide(o.value, true)
				} else {
					m.provide(supplied(o), true)
				}
			case supplied, *component:
				m.provide(o, false)
			case directive:
				o(m)
			default:
				m.plan.errs = append(m.plan.errs, fmt.Errorf("%s: invalid option %d", m.name, i))
			}
		case nil:
			m.plan.errs = append(m.plan.errs, fmt.Errorf("%s: untyped nil at item %d, use Bind[T](nil)", m.name, i))
		default:
			t := reflect.TypeOf(item)
			switch {
			case t.Kind() != reflect.Func:
				m.provide(supplied{t, item}, false)
			case initializer(t):
				m.invokes = append(m.invokes, item)
			default:
				m.provide(item, false)
			}
		}
	}
}

// Decorate transforms existing dependencies within this module.
func Decorate(fns ...any) Option {
	return configure(func(m *module) { m.decorators = append(m.decorators, fns...) })
}

// Replace overrides the binding for T within this module.
func Replace[T any](value T) Option { return Decorate(func() T { return value }) }

// Error aborts initialization with the supplied non-nil errors.
func Error(errs ...error) Option {
	return configure(func(m *module) { m.plan.errs = append(m.plan.errs, errs...) })
}

// ErrorHandler receives initialization failures.
type ErrorHandler interface{ HandleError(error) }

// ErrorHook registers initialization error handlers.
func ErrorHook(handlers ...ErrorHandler) Option {
	return configure(func(m *module) { m.plan.handlers = append(m.plan.handlers, handlers...) })
}

// RecoverFromPanics turns panics in constructors, decorators and invocations into errors.
func RecoverFromPanics() Option { return configure(func(m *module) { m.plan.recover = true }) }

// StartTimeout sets the startup deadline used by Run.
func StartTimeout(d time.Duration) Option {
	return configure(func(m *module) { m.plan.app.startTimeout = d })
}

// StopTimeout sets the cleanup deadline used by Run and rollback.
func StopTimeout(d time.Duration) Option {
	return configure(func(m *module) { m.plan.app.stopTimeout = d })
}

type graphError struct {
	error
	dot string
}

func (e *graphError) Unwrap() error { return e.error }

// VisualizeError returns a DOT graph for a failed dependency resolution.
func VisualizeError(err error) (string, error) {
	var e *graphError
	if !errors.As(err, &e) {
		return "", errors.New("omnifuse: no graph for this error")
	}
	return e.dot, nil
}

func build(opts []any, dry bool) (app *App, err error) {
	p := &plan{app: newApp(), dry: dry}
	defer p.app.life.seal()
	root := &module{name: "root", plan: p}
	p.root = root
	root.apply(opts)
	defer func() {
		if err != nil {
			err = fmt.Errorf("omnifuse: %w", err)
			if !dry {
				for _, h := range p.handlers {
					h.HandleError(err)
				}
			}
		}
	}()
	if err = errors.Join(p.errs...); err != nil {
		return nil, err
	}
	for _, fn := range []any{
		func() *Lifecycle { return &p.app.life },
		func() Shutdowner { return p.app },
		func() DotGraph { return DotGraph(p.dot(nil)) },
	} {
		if _, err = root.add(fn, provide, false); err != nil {
			return nil, err
		}
	}
	if err = root.register(); err == nil {
		err = root.run(nil)
	}
	if err != nil {
		return nil, &graphError{err, p.dot(err)}
	}
	return p.app, nil
}

func (m *module) register() error {
	for _, r := range m.providers {
		if _, err := m.add(r.target, provide, r.private); err != nil {
			return err
		}
	}
	for _, d := range m.decorators {
		if _, err := m.add(d, decorate, false); err != nil {
			return err
		}
	}
	if m.logger != nil {
		c, err := m.add(m.logger, logConstructor, false)
		if err != nil {
			return err
		}
		m.loggerCall = c
	}
	for _, inv := range m.invokes {
		c, err := m.add(inv, invoke, false)
		if err != nil {
			return err
		}
		m.calls = append(m.calls, c)
	}
	for _, child := range m.children {
		if err := child.register(); err != nil {
			return err
		}
	}
	return nil
}

// Event describes an operation performed by the framework.
type Event struct {
	Module, Kind string
	Target       any
	Err          error
}
type EventLogger interface{ LogEvent(Event) }

// WithLogger accepts a constructor returning EventLogger, optionally with an error.
func WithLogger(constructor any) Option { return configure(func(m *module) { m.logger = constructor }) }

func (m *module) run(parent EventLogger) error {
	m.log = parent
	if c := m.loggerCall; c != nil {
		if err := c.execute(); err != nil {
			return err
		}
		if !m.plan.dry {
			m.log, _ = c.results[0].Interface().(EventLogger)
		}
	}
	if m.log != nil {
		if m.plan.root == m {
			m.plan.app.log = m.log
		}
		for _, r := range m.providers {
			m.log.LogEvent(Event{Module: m.name, Kind: "provide", Target: r.target})
		}
		for _, d := range m.decorators {
			m.log.LogEvent(Event{Module: m.name, Kind: "decorate", Target: d})
		}
	}
	for _, child := range m.children {
		if err := child.run(m.log); err != nil {
			return err
		}
	}
	for i, c := range m.calls {
		err := c.execute()
		inv := m.invokes[i]
		if m.log != nil {
			m.log.LogEvent(Event{Module: m.name, Kind: "invoke", Target: inv, Err: err})
		}
		if err != nil {
			return fmt.Errorf("%s: %w", m.name, err)
		}
	}
	return nil
}
