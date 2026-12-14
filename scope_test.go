package omnifuse_test

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	of "github.com/herlanai/omnifuse"
)

type dialect interface{ Driver() string }
type sqlite string

func (s sqlite) Driver() string { return string(s) }

type reader interface{ Read() int }
type writer interface{ Write(int) }
type productStore interface{ Product() string }
type dataStore struct {
	value int
	d     dialect
}

func (s *dataStore) Read() int                  { return s.value }
func (s *dataStore) Write(n int)                { s.value = n }
func (s *dataStore) Product() string            { return s.d.Driver() }
func (s *dataStore) New(n int, d dialect) error { s.value = n; s.d = d; return nil }

type otherReader int

func (r otherReader) Read() int { return int(r) }

func TestScopeInterfaces(t *testing.T) {
	for _, component := range []bool{false, true} {
		n := 0
		var provider any = func(i int, d dialect) (*dataStore, error) { n++; return &dataStore{i, d}, nil }
		if component {
			provider = of.Component[dataStore]()
		}
		var d dialect = sqlite("test")
		scope := of.Module("infra", 5, of.Local(d), provider)
		var prev *dataStore
		consume := func(s *dataStore, r reader, w writer, p productStore) {
			if s == prev || r != s || w != s || p != s || p.Product() != "test" || r.Read() != 5 {
				t.Fatal("incorrect identity or input")
			}
			w.Write(8)
			if r.Read() != 8 {
				t.Fatal("instance not shared")
			}
			prev = s
		}
		if err := of.Validate(scope, consume); err != nil || n != 0 || prev != nil {
			t.Fatal(err, n)
		}
		if _, err := of.Build(scope); err != nil || n != 0 {
			t.Fatal("eager constructor", err)
		}
		for i := 0; i < 3; i++ {
			last := prev
			if _, err := of.Build(scope, consume); err != nil || last == prev {
				t.Fatal(err)
			}
		}
		if _, err := of.Build(scope, of.RecoverFromPanics(), consume); err != nil {
			t.Fatal(err)
		}
		if !component && n != 4 {
			t.Fatal(n)
		}
		if _, err := of.Build(scope, func(dialect) {}); err == nil || !strings.Contains(err.Error(), "missing") {
			t.Fatal("private value escaped", err)
		}
	}
}

func TestScopeAmbiguityAndExplicitBinding(t *testing.T) {
	scope := of.Module("infra", &dataStore{}, otherReader(2))
	for _, err := range []error{
		of.Validate(scope, func(reader) {}),
		func() error { _, err := of.Build(scope, func(reader) {}); return err }(),
	} {
		if err == nil || !strings.Contains(err.Error(), "ambiguous") || !strings.Contains(err.Error(), "otherReader") || !strings.Contains(err.Error(), "dataStore") {
			t.Fatal(err)
		}
	}
	var r reader
	_, err := of.Build(scope, of.Bind[reader](otherReader(7)), of.Into(&r))
	if err != nil || r.Read() != 7 {
		t.Fatal(r, err)
	}
	if _, err = of.Build(of.Module("a", &dataStore{}), func(any) {}); err == nil {
		t.Fatal("empty interface inferred")
	}
	if _, err = of.Build(&dataStore{}, func(r reader) {
		if r.Read() != 0 {
			t.Fatal("root binding")
		}
	}); err != nil {
		t.Fatal(err)
	}
}

func TestScopeVisibility(t *testing.T) {
	var child, parent reader
	_, err := of.Build(
		of.Module("infra", of.Local(otherReader(3)), &dataStore{value: 1},
			of.Module("child", func(r reader) { child = r })),
		func(r reader) { parent = r },
	)
	if err != nil || child.Read() != 3 || parent.Read() != 1 {
		t.Fatal(child, parent, err)
	}
	if _, err = of.Build(of.Module("a", of.Local(otherReader(1))), of.Module("b", func(reader) {})); err == nil {
		t.Fatal("private implementation leaked to sibling")
	}
	var missing dialect
	var v *dataStore
	_, err = of.Build(of.Module("a", 1, of.Local(missing), of.Component[dataStore]()), of.Into(&v))
	if err != nil || v.d != nil {
		t.Fatal(v, err)
	}
}

func TestScopeDecoration(t *testing.T) {
	replacement := &dataStore{value: 42}
	_, err := of.Build(of.Module("infra", &dataStore{}), of.Replace(replacement), func(r reader, s *dataStore) {
		if r != s || s != replacement {
			t.Fatal("decorator bypassed")
		}
	})
	if err != nil {
		t.Fatal(err)
	}
}

type factory struct{ value int }

func (factory) New(n int) *factory { return &factory{n} }

type invalidNew struct{}

func (invalidNew) New() {}

type failingNew struct{}

var errNew = errors.New("new failed")

func (*failingNew) New() error { return errNew }

func TestComponent(t *testing.T) {
	for _, o := range []any{of.Component[*dataStore](), of.Component[db](), of.Component[invalidNew]()} {
		if err := of.Validate(o); err == nil {
			t.Fatal("invalid component")
		}
	}
	var f *factory
	_, err := of.Build(4, of.Component[factory](), of.Into(&f))
	if err != nil || f.value != 4 {
		t.Fatal(f, err)
	}
	for _, item := range []any{of.Component[failingNew](), of.Module("a", func() (*failingNew, error) { return nil, errNew })} {
		if _, err = of.Build(item, func(*failingNew) { t.Fatal("failed constructor called consumer") }); !errors.Is(err, errNew) {
			t.Fatal(err)
		}
	}
	if err := of.Validate(of.Component[failingNew](), func(*failingNew) {}); err != nil {
		t.Fatal(err)
	}
}

func TestScopeReuseConcurrent(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			owner := fmt.Sprint(i)
			var d dialect = sqlite(owner)
			opt := of.Module("db", of.Local(d), func(v dialect) *dataStore { return &dataStore{i, v} })
			var r reader
			_, err := of.Build(opt, of.Into(&r))
			if err != nil || r.Read() != i || r.(*dataStore).Product() != owner {
				t.Errorf("%d: %v %v", i, r, err)
			}
		}()
	}
	wg.Wait()
}
