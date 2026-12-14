package omnifuse_test

import (
	"context"
	"fmt"

	of "github.com/herlanai/omnifuse"
)

type Config struct{ Name string }
type Service struct{ Name string }

func NewService(c *Config) *Service { return &Service{c.Name} }

func ExampleBuild() {
	printName := func(s *Service) { fmt.Println(s.Name) }
	_, err := of.Build(&Config{Name: "api"}, NewService, printName)
	if err != nil {
		panic(err)
	}
	// Output: api
}

func ExampleApp_Start() {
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

	app, err := of.Build(
		&Config{Name: "api"},
		NewService,
		register,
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

type Storage struct{ Prefix string }

func (s *Storage) New(prefix string) { s.Prefix = prefix }
func (s *Storage) Read() string      { return s.Prefix }
func (s *Storage) Write(v string)    { s.Prefix = v }

func ExampleModule() {
	type Reader interface{ Read() string }
	type Writer interface{ Write(string) }

	infra := of.Module("infra", of.Local("demo"), of.Component[Storage]())
	_, err := of.Build(infra, func(r Reader, w Writer, s *Storage) {
		fmt.Println(r.Read())
		w.Write("shared")
		fmt.Println(s.Read())
	})
	if err != nil {
		panic(err)
	}
	// Output:
	// demo
	// shared
}
