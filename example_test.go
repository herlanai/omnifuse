package omnifuse_test

import (
	"context"
	"fmt"

	of "github.com/herlanai/omnifuse"
)

type Config struct{ Name string }
type Service struct{ Name string }

func NewService(c *Config) *Service { return &Service{c.Name} }

func ExampleResolve() {
	svc, err := of.Resolve[*Service](&Config{Name: "api"}, NewService)
	if err != nil {
		panic(err)
	}
	fmt.Println(svc.Name)
	// Output: api
}

func ExampleBuild() {
	printName := func(s *Service) { fmt.Println(s.Name) }
	_, err := of.Build(&Config{Name: "api"}, NewService, printName)
	if err != nil {
		panic(err)
	}
	// Output: api
}

func ExampleRun() {
	register := func(s *Service, lc *of.Lifecycle, shutdown of.Shutdowner) {
		lc.Append(of.StartStopHook(
			func() error {
				fmt.Println("start", s.Name)
				return shutdown.Shutdown()
			},
			func() { fmt.Println("stop", s.Name) },
		))
	}
	if err := of.Run(&Config{Name: "api"}, NewService, register); err != nil {
		panic(err)
	}
	// Output:
	// start api
	// stop api
}

func ExampleNew() {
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
		of.Supply(&Config{Name: "api"}),
		of.Provide(NewService),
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
