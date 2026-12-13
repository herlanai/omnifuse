# Omnifuse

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

func NewService(c Config) *Service { return &Service{c.Name} }

func main() {
    _, err := of.New(
        of.Supply(Config{Name: "api"}),
        of.Provide1(NewService),
        of.Invoke1(func(s *Service) { fmt.Println(s.Name) }),
    )
    if err != nil {
        log.Fatal(err)
    }
}
```

`New` registers all providers before running `Invoke` and `Populate` in declaration order. You can register constructors in any order. Each application builds only the dependencies it needs, at most once per type. If you only need dependency injection, setup is complete when `New` returns.

| Task | API |
| --- | --- |
| Supply an existing value | `of.Supply(cfg)` |
| Register a value by interface type | Use `of.Supply[io.Writer](os.Stdout)` or return the interface from a constructor |
| Register a constructor | Use `of.Provide0` through `of.Provide3`. The number is the argument count |
| Register a constructor returning `(T, error)` | `of.TryProvide0` through `of.TryProvide3` |
| Call a function with one argument | Use `of.Invoke1(fn)` or `of.TryInvoke1(fn)` if the function returns an error |
| Retrieve an instance | Declare `var svc *Service` and pass `of.Populate(&svc)` to `New` |
| Use any fixed number of arguments | `of.Provide(fn)` and `of.Invoke(fn)` use reflection and can be mixed with the generic APIs |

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

Inject `*of.Lifecycle` into a constructor or invoked function and call `Append` to register an `of.Hook` during `New`. See [example_test.go](example_test.go) for a complete example.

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

These results are medians of five runs on an Apple M2 Max (darwin/arm64) with Go 1.24.3 and Fx v1.24.0. Times are in ns/op. Speedup is Fx time divided by Omnifuse generic time.

| Scenario | Fx | Omnifuse (reflection) | Omnifuse (generics) | Generic speedup |
| --- | ---: | ---: | ---: | ---: |
| Four constructors sharing a configuration | 71,036 | 1,381 | 391.4 | 181× |
| Same graph with one start/stop hook pair | 95,737 | 1,502 | 478.4 | 200× |
| Chain of 20 constructors | 175,823 | 5,789 | 1,621 | 108× |

Each iteration registers providers, creates an application, builds the dependencies, and invokes the final function. Fx runs with `fx.NopLogger`. The constructors do no network, disk, or database I/O.

The generic APIs call functions directly and exceeded the 100× target in all three benchmarks. The reflection APIs achieved 30–64× speedups. These tests measure dependency injection and lifecycle overhead. They don't predict request throughput or speedups for other dependency graphs.

The [scoped comparison](bench/parity_test.go) exercises a private provider, decoration, a named value, an optional dependency, a flattened group, and lifecycle hooks. It checks that both implementations produce the same results. Median times were **13,916 ns/op for Omnifuse and 155,152 ns/op for Fx (11.1×)**. Advanced options use the built-in scoped resolver for the entire graph, including generic constructors. The 100× target applies only to the three generic benchmarks above.

Run the native benchmarks offline from the repository root.

```sh
GOPROXY=off go test ./bench -bench=. -benchmem -count=5
```

The optional [Fx comparison](bench/compare.sh) creates a temporary Go module for the reference framework and its transitive dependencies. This step requires network access unless those modules are already cached.

```sh
sh bench/compare.sh -run TestParity -bench=. -benchmem -count=5
```
