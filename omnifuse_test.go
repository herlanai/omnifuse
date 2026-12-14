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
	opts := []any{
		of.Into(&first),
		func(r repo, d *db) {
			if r.conn != d || first != d {
				t.Fatal("singleton or invocation order")
			}
		},
		func(d *db) repo { return repo{d} },
		func() (*db, error) { built++; return &db{built}, nil },
		func() int { panic("unused") },
		of.Into(&second),
	}
	if _, err := of.Build(opts...); err != nil {
		t.Fatal(err)
	}
	prev := first
	if _, err := of.Build(opts...); err != nil {
		t.Fatal(err)
	}
	if built != 2 || first == prev || first != second {
		t.Fatal("wrong singleton scope")
	}
}

func TestInterfaces(t *testing.T) {
	for _, input := range []io.Reader{nil, new(bytes.Buffer), (*bytes.Buffer)(nil)} {
		var r io.Reader
		_, err := of.Build(of.Bind[io.Reader](input), of.Into(&r), func(a io.Reader) {
			if a != input || r != input {
				t.Fatal("interface identity")
			}
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestGraphErrors(t *testing.T) {
	var d *db
	for _, tc := range []struct {
		want string
		opts []any
	}{
		{"duplicate", []any{1, func() int { return 0 }}},
		{"duplicate", []any{new(of.Lifecycle)}},
		{"missing", []any{of.Into(&d)}},
		{"cycle", []any{func(r repo) *db { return r.conn }, func(d *db) repo { return repo{d} }, of.Into(&d)}},
		{"invalid", []any{of.Option{}}},
		{"nil", []any{of.Into[int](nil)}},
		{"nil", []any{(func(int) int)(nil)}},
		{"nil", []any{nil}},
	} {
		if app, err := of.Build(tc.opts...); app != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("want %q, got %v", tc.want, err)
		}
	}
}

func TestWrappedError(t *testing.T) {
	cause := errors.New("offline")
	for _, opts := range [][]any{
		{func() (*db, error) { return nil, cause }, func(*db) { t.Fatal("ran") }},
		{func() (int, error) { return 0, cause }, func(int) { t.Fatal("ran") }},
		{1, func(int) error { return cause }},
		{func() error { return cause }},
	} {
		if _, err := of.Build(opts...); !errors.Is(err, cause) {
			t.Fatalf("lost cause: %v", err)
		}
	}
}

func TestLargeGraph(t *testing.T) {
	opts := []any{
		2, func(i int) (float64, error) { return float64(i), nil },
		func(i int, f float64) bool { return float64(i) == f },
		func(i int, f float64, ok bool) string {
			if ok {
				return "ok"
			}
			return ""
		},
	}
	called := 0
	for i := 0; i < 40; i++ {
		opts = append(opts, func(s string, i int, f float64, ok bool, j int) error {
			if s != "ok" || i != j || !ok || f != 2 {
				t.Fatal("wrong dependencies")
			}
			called++
			return nil
		})
	}
	if _, err := of.Build(opts...); err != nil || called != 40 {
		t.Fatalf("calls=%d, err=%v", called, err)
	}
	if _, err := of.Build(append(opts, 3)...); err == nil {
		t.Fatal("accepted duplicate")
	}
}

func TestNonComparableTypes(t *testing.T) {
	var result map[string]int
	_, err := of.Build(
		[]int{42},
		func(items []int) map[string]int { return map[string]int{"answer": items[0]} },
		of.Into(&result),
	)
	if err != nil || result["answer"] != 42 {
		t.Fatalf("result=%v, err=%v", result, err)
	}
}
