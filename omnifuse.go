// Package omnifuse assembles applications from Go values and functions.
package omnifuse

import "reflect"

// Option describes a module or a change to the default wiring rules.
type Option struct{ raw any }

// In marks a parameter struct whose fields are injected individually.
type In struct{}

// Out marks a result struct whose fields are provided individually.
type Out struct{}

var (
	inType    = reflect.TypeFor[In]()
	outType   = reflect.TypeFor[Out]()
	errorType = reflect.TypeFor[error]()
)

func special(t reflect.Type) bool {
	return t == dotType || t.Kind() == reflect.Struct && (IsIn(t) || IsOut(t))
}

// Build registers values and constructors, then runs initializers in order.
// A function that returns nothing or just an error is an initializer.
// Other functions are lazy constructors, optionally returning a final error.
// Dependencies match by type, then by a unique implementation of a non-empty
// interface. Each application builds its own instances. Call app.Run to start
// lifecycle hooks and wait for shutdown.
//
// On gc/amd64 and gc/arm64, small pointer-only graphs use an unsafe direct
// call path. Build with -tags purego to use portable calls throughout.
func Build(items ...any) (*App, error) { return buildItems(items) }

// Validate checks the same declarations as Build without calling user code.
func Validate(items ...any) error {
	_, err := build(items, true)
	return err
}

func initializer(t reflect.Type) bool {
	return t.NumOut() == 0 || t.NumOut() == 1 && t.Out(0).Implements(errorType)
}
