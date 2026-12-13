# Omnifuse

**English** | [简体中文](README.zh-CN.md)

Omnifuse is a lightweight dependency injection framework for Go 1.22+. Its constructor injection and application lifecycle APIs draw on [Uber Fx](https://github.com/uber-go/fx). The core package uses only the Go standard library.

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

Omnifuse matches dependencies by exact static type. If you need multiple values of the same underlying type, define distinct Go types. With the reflection API, constructors return `T` or `(T, error)`, and invoked functions return either nothing or `error`. Omnifuse does not support variadic functions, named bindings, or value groups.

Duplicate registrations fail immediately. Omnifuse checks for missing dependencies and cycles only when resolving a requested dependency. Errors include the dependency path and preserve the underlying cause for `errors.Is`. Earlier invocations may have already run when a later one fails, so use start hooks for operations such as opening connections.

## Application lifecycle

Inject `*of.Lifecycle` into a constructor or invoked function and call `Append` to register an `of.Hook` during `New`. See [example_test.go](example_test.go) for a complete example.

- `app.Start(ctx)` runs hooks in registration order. If startup fails, Omnifuse rolls back completed hooks in reverse order. The failing hook must release any resources it acquired.
- `app.Stop(ctx)` runs stop hooks in reverse order and joins all errors. Each app can start once. You can safely call `Stop` again after shutdown completes.
- `app.Run(ctx)` starts a long-running service and waits for cancellation. You can pass a context from `signal.NotifyContext`. Automatic shutdown and rollback each use a fresh 15-second timeout. Hooks run synchronously and must handle context cancellation themselves.

```sh
go test -run ExampleNew -v
go test -race -cover ./...
go vet ./...
```

## Benchmarks

These results are medians of five runs on an Apple M2 Max (darwin/arm64) with Go 1.24.3 and Fx v1.24.0. Times are in ns/op. Speedup is Fx time divided by Omnifuse generic time.

| Scenario | Fx | Omnifuse (reflection) | Omnifuse (generics) | Generic speedup |
| --- | ---: | ---: | ---: | ---: |
| Four constructors sharing a configuration | 75,175 | 1,201 | 330.1 | 228× |
| Same graph with one start/stop hook pair | 101,184 | 1,316 | 407.6 | 248× |
| Chain of 20 constructors | 183,743 | 5,255 | 1,363 | 135× |

Each iteration registers providers, creates an application, builds the dependencies, and invokes the final function. Fx runs with `fx.NopLogger`. The constructors do no network, disk, or database I/O.

The generic APIs call functions directly and exceeded the 100× target in all three benchmarks. The reflection APIs achieved 35–77× speedups. These tests measure dependency injection and lifecycle overhead. They don't predict request throughput or speedups for other dependency graphs.

The [benchmark module](bench/) keeps Fx dependencies separate from the core package. To reproduce the results, run these commands from the repository root.

```sh
cd bench
go test -bench=. -benchmem -count=5
```
