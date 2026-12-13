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
