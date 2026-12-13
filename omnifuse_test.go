package omnifuse_test

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	of "github.com/herlanai/omnifuse"
)

type db struct{ id int }
type repo struct{ conn *db }

func TestGraph(t *testing.T) {
	built := 0
	var first, second *db
	opts := []of.Option{
		of.Populate(&first),
		of.Invoke(func(r repo, d *db) {
			if r.conn != d || first != d {
				t.Fatal("singleton or invocation order")
			}
		}),
		of.Provide1(func(d *db) repo { return repo{d} }),
		of.Provide(func() (*db, error) { built++; return &db{built}, nil }),
		of.Provide0(func() int { panic("unused") }),
		of.Populate(&second),
	}
	if _, err := of.New(opts...); err != nil {
		t.Fatal(err)
	}
	prev := first
	if _, err := of.New(opts...); err != nil {
		t.Fatal(err)
	}
	if built != 2 || first == prev || first != second {
		t.Fatal("wrong singleton scope")
	}
}

func TestInterfaces(t *testing.T) {
	for _, input := range []io.Reader{nil, new(bytes.Buffer), (*bytes.Buffer)(nil)} {
		var r io.Reader
		_, err := of.New(of.Supply[io.Reader](input), of.Populate(&r), of.Invoke(func(a io.Reader) {
			if a != input || r != input {
				t.Fatal("interface identity")
			}
		}))
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestGraphErrors(t *testing.T) {
	var d *db
	for _, tc := range []struct {
		want string
		opts []of.Option
	}{
		{"duplicate", []of.Option{of.Supply(1), of.Provide0(func() int { return 0 })}},
		{"duplicate", []of.Option{of.Supply(new(of.Lifecycle))}},
		{"missing", []of.Option{of.Populate(&d)}},
		{"cycle", []of.Option{of.Provide1(func(r repo) *db { return r.conn }), of.Provide(func(d *db) repo { return repo{d} }), of.Populate(&d)}},
		{"invalid", []of.Option{{}}},
		{"nil", []of.Option{of.Populate[int](nil)}},
		{"nil", []of.Option{of.Provide1[int, int](nil)}},
		{"expected", []of.Option{of.Provide(nil)}},
		{"expected", []of.Option{of.Provide(func() {})}},
		{"expected", []of.Option{of.Provide(func() (int, string) { return 0, "" })}},
		{"expected", []of.Option{of.Invoke(func() int { return 0 })}},
		{"variadic", []of.Option{of.Invoke(func(...int) {})}},
	} {
		if app, err := of.New(tc.opts...); app != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("want %q, got %v", tc.want, err)
		}
	}
}

func TestWrappedError(t *testing.T) {
	cause := errors.New("offline")
	for _, opts := range [][]of.Option{
		{of.TryProvide0(func() (int, error) { return 0, cause }), of.Invoke1(func(int) { t.Fatal("ran") })},
		{of.Provide(func() (int, error) { return 0, cause }), of.Invoke(func(int) { t.Fatal("ran") })},
		{of.Supply(1), of.TryInvoke1(func(int) error { return cause })},
		{of.Invoke(func() error { return cause })},
	} {
		if _, err := of.New(opts...); !errors.Is(err, cause) {
			t.Fatalf("lost cause: %v", err)
		}
	}
}

func TestLargeGraph(t *testing.T) {
	opts := []of.Option{
		of.Supply(2), of.TryProvide1(func(i int) (float64, error) { return float64(i), nil }),
		of.Provide2(func(i int, f float64) bool { return float64(i) == f }),
		of.Provide3(func(i int, f float64, ok bool) string {
			if ok {
				return "ok"
			}
			return ""
		}),
	}
	called := 0
	for i := 0; i < 40; i++ {
		opts = append(opts, of.Invoke(func(s string, i int, f float64, ok bool, j int) error {
			if s != "ok" || i != j || !ok || f != 2 {
				t.Fatal("wrong dependencies")
			}
			called++
			return nil
		}))
	}
	if _, err := of.New(opts...); err != nil || called != 40 {
		t.Fatalf("calls=%d, err=%v", called, err)
	}
	if _, err := of.New(append(opts, of.Supply(3))...); err == nil {
		t.Fatal("accepted duplicate")
	}
}

func TestNonComparableTypes(t *testing.T) {
	var result map[string]int
	_, err := of.New(
		of.Supply([]int{42}),
		of.Provide(func(items []int) map[string]int { return map[string]int{"answer": items[0]} }),
		of.Populate(&result),
	)
	if err != nil || result["answer"] != 42 {
		t.Fatalf("result=%v, err=%v", result, err)
	}
}
