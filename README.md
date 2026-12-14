# Omnifuse

The code in this project was written by AI.

**English** | [简体中文](README.zh-CN.md)

Omnifuse is a lightweight dependency injection framework for Go 1.22+. Its constructor injection and application lifecycle APIs draw on [Uber Fx](https://github.com/uber-go/fx). Omnifuse implements dependency resolution, module scopes and graph validation in Go. The library and its tests use only the standard library.

## Quick start

```go
package main

import (
	"fmt"
	"log"

	of "github.com/herlanai/omnifuse"
)

type Config struct{ Name string }
type Service struct{ Name string }

func NewService(c *Config) *Service { return &Service{c.Name} }

func main() {
	svc, err := of.Resolve[*Service](&Config{Name: "api"}, NewService)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(svc.Name)
}
```

Use `Resolve[T]` to get one instance. Pass the same values and constructors to `Build` or `Run` to invoke functions or manage an application lifecycle.

| Task | Call |
| --- | --- |
| Retrieve a service | `svc, err := of.Resolve[*Service](cfg, NewService)` |
| Build an app and run initializers | `app, err := of.Build(cfg, NewService, register)` |
| Build, start, and wait for shutdown | `err := of.Run(cfg, NewService, register)` |

Here `cfg` is a `*Config`. The initializer `register` could be a `func(s *Service)` or a `func(s *Service, lc *of.Lifecycle) error`. See the [runnable examples](example_test.go).

- Values register by dynamic type. Functions returning `T` or `(T, error)` are constructors. Multiple results also work. Functions returning nothing or only an error run in declaration order.
- Constructors can take any number of arguments and appear in any order. Each app builds only reachable dependencies and shares each instance. Neither `Resolve` nor `Build` starts lifecycle hooks.
- Mix in existing options as needed. Use `of.Supply[io.Writer](os.Stdout)` to bind an interface, `of.Supply(fn)` to inject a function as a value, and `of.Invoke(fn)` to discard non-error results.
- Existing `of.New(opts...)` and `[]of.Option` still work, including `of.New(of.Supply(cfg), of.Provide(NewService), of.Invoke(register))`. The typed helpers `Provide0`–`Provide3`, `TryProvide0`–`TryProvide3`, `Invoke1`, and `TryInvoke1` remain available.

## Modules and tagged dependencies

`Provide` can register several constructors at once. A constructor can return several values and an optional final error. `Invoke`, `Supply` and `Populate` also accept multiple arguments. Omnifuse matches dependencies by type and optional name. Embed `In` for parameter objects and `Out` for result objects.

Inside `main`, with the imports from the quick start, try this [tested example](example_test.go).

```go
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
	log.Fatal(err)
}
if _, err := of.New(opts); err != nil {
	log.Fatal(err)
}
```

- `Options` bundles options. `Module` creates a scope. Child invocations run first. Add `of.Private` to a `Provide` or `Supply` call to hide its values outside that module and its children.
- `Decorate` transforms an existing dependency. `Replace` substitutes a value. Both respect module scope.
- `Annotated` names or groups values. `Annotate` accepts `ParamTags`, `ResultTags`, `As`, `Self`, `From`, `OnStart` and `OnStop`. For example, `of.Provide(of.Annotate(newBuffer, of.As(new(io.Writer)), of.As(of.Self())))` exposes the same buffer as both an interface and its concrete type.
- Groups are unordered. Use `,flatten` to contribute slice elements or `,soft` to collect only values already built. Plain variadic functions receive no variadic arguments. Use `Annotate` with a group tag on the variadic parameter to inject a slice.
- `ValidateApp` checks the graph required by invocations without calling constructors or modifying targets. `Error` and `ErrorHook` report initialization failures. `RecoverFromPanics` converts constructor, decorator and invocation panics into errors. Inject `DotGraph` or use `VisualizeError` on supported errors to obtain Graphviz DOT.
- `WithLogger` accepts a constructor returning `of.EventLogger`. `Logger` accepts a printf-style logger. Logging is silent by default.

## Application lifecycle

Inject `*of.Lifecycle` into a constructor or invoked function and call `Append` to register an `of.Hook` during application construction. See [example_test.go](example_test.go) for a complete example.

- `app.Start(ctx)` runs hooks in registration order. If startup fails, Omnifuse rolls back completed hooks in reverse order. The failing hook must release any resources it acquired.
- `app.Stop(ctx)` runs stop hooks in reverse order and joins all errors. Each app can start once. You can safely call `Stop` again after shutdown completes.
- `StartHook`, `StopHook` and `StartStopHook` accept callbacks with an optional context and optional error return.
- `app.Run()` waits for SIGINT, SIGTERM or a request from an injected `Shutdowner`. `app.Run(ctx)` also respects cancellation. `StartTimeout` and `StopTimeout` set the deadlines used by Run (15 seconds by default). Hooks execute synchronously and must honor cancellation. Use `app.Done()` for signals or `app.Wait()` for signals with exit codes.

**Migrating from Fx.** Keep the two return values of `New` and check the error directly. Inject `*of.Lifecycle`. `Run` returns an error and never calls `os.Exit`. Use `Wait` to read a requested exit code. The event logger uses Omnifuse's own event type. This package is not a drop-in replacement for Fx.

```sh
go test -run Example -v
go test -race -cover ./...
go vet ./...
```

## Benchmarks

Medians of five runs on an Apple M5 (darwin/arm64) with Go 1.26.2 and Fx v1.24.0. Times are in ns/op. Speedup is Fx time divided by Omnifuse time.

| Scenario | Omnifuse API | Omnifuse | Fx | Speedup |
| --- | --- | ---: | ---: | ---: |
| Supply a config and retrieve one instance | `Resolve` vs. `fx.Populate` | 156.4 | 38,009 | 243× |
| Four constructors sharing a configuration | `Build` | 227.6 | 45,402 | 199× |
| Same graph with one start/stop hook pair | `Build` + `Start` + `Stop` | 290.3 | 63,116 | 217× |
| Chain of 20 constructors | `Build` | 869.9 | 119,425 | 137× |
| [Modules, decoration, tags and groups](bench/parity_test.go) | `New` with module options | 9,147 | 101,084 | 11.1× |

Each iteration registers providers, builds a fresh app, and invokes the consumer or retrieves the result. No graph or instance is cached across apps. Fx runs with `fx.NopLogger`. These measurements cover wiring and lifecycle overhead with lightweight constructors. They do not predict request throughput.

**The 100× target was met for the four pointer-based graphs above.** On amd64 and arm64 with the standard Go compiler (gc), `Build` can call functions directly for simple graphs of up to 32 items with up to three pointer arguments per function, a single pointer per constructor result, and an optional trailing `error`. The retrieval callback in `Resolve` counts as one item. This path uses `unsafe` and depends on the compiler's calling convention. Build with `-tags purego` to disable it. Other platforms, struct values, interfaces, explicit options, and complex graphs fall back to the existing resolver. The scoped comparison checks both frameworks for equivalent results and falls short of 100×.

Run the native benchmarks offline from the repository root.

```sh
GOPROXY=off go test ./bench -bench=. -benchmem -count=5
```

The optional [Fx comparison](bench/compare.sh) creates a temporary Go module for the reference framework and its transitive dependencies. This step requires network access unless those modules are already cached.

```sh
sh bench/compare.sh -run TestParity -bench=. -benchmem -count=5 -benchtime=500ms
```
