package omnifuse

import "errors"

func dependency[T any](g *graph) (T, error) {
	v, err := g.resolve(keyOf[T]())
	if v == nil {
		var zero T
		return zero, err
	}
	return v.(T), nil
}

func invalid() Option { return Option{raw: errors.New("nil function")} }

// Provide0 registers a zero-argument constructor.
func Provide0[T any](fn func() T) Option {
	if fn == nil {
		return invalid()
	}
	if extended[T]() {
		return provider[T](fn)
	}
	return Option{raw: fn, out: keyOf[T](), call: func(*graph) (any, error) { return fn(), nil }}
}

// TryProvide0 registers a fallible zero-argument constructor.
func TryProvide0[T any](fn func() (T, error)) Option {
	if fn == nil {
		return invalid()
	}
	if extended[T]() {
		return provider[T](fn)
	}
	return Option{raw: fn, out: keyOf[T](), call: func(*graph) (any, error) { return fn() }}
}

// Provide1 registers a constructor with one dependency.
func Provide1[A, T any](fn func(A) T) Option {
	if fn == nil {
		return invalid()
	}
	if extended[A]() || extended[T]() {
		return provider[T](fn)
	}
	return Option{raw: fn, out: keyOf[T](), call: func(g *graph) (any, error) {
		a, err := dependency[A](g)
		if err != nil {
			return nil, err
		}
		return fn(a), nil
	}}
}

// TryProvide1 registers a fallible constructor with one dependency.
func TryProvide1[A, T any](fn func(A) (T, error)) Option {
	if fn == nil {
		return invalid()
	}
	if extended[A]() || extended[T]() {
		return provider[T](fn)
	}
	return Option{raw: fn, out: keyOf[T](), call: func(g *graph) (any, error) {
		a, err := dependency[A](g)
		if err != nil {
			return nil, err
		}
		return fn(a)
	}}
}

// Provide2 registers a constructor with two dependencies.
func Provide2[A, B, T any](fn func(A, B) T) Option {
	if fn == nil {
		return invalid()
	}
	return TryProvide2(func(a A, b B) (T, error) { return fn(a, b), nil })
}

// TryProvide2 registers a fallible constructor with two dependencies.
func TryProvide2[A, B, T any](fn func(A, B) (T, error)) Option {
	if fn == nil {
		return invalid()
	}
	if extended[A]() || extended[B]() || extended[T]() {
		return provider[T](fn)
	}
	return Option{raw: fn, out: keyOf[T](), call: func(g *graph) (any, error) {
		a, err := dependency[A](g)
		if err != nil {
			return nil, err
		}
		b, err := dependency[B](g)
		if err != nil {
			return nil, err
		}
		return fn(a, b)
	}}
}

// Provide3 registers a constructor with three dependencies.
func Provide3[A, B, C, T any](fn func(A, B, C) T) Option {
	if fn == nil {
		return invalid()
	}
	return TryProvide3(func(a A, b B, c C) (T, error) { return fn(a, b, c), nil })
}

// TryProvide3 registers a fallible constructor with three dependencies.
func TryProvide3[A, B, C, T any](fn func(A, B, C) (T, error)) Option {
	if fn == nil {
		return invalid()
	}
	if extended[A]() || extended[B]() || extended[C]() || extended[T]() {
		return provider[T](fn)
	}
	return Option{raw: fn, out: keyOf[T](), call: func(g *graph) (any, error) {
		a, err := dependency[A](g)
		if err != nil {
			return nil, err
		}
		b, err := dependency[B](g)
		if err != nil {
			return nil, err
		}
		c, err := dependency[C](g)
		if err != nil {
			return nil, err
		}
		return fn(a, b, c)
	}}
}

// Invoke1 runs a function with one dependency.
func Invoke1[A any](fn func(A)) Option {
	if fn == nil {
		return invalid()
	}
	if extended[A]() {
		return Option{raw: fn}
	}
	return Option{raw: fn, call: func(g *graph) (any, error) {
		a, err := dependency[A](g)
		if err != nil {
			return nil, err
		}
		fn(a)
		return nil, nil
	}}
}

// TryInvoke1 runs a fallible function with one dependency.
func TryInvoke1[A any](fn func(A) error) Option {
	if fn == nil {
		return invalid()
	}
	if extended[A]() {
		return Option{raw: fn}
	}
	return Option{raw: fn, call: func(g *graph) (any, error) {
		a, err := dependency[A](g)
		if err != nil {
			return nil, err
		}
		return nil, fn(a)
	}}
}
