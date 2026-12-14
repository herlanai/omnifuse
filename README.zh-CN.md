# Omnifuse

本项目的代码由 AI 编写。

[English](README.md) | **简体中文**

面向 Go 1.22+ 的轻量依赖注入框架。参考 [Uber Fx](https://github.com/uber-go/fx) 的构造函数注入和应用生命周期设计。依赖解析、模块作用域和图校验均由 Omnifuse 自行实现。框架和常规测试只依赖 Go 标准库。

## 快速开始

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

只需要一个实例时，用 `Resolve[T]`。要让框架调用函数，或者管理应用的启动和关闭，可以把相同的值和构造函数直接传给 `Build` 或 `Run`。

| 用途 | 写法 |
| --- | --- |
| 取出实例 | `svc, err := of.Resolve[*Service](cfg, NewService)` |
| 创建应用并执行初始化函数 | `app, err := of.Build(cfg, NewService, register)` |
| 创建应用、启动并等待退出 | `err := of.Run(cfg, NewService, register)` |

其中 `cfg` 是 `*Config`，`register` 可以是 `func(s *Service)` 或 `func(s *Service, lc *of.Lifecycle) error`。见[可运行示例](example_test.go)。

- 普通值按实际类型注入。返回 `T` 或 `(T, error)` 的函数是构造函数，也支持多个结果。无返回值或只返回错误的函数按声明顺序执行。
- 构造函数的参数个数和注册顺序不限。每次装配只构建用到的依赖，同一应用内共享实例。`Resolve` 和 `Build` 都不会自动启动钩子。
- 可以混用现有选项。用 `of.Supply[io.Writer](os.Stdout)` 指定接口类型，用 `of.Supply(fn)` 注入函数本身，用 `of.Invoke(fn)` 执行有返回值的函数并丢弃非错误结果。
- 现有 `of.New(opts...)` 和 `[]of.Option` 仍可使用。例如 `of.New(of.Supply(cfg), of.Provide(NewService), of.Invoke(register))`。泛型接口 `Provide0`–`Provide3`、`TryProvide0`–`TryProvide3`、`Invoke1` 和 `TryInvoke1` 保持兼容。

## 模块与依赖标签

`Provide` 可一次注册多个构造函数，构造函数可以返回多个值和一个可选的末尾错误。`Invoke`、`Supply` 和 `Populate` 也支持多个参数。依赖按类型和可选名称匹配。参数结构体嵌入 `In`，结果结构体嵌入 `Out`。

下面的[测试示例](example_test.go)可以放进快速开始的 `main` 中，保留相同的导入。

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

- `Options` 组合选项，`Module` 创建作用域。子模块先执行调用。向 `Provide` 或 `Supply` 传入 `of.Private`，可将值限制在当前模块及其子模块内。
- `Decorate` 修改已有依赖，`Replace` 替换值，两者都遵守模块作用域。
- `Annotated` 为值指定名称或分组。`Annotate` 支持 `ParamTags`、`ResultTags`、`As`、`Self`、`From`、`OnStart` 和 `OnStop`。例如 `of.Provide(of.Annotate(newBuffer, of.As(new(io.Writer)), of.As(of.Self())))` 可同时按接口和具体类型提供同一个缓冲区。
- 值组不保证顺序。`,flatten` 将切片元素逐个加入组，`,soft` 只收集已经构建的值。普通可变参数函数的可变部分默认为空，可用 `Annotate` 为该参数指定组标签以注入切片。
- `ValidateApp` 检查调用所需的依赖图，不执行构造函数或修改目标值。`Error` 与 `ErrorHook` 处理初始化错误。`RecoverFromPanics` 将构造、装饰和调用函数中的 panic 转为错误。注入 `DotGraph` 或对支持的错误调用 `VisualizeError` 可得到 Graphviz DOT。
- `WithLogger` 接受返回 `of.EventLogger` 的构造函数，`Logger` 支持带 `Printf` 方法的日志器。默认静默。

## 生命周期

在构造函数或调用函数中注入 `*of.Lifecycle`，在应用装配期间通过 `Append` 注册 `of.Hook`。完整示例见 [example_test.go](example_test.go)。

- `app.Start(ctx)` 按注册顺序启动。启动失败时逆序回滚已完成的钩子。失败的钩子负责清理自己已申请的资源。
- `app.Stop(ctx)` 逆序关闭，汇总所有错误。每个应用只启动一次，完成关闭后可以重复调用 Stop。
- `StartHook`、`StopHook` 和 `StartStopHook` 接受可选的上下文参数与错误返回值。
- `app.Run()` 等待 SIGINT、SIGTERM 或注入的 `Shutdowner` 发出退出请求。`app.Run(ctx)` 同时支持上下文取消。`StartTimeout` 和 `StopTimeout` 设置 Run 的超时，默认各 15 秒。钩子同步执行，需要主动响应取消。用 `app.Done()` 接收信号，用 `app.Wait()` 同时接收信号和退出码。

**从 Fx 迁移时**，保留 `New` 的两个返回值并直接检查错误。生命周期注入类型为 `*of.Lifecycle`。`Run` 返回错误，不调用 `os.Exit`，可用 `Wait` 读取请求的退出码。日志接口使用 Omnifuse 自己的事件类型。两个框架不能直接互换导入路径。

```sh
go test -run Example -v
go test -race -cover ./...
go vet ./...
```

## 性能

Apple M5，darwin/arm64，Go 1.26.2，Fx v1.24.0。每项测五轮，取耗时中位数，单位为 ns/op。加速比为 Fx 耗时除以对应的 Omnifuse 耗时。

| 场景 | Omnifuse 入口 | Omnifuse | Fx | 加速比 |
| --- | --- | ---: | ---: | ---: |
| 已有配置，构造并取出一个实例 | `Resolve` 对比 `fx.Populate` | 156.4 | 38,009 | 243× |
| 4 个构造函数，共享配置 | `Build` | 227.6 | 45,402 | 199× |
| 同一依赖图，含一组启动和关闭钩子 | `Build` + `Start` + `Stop` | 290.3 | 63,116 | 217× |
| 20 层依赖链 | `Build` | 869.9 | 119,425 | 137× |
| [模块、装饰器、标签和值组](bench/parity_test.go) | `New` + 模块选项 | 9,147 | 101,084 | 11.1× |

每轮中的每次迭代都重新注册、装配和执行，不跨应用缓存依赖图或实例。Fx 使用 `fx.NopLogger`。测试只衡量轻量构造函数的装配和启停开销，不能据此推算业务请求吞吐量。

**100× 的适用范围**是表中前四个指针依赖场景。`Build` 在标准 Go 编译器（gc）的 amd64 和 arm64 上，对最多 32 项、每个函数最多 3 个指针参数、构造函数返回单个指针且可附带 `error` 的简单依赖图使用直接调用。`Resolve` 的取值回调占用一项。这条路径使用 `unsafe`，依赖编译器的函数调用约定。可用 `-tags purego` 关闭。其他平台、普通结构体值、接口、显式选项以及复杂依赖图自动走原有解析器。模块对照测试同时核对两套框架的结果，未达到 100×。

在仓库根目录运行本地基准，无需联网。

```sh
GOPROXY=off go test ./bench -bench=. -benchmem -count=5
```

可选的 [Fx 对照脚本](bench/compare.sh) 在临时 Go 模块中运行参考框架及其间接依赖。如果本地没有缓存这些模块，这一步需要联网。

```sh
sh bench/compare.sh -run TestParity -bench=. -benchmem -count=5 -benchtime=500ms
```
