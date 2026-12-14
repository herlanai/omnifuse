package bench

import (
	"context"
	"reflect"
	"sort"
	"testing"

	of "github.com/herlanai/omnifuse"
)

// The same graph is built with both APIs. No order is assumed for a value group.
type observations struct {
	Name   string
	Items  []int
	Absent bool
	Order  []string
	Count  int
}

func candidate() (observations, error) {
	var o observations
	type params struct {
		of.In
		Name     string `name:"n"`
		Group    []int  `group:"g"`
		Optional *store `optional:"true"`
	}
	type group struct {
		of.Out
		Items []int `group:"g,flatten"`
	}
	app, err := of.Build(
		struct {
			of.Out
			Name string `name:"n"`
		}{Name: "demo"}, "root",
		of.Module("child",
			of.Local(func() bool { return true }),
			of.Decorate(func(s string) string { return s + "/child" }),
			func(s string, _ bool) { o.Order = append(o.Order, s) }),
		func() (group, float64) { o.Count++; return group{Items: []int{2, 1}}, 3 },
		func(p params, _ float64, s string, l *of.Lifecycle) {
			o.Name, o.Items, o.Absent = p.Name, p.Group, p.Optional == nil
			o.Order = append(o.Order, s)
			l.Append(of.StartStopHook(func() { o.Order = append(o.Order, "start") }, func() { o.Order = append(o.Order, "stop") }))
		})
	if err != nil {
		return o, err
	}
	return run(app, &o)
}

func run(app application, o *observations) (observations, error) {
	ctx := context.Background()
	if err := app.Start(ctx); err != nil {
		return *o, err
	}
	err := app.Stop(ctx)
	sort.Ints(o.Items)
	return *o, err
}
func TestScoped(t *testing.T) {
	want := observations{Name: "demo", Items: []int{1, 2}, Absent: true, Order: []string{"root/child", "root", "start", "stop"}, Count: 1}
	got, err := candidate()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, %v", got, err)
	}
}
func measureScoped(b *testing.B, build func() (observations, error)) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := build(); err != nil {
			b.Fatal(err)
		}
	}
}
func BenchmarkScoped(b *testing.B) { measureScoped(b, candidate) }
