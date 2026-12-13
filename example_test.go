package omnifuse_test

import (
	"context"
	"fmt"

	of "github.com/herlanai/omnifuse"
)

func ExampleNew() {
	type Config struct{ Name string }
	type Service struct{ Name string }

	newService := func(c Config) *Service { return &Service{c.Name} }
	register := func(s *Service, lc *of.Lifecycle) {
		lc.Append(of.Hook{
			OnStart: func(context.Context) error {
				fmt.Println("start", s.Name)
				return nil
			},
			OnStop: func(context.Context) error {
				fmt.Println("stop", s.Name)
				return nil
			},
		})
	}

	app, err := of.New(
		of.Supply(Config{Name: "api"}),
		of.Provide1(newService),
		of.Invoke(register),
	)
	if err != nil {
		panic(err)
	}
	ctx := context.Background()
	if err := app.Start(ctx); err != nil {
		panic(err)
	}
	if err := app.Stop(ctx); err != nil {
		panic(err)
	}
	// Output:
	// start api
	// stop api
}

func ExampleModule() {
	type Params struct {
		of.In
		Address string   `name:"listen"`
		Plugins []string `group:"plugins"`
		Debug   bool     `optional:"true"`
	}

	opts := of.Module("api",
		of.Supply(of.Annotated{Name: "listen", Target: ":8080"}),
		of.Provide(of.Annotate(
			func() []string { return []string{"metrics", "tracing"} },
			of.ResultTags(`group:"plugins,flatten"`),
		)),
		of.Invoke(func(p Params) { fmt.Println(p.Address, len(p.Plugins), p.Debug) }),
	)
	if err := of.ValidateApp(opts); err != nil {
		panic(err)
	}
	if _, err := of.New(opts); err != nil {
		panic(err)
	}
	// Output:
	// :8080 2 false
}
