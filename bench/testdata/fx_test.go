package bench

import (
	"reflect"
	"testing"

	"go.uber.org/fx"
)

func fxServer(c *config, s *service, lc fx.Lifecycle) *server {
	srv := newServer(c, s)
	lc.Append(fx.Hook{OnStart: srv.start, OnStop: srv.stop})
	return srv
}

func fxApp() (*fx.App, error) {
	a := fx.New(fx.NopLogger, fx.Provide(newConfig, newStore, newService, newServer), fx.Invoke(use))
	return a, a.Err()
}

func BenchmarkFxNew(b *testing.B) {
	b.Run("Fx", func(b *testing.B) { measure(b, fxApp, false) })
}
func BenchmarkFxLifecycle(b *testing.B) {
	b.Run("Fx", func(b *testing.B) {
		measure(b, func() (*fx.App, error) {
			a := fx.New(fx.NopLogger, fx.Provide(newConfig, newStore, newService, fxServer), fx.Invoke(use))
			return a, a.Err()
		}, true)
	})
}
func BenchmarkFxChain20(b *testing.B) {
	b.Run("Fx", func(b *testing.B) {
		measure(b, func() (*fx.App, error) {
			a := fx.New(fx.NopLogger, fx.Provide(root,
				next[[1]byte, [2]byte],
				next[[2]byte, [3]byte],
				next[[3]byte, [4]byte],
				next[[4]byte, [5]byte],
				next[[5]byte, [6]byte],
				next[[6]byte, [7]byte],
				next[[7]byte, [8]byte],
				next[[8]byte, [9]byte],
				next[[9]byte, [10]byte],
				next[[10]byte, [11]byte],
				next[[11]byte, [12]byte],
				next[[12]byte, [13]byte],
				next[[13]byte, [14]byte],
				next[[14]byte, [15]byte],
				next[[15]byte, [16]byte],
				next[[16]byte, [17]byte],
				next[[17]byte, [18]byte],
				next[[18]byte, [19]byte],
				next[[19]byte, [20]byte],
			), fx.Invoke(check))
			return a, a.Err()
		}, false)
	})
}
func reference() (observations, error) {
	var o observations
	type params struct {
		fx.In
		Name     string `name:"n"`
		Group    []int  `group:"g"`
		Optional *store `optional:"true"`
	}
	app := fx.New(fx.NopLogger,
		fx.Supply(fx.Annotated{Name: "n", Target: "demo"}, "root"),
		fx.Module("child",
			fx.Provide(func() bool { return true }, fx.Private),
			fx.Decorate(func(s string) string { return s + "/child" }),
			fx.Invoke(func(s string, _ bool) { o.Order = append(o.Order, s) })),
		fx.Provide(fx.Annotate(func() ([]int, float64) { o.Count++; return []int{2, 1}, 3 }, fx.ResultTags(`group:"g,flatten"`))),
		fx.Invoke(func(p params, _ float64, s string, l fx.Lifecycle) {
			o.Name, o.Items, o.Absent = p.Name, p.Group, p.Optional == nil
			o.Order = append(o.Order, s)
			l.Append(fx.StartStopHook(func() { o.Order = append(o.Order, "start") }, func() { o.Order = append(o.Order, "stop") }))
		}))
	if err := app.Err(); err != nil {
		return o, err
	}
	return run(app, &o)
}

func TestParity(t *testing.T) {
	want, err := reference()
	if err != nil {
		t.Fatal(err)
	}
	got, err := candidate()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("Fx %+v, Omnifuse %+v", want, got)
	}
}

func BenchmarkFxScoped(b *testing.B) { measureScoped(b, reference) }

func BenchmarkFxPopulate(b *testing.B) {
	cfg := newConfig()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		var db *store
		app := fx.New(fx.NopLogger, fx.Supply(cfg), fx.Provide(newStore), fx.Populate(&db))
		if err := app.Err(); err != nil || db == nil || db.cfg != cfg {
			b.Fatalf("unexpected store %v, err %v", db, err)
		}
	}
}

func BenchmarkFxInfra(b *testing.B) {
	c, l, d := config{8080}, &logger{&logAdapter{}}, dialect(driver{})
	measure(b, func() (*fx.App, error) {
		app := fx.New(fx.NopLogger, fx.Module("infra", fx.Supply(c, l), fx.Provide((*logger).Slog),
			fx.Supply(fx.Annotate(d, fx.As(new(dialect))), fx.Private),
			fx.Provide(fx.Annotate(newRepository, fx.As(fx.Self()), fx.As(new(reader)), fx.As(new(writer)), fx.As(new(productStore))))),
			fx.Invoke(useRepository))
		return app, app.Err()
	}, false)
}
