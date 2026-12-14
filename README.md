# Omnifuse

The code in this project was written by AI.

**English** | [简体中文](README.zh-CN.md)

Omnifuse is a dependency injection framework for Go 1.22+ with no external dependencies. Its constructor injection and application lifecycle draw on [Uber Fx](https://github.com/uber-go/fx). **Build an application with `Build` and organize it with `Module`.** Both accept ordinary Go values and functions.

## Quick start

```go
package main

import (
	"fmt"
	"log"

	of "github.com/herlanai/omnifuse"
)

type Config struct{ Name string }
type Service struct{ name string }

func NewService(c *Config) *Service { return &Service{name: c.Name} }
func (s *Service) Hello() string    { return "Hello, " + s.name }

type Greeter interface{ Hello() string }

func greet(g Greeter) { fmt.Println(g.Hello()) }

func main() {
	_, err := of.Build(&Config{Name: "Go"}, NewService, greet)
	if err != nil {
		log.Fatal(err)
	}
}
```

This prints `Hello, Go`. The function signature determines how Omnifuse uses it.

| Declaration | Behavior |
| --- | --- |
| A value | Registered by dynamic type |
| A function returning a value, such as `func(*Config) (*Service, error)` | A lazy constructor called at most once per app. Multiple results and a trailing error are supported |
| A function returning nothing or only an error | An initializer called in declaration order after registration |

Register constructors in any order. Here `*Service` implements `Greeter`, so the framework matches it automatically. To capture an instance in a variable, pass `of.Into(&svc)` as an initializer to `Build`.

## Modules

This infrastructure module uses an existing configuration, logger and repository constructor. Assume `repository.New` returns a concrete pointer and optionally an error.

```go
func Module(cfg config.Config, log *omnilog.Logger, dialect gorm.Dialector) of.Option {
	return of.Module("infra",
		cfg,
		log,
		log.Slog,
		of.Local(dialect),
		repository.New,
	)
}
```

Pass the module and your initializer to the same application entry point.

```go
app, err := of.Build(infra.Module(cfg, logger, dialect), register)
if err != nil {
	return err
}
return app.Run()
```

- `log.Slog` is a method bound to the supplied logger. Omnifuse calls it only when its result is needed.
- `Local` restricts a value or constructor to the current module and its descendants. Here it preserves the static type `gorm.Dialector`. Other providers are public by default. Child initializers run before their parents.
- If the repository implements `repo.Reader`, `repo.Writer` and `repo.ProductStore`, all three interfaces and the concrete type share one instance.
- Exact type bindings win. For unnamed, non-empty interfaces, the nearest visible scope with matching implementations must have exactly one. To resolve ambiguity, bind an instance with `of.Bind[repo.Reader](chosen)`. Use `of.Bind(fn)` to inject a function as data.

### Initialize a struct in place

For a type that needs a receiver before initialization, declare `of.Component[Store]()` in the module. Omnifuse lazily allocates a fresh `*Store` and injects the parameters of its exported `New` method.

```go
type Store struct{ db *gorm.DB }

func (s *Store) New(dialect gorm.Dialector) error {
	db, err := gorm.Open(dialect)
	if err != nil {
		return err
	}
	s.db = db
	return nil
}
```

See the [runnable examples](example_test.go).

## Lifecycle and advanced usage

- `Build` completes wiring and initialization. A long-running app calls `app.Run()` to start, wait for SIGINT, SIGTERM or a request from an injected `Shutdowner`, and stop. `app.Run(ctx)` also respects cancellation.
- Inject `*of.Lifecycle` and register hooks with `lc.Append(of.StartStopHook(start, stop))`. Hooks start in order and stop in reverse. Failed startup rolls back completed hooks. Tests can call `app.Start(ctx)` and `app.Stop(ctx)` directly.
- `StartTimeout` and `StopTimeout` default to 15 seconds each. Hooks should honor cancellation. Use `app.Done()` for signals or `app.Wait()` for signals and exit codes. `Run` returns errors and never calls `os.Exit`.
- Embed `of.In` in parameter structs and `of.Out` in result structs. Use tags such as `name:"db"`, `optional:"true"`, or `group:"plugins"`. Use `,flatten` on output slices and `,soft` on input slices. See the [tested example](bench/parity_test.go).
- `Decorate` and `Replace` modify dependencies within the current module. `Validate` accepts the same items as `Build` and checks the dependency graph without running user code. Inject `DotGraph` or use `VisualizeError` for graph diagnostics. `RecoverFromPanics` converts initialization panics into errors. Use `ErrorHook` for failures and `WithLogger` for event logging.

## Benchmarks

Apple M5, darwin/arm64, Go 1.26.2, Fx v1.24.0 with `fx.NopLogger`. Times are medians of five runs in ns/op. Speedup is Fx time divided by Omnifuse time.

| Scenario | Omnifuse | Fx | Speedup |
| --- | ---: | ---: | ---: |
| Supply a config and retrieve an instance | 179.7 | 52,242 | 291× |
| Four constructors sharing a config | 310.2 | 56,978 | 184× |
| Same graph with one start/stop hook pair | 375.8 | 78,375 | 209× |
| Chain of 20 constructors | 1,179 | 192,345 | 163× |
| Repository module, cached plan | 1,022 | 124,540 | 122× |
| Repository module, alternating registration order to force plan misses | 5,711 | 124,540 | 22× |
| Modules, decorators, tags, groups and lifecycle | 8,931 | 201,006 | 23× |

The [repository benchmark](bench/infra_test.go) creates an app and verifies identity across three interfaces on every iteration. Simple graphs of up to 32 items can cache types and call order. User closures and instances are never cached. First builds require planning. **The 100× speedup applies to specific benchmarks.** These tests exclude database and network I/O and do not predict request throughput.

On gc/amd64 and gc/arm64, simple graphs with up to 32 items, at most three pointer parameters per function and one pointer result per constructor plus an optional error use an `unsafe` direct call path. It depends on the compiler calling convention. Use `-tags purego` to disable it. Modules and interface injection use portable reflection.

```sh
go test -race ./...
go test -tags=purego ./...
go vet ./...
sh bench/compare.sh -run TestParity -bench=. -benchmem -count=5 -benchtime=300ms
```

The [Fx comparison script](bench/compare.sh) uses a temporary module. Downloading uncached dependencies requires network access.
