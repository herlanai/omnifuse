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

type privateOption struct{}

// Private restricts providers in a Provide or Supply call to their module and its children.
var Private privateOption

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
	values              map[dep][]binding
	changes             map[dep]binding
	calls               []*callSite
	loggerCall          *callSite
	logger              any
	log                 EventLogger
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
type bundle []Option

func configure(f directive) Option { return Option{raw: f} }
func (m *module) provide(fn any, private bool) {
	m.providers = append(m.providers, registration{fn, private})
}
func (m *module) apply(opts []Option) {
	for i, o := range opts {
		switch v := o.raw.(type) {
		case bundle:
			m.apply(v)
		case directive:
			v(m)
		case nil:
			m.plan.errs = append(m.plan.errs, fmt.Errorf("invalid option %d", i))
		case error:
			m.plan.errs = append(m.plan.errs, v)
		default:
			if o.out != nil {
				m.provide(v, false)
			} else {
				m.invokes = append(m.invokes, v)
			}
		}
	}
}

// Options bundles options without adding a scope.
func Options(opts ...Option) Option { return Option{raw: flatten(opts)} }

func flatten(opts []Option) bundle {
	var flat bundle
	for i, o := range opts {
		if nested, ok := o.raw.(bundle); ok {
			if flat == nil {
				flat = make(bundle, 0, len(opts))
				flat = append(flat, opts[:i]...)
			}
			flat = append(flat, nested...)
		} else if flat != nil {
			flat = append(flat, o)
		}
	}
	if flat == nil {
		flat = opts
	}
	return flat
}

// Module groups options in a child scope. Child invocations run before parent invocations.
func Module(name string, opts ...Option) Option {
	return configure(func(m *module) {
		child := &module{name: name, plan: m.plan, parent: m}
		child.apply(opts)
		m.children = append(m.children, child)
	})
}

// Decorate transforms existing dependencies within this module.
func Decorate(fns ...any) Option {
	return configure(func(m *module) { m.decorators = append(m.decorators, fns...) })
}

// Replace substitutes values in the current scope.
func Replace(values ...any) Option {
	fns := make([]any, len(values))
	for i, v := range values {
		fns[i] = constant(v)
	}
	return Decorate(fns...)
}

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

// ValidateApp checks the graph without executing user code or populating targets.
func ValidateApp(opts ...Option) error { _, err := build(opts, true); return err }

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

func build(opts []Option, dry bool) (app *App, err error) {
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

type discardLogger struct{}

func (discardLogger) LogEvent(Event) {}

var NopLogger = WithLogger(func() EventLogger { return discardLogger{} })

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

// Printer is implemented by log.Logger.
type Printer interface{ Printf(string, ...any) }
type printerLogger struct{ Printer }

func (l printerLogger) LogEvent(e Event) {
	l.Printf("[omnifuse] %s %s %T err=%v", e.Module, e.Kind, e.Target, e.Err)
}

// Logger adapts a printf-style logger to WithLogger.
func Logger(p Printer) Option { return WithLogger(func() EventLogger { return printerLogger{p} }) }

// On a fast-path failure, render diagnostics without running constructors again.
func resolutionError(opts []Option, cause error) error {
	if err := ValidateApp(opts...); err != nil {
		if dot, e := VisualizeError(err); e == nil {
			return &graphError{cause, dot}
		}
	}
	return cause
}
