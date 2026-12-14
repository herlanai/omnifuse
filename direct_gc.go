//go:build gc && (amd64 || arm64) && !purego

package omnifuse

import "unsafe"

type ptr = unsafe.Pointer

// gc stores a pointer or func value directly in an empty interface's data word. Keep
// that word (the closure, not its entry PC) as a GC-visible pointer. This
// requires gc's interface and call ABI. Use -tags purego for portable calls.
func directData(v any) ptr {
	return (*struct{ typ, data ptr })(unsafe.Pointer(&v)).data
}

// program.plan checks exact type identity on every edge. Each erased *T has
// the same calling convention and GC pointer map as unsafe.Pointer. Keep
// error intact and match the argument and result counts exactly.
func (c step) call(fn, a, b, third ptr) (ptr, error) {
	f := unsafe.Pointer(&fn)
	switch {
	case c.provider && c.fallible:
		switch c.arity {
		case 0:
			return (*(*func() (ptr, error))(f))()
		case 1:
			return (*(*func(ptr) (ptr, error))(f))(a)
		case 2:
			return (*(*func(ptr, ptr) (ptr, error))(f))(a, b)
		case 3:
			return (*(*func(ptr, ptr, ptr) (ptr, error))(f))(a, b, third)
		}
	case c.provider:
		switch c.arity {
		case 0:
			return (*(*func() ptr)(f))(), nil
		case 1:
			return (*(*func(ptr) ptr)(f))(a), nil
		case 2:
			return (*(*func(ptr, ptr) ptr)(f))(a, b), nil
		case 3:
			return (*(*func(ptr, ptr, ptr) ptr)(f))(a, b, third), nil
		}
	case c.fallible:
		switch c.arity {
		case 0:
			return nil, (*(*func() error)(f))()
		case 1:
			return nil, (*(*func(ptr) error)(f))(a)
		case 2:
			return nil, (*(*func(ptr, ptr) error)(f))(a, b)
		case 3:
			return nil, (*(*func(ptr, ptr, ptr) error)(f))(a, b, third)
		}
	default:
		switch c.arity {
		case 0:
			(*(*func())(f))()
		case 1:
			(*(*func(ptr))(f))(a)
		case 2:
			(*(*func(ptr, ptr))(f))(a, b)
		case 3:
			(*(*func(ptr, ptr, ptr))(f))(a, b, third)
		}
	}
	return nil, nil
}
