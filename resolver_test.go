package omnifuse_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	of "github.com/herlanai/omnifuse"
)

func TestScopeChain(t *testing.T) {
	var values []string
	collect := of.Invoke1(func(s string) { values = append(values, s) })
	opts := of.Options(
		of.Supply("a"),
		of.Decorate(func(v string) string { return v + "b" }),
		of.Module("one",
			of.Decorate(func(v string) string { return v + "c" }),
			of.Module("nested", of.Decorate(func(v string) string { return v + "d" }), collect),
			collect),
		of.Module("two", of.Replace("x"), collect),
		collect,
	)
	if err := of.ValidateApp(opts); err != nil || len(values) != 0 {
		t.Fatal(err, values)
	}
	if _, err := of.New(opts); err != nil {
		t.Fatal(err)
	}
	if strings.Join(values, "/") != "abcd/abc/x/ab" {
		t.Fatal(values)
	}
}

func TestNestedObjectsAndSoftGroups(t *testing.T) {
	type Pair struct {
		of.Out
		Label string `name:"n"`
		Items []int  `group:"numbers,flatten"`
	}
	type Result struct {
		of.Out
		Pair Pair
		More int `group:"numbers"`
	}
	type Names struct {
		of.In
		Label string `name:"n"`
	}
	type Args struct {
		of.In   `ignore-unexported:"true"`
		Items   []int `group:"numbers,soft"`
		Names   Names
		ignored bool
	}
	if !of.IsIn(Args{}) || !of.IsOut(reflect.TypeFor[Result]()) || of.IsOut(nil) {
		t.Fatal("markers")
	}
	var got Args
	calls := 0
	opts := of.Options(of.Provide0(func() Result {
		calls++
		return Result{Pair: Pair{Label: "ok", Items: []int{1, 2}}, More: 3}
	}), of.Populate(&got))
	if err := of.ValidateApp(opts); err != nil || calls != 0 {
		t.Fatal(err, calls)
	}
	for i := 1; i <= 2; i++ {
		if _, err := of.New(opts); err != nil {
			t.Fatal(err)
		}
		if calls != i || got.Names.Label != "ok" || len(got.Items) != 3 {
			t.Fatal(calls, got)
		}
	}
}

func TestScopeGroupDecorator(t *testing.T) {
	type args struct {
		of.In
		Values []int `group:"a"`
	}
	type result struct {
		of.Out
		Values []int `group:"a"`
	}
	var child, parent args
	_, err := of.New(
		of.Supply(of.Annotated{Group: "a", Target: 1}),
		of.Module("m", of.Supply(of.Annotated{Group: "a", Target: 2}, of.Private),
			of.Decorate(func(in args) result {
				return result{Values: []int{in.Values[0] + in.Values[1]}}
			}),
			of.Populate(&child)),
		of.Populate(&parent))
	if err != nil || !reflect.DeepEqual(parent.Values, []int{1}) || !reflect.DeepEqual(child.Values, []int{3}) {
		t.Fatal(err, parent, child)
	}
}

func TestScopedErrors(t *testing.T) {
	type badGroup struct {
		of.In
		Value int `group:"g"`
	}
	type badOptional struct {
		of.In
		Value int `optional:"invalid"`
	}
	type hidden struct {
		of.In
		value int
	}
	type mixed struct {
		of.Out
		Value int `name:"n" group:"g"`
	}
	for _, o := range []of.Option{
		of.Invoke1(func(badGroup) {}), of.Invoke1(func(badOptional) {}), of.Invoke1(func(hidden) {}),
		of.Provide0(func() mixed { return mixed{} }),
		of.Decorate(func(int) int { return 1 }, func(int) int { return 2 }),
		of.Module("a", of.Provide(func() (int, error) { return 0, nil }, of.Private), of.Module("b", of.Invoke(func(string) {}))),
	} {
		if err := of.ValidateApp(o); err == nil {
			t.Fatalf("unexpectedly valid: %+v", o)
		}
	}
	_, err := of.New(of.Module("cycle",
		of.Provide(func(a int) string { return "" }, func(s string) int { return 1 }),
		of.Invoke1(func(int) {})))
	dot, e := of.VisualizeError(err)
	if e != nil || !strings.Contains(err.Error(), "dependency cycle") || !strings.Contains(dot, " -> ") || !strings.Contains(dot, "color=red") {
		t.Fatal(err, dot, e)
	}
}

func TestScopedPanicAndFailure(t *testing.T) {
	cause := errors.New("failed")
	for _, opt := range []of.Option{
		of.Provide0(func() int { panic(cause) }),
		of.TryProvide0(func() (int, error) { return 0, cause }),
		of.Options(of.Supply(2), of.Decorate(func(int) int { panic(cause) })),
	} {
		_, err := of.New(of.RecoverFromPanics(), opt, of.Invoke1(func(int) { t.Fatal("ran") }))
		if !errors.Is(err, cause) {
			t.Fatal(err)
		}
	}
}
