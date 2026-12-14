package omnifuse_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"

	of "github.com/herlanai/omnifuse"
)

func TestBuild(t *testing.T) {
	for i := 0; i < 2; i++ {
		d := &db{id: i}
		var first *repo
		var order string
		app, err := of.Build(
			func(r *repo) { first = r; order += "a" },
			func(conn *db) (*repo, error) { order += "c"; return &repo{conn}, nil },
			func() *string { panic("unused constructor") },
			d,
			func(r *repo, conn *db, lc *of.Lifecycle) error {
				if r != first || conn != d || r.conn != d {
					t.Fatal("lost singleton identity")
				}
				order += "b"
				lc.Append(of.StartStopHook(func() { order += "+" }, func() { order += "-" }))
				return nil
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		if err = app.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		if err = app.Stop(context.Background()); err != nil || order != "cab+-" {
			t.Fatal(order, err)
		}
	}
}

func TestBuildCallShapes(t *testing.T) {
	type a struct{ n int }
	type b struct{ *a }
	type c struct{ *b }
	type d struct{ *c }
	var called int
	for _, constructors := range [][]any{
		{func() *a { return &a{7} }, func(x *a) *b { return &b{x} },
			func(x *a, y *b) *c {
				if x != y.a {
					t.Fatal("bad b")
				}
				return &c{y}
			},
			func(x *a, y *b, z *c) *d {
				if x != y.a || y != z.b {
					t.Fatal("bad c")
				}
				return &d{z}
			}},
		{func() (*a, error) { return &a{7}, nil }, func(x *a) (*b, error) { return &b{x}, nil },
			func(x *a, y *b) (*c, error) { return &c{y}, nil },
			func(x *a, y *b, z *c) (*d, error) { return &d{z}, nil }},
	} {
		check := func(x *a, y *b, z *d) {
			if x != y.a || y != z.b || z.n != 7 {
				t.Fatal("bad arguments")
			}
			called++
		}
		items := append(constructors,
			func() { runtime.GC(); called++ }, func() error { called++; return nil },
			func(z *d) { called++; runtime.GC() }, func(z *d) error { called++; return nil },
			func(y *b, z *d) { check(y.a, y, z) }, func(y *b, z *d) error { check(y.a, y, z); return nil },
			check, func(x *a, y *b, z *d) error { check(x, y, z); return nil })
		if _, err := of.Build(items...); err != nil {
			t.Fatal(err)
		}
	}
	if called != 16 {
		t.Fatal(called)
	}
}

func (d *db) repository() *repo { return &repo{d} }

func TestResolve(t *testing.T) {
	d := &db{42}
	r, err := of.Resolve[*repo](d.repository)
	if err != nil || r.conn != d {
		t.Fatal(r, err)
	}
	var nilDB *db
	for _, v := range []any{nilDB, func() *db { return nil }} {
		got, err := of.Resolve[*db](v)
		if err != nil || got != nil {
			t.Fatal(got, err)
		}
	}
	buffer := new(bytes.Buffer)
	w, err := of.Resolve[io.Writer](of.Supply[io.Writer](buffer))
	if err != nil || w != buffer {
		t.Fatal(w, err)
	}
	n, err := of.Resolve[int](of.Supply(func() int { return 7 }), func(f func() int) int { return f() })
	if err != nil || n != 7 {
		t.Fatal(n, err)
	}
}

func TestBuildFallback(t *testing.T) {
	type params struct {
		of.In
		User  string `name:"user"`
		Count int
	}
	var got string
	_, err := of.Build(
		3,
		of.Annotated{Name: "user", Target: "Ada"},
		of.Decorate(func(n int) int { return n + 1 }),
		func(p params) (string, bool, error) { return strings.Repeat(p.User, p.Count), true, nil },
		of.Invoke(func(s string, ok bool) int {
			if ok {
				got = s
			}
			return len(s)
		}),
	)
	if err != nil || got != "AdaAdaAdaAda" {
		t.Fatal(got, err)
	}
	var calls int
	items := make([]any, 40)
	for i := range items {
		items[i] = func() { calls++ }
	}
	if _, err := of.Build(items...); err != nil || calls != len(items) {
		t.Fatal(calls, err)
	}
}

func TestBuildFailures(t *testing.T) {
	var missing func() *db
	for _, tc := range []struct {
		want  string
		items []any
	}{
		{"nil", []any{nil}},
		{"nil", []any{missing}},
		{"Private", []any{of.Private}},
		{"duplicate", []any{new(db), func() *db { return nil }}},
		{"duplicate", []any{new(of.Lifecycle)}},
		{"missing", []any{func(*db) {}}},
		{"cycle", []any{func(*db) *repo { return nil }, func(*repo) *db { return nil }, func(*db) {}}},
	} {
		if app, err := of.Build(tc.items...); app != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("want %s, got %v", tc.want, err)
		}
	}
	cause := errors.New("offline")
	fail := func() (*db, error) { return &db{}, cause }
	d, err := of.Resolve[*db](fail)
	if d != nil || !errors.Is(err, cause) {
		t.Fatal(d, err)
	}
	if err := of.Run(func() error { return cause }); !errors.Is(err, cause) {
		t.Fatal(err)
	}
	_, err = of.Build(of.RecoverFromPanics(), func() { panic(cause) })
	if !errors.Is(err, cause) {
		t.Fatal(err)
	}
}

func TestBuildConcurrentClosures(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// A reflect.MakeFunc closure must retain the correct call signature.
			fn := reflect.MakeFunc(reflect.TypeFor[func() *db](), func([]reflect.Value) []reflect.Value {
				return []reflect.Value{reflect.ValueOf(&db{i})}
			})
			d, err := of.Resolve[*db](fn.Interface())
			if err != nil || d == nil || d.id != i {
				t.Errorf("want %d, got %v (%v)", i, d, err)
			}
		}()
	}
	wg.Wait()
}

func TestRunBuildsAndStops(t *testing.T) {
	stopped := false
	err := of.Run(func(s of.Shutdowner, l *of.Lifecycle) {
		l.Append(of.StartStopHook(func() error { return s.Shutdown() }, func() { stopped = true }))
	})
	if err != nil || !stopped {
		t.Fatal(stopped, err)
	}
}
