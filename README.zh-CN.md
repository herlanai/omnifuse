# Omnifuse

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

`New` 先注册，再按声明顺序执行 `Invoke` 和 `Populate`。构造函数可以乱序注册，每个应用只构建用到的依赖，每种类型最多构建一次。纯注入场景在 `New` 返回时已经完成。

| 用途 | 写法 |
| --- | --- |
| 注入已有值 | `of.Supply(cfg)` |
| 按接口类型注册 | `of.Supply[io.Writer](os.Stdout)` 或让构造函数返回接口 |
| 泛型构造函数 | `of.Provide0` 到 `of.Provide3`，数字代表入参数量 |
| 返回 `(T, error)` | `of.TryProvide0` 到 `of.TryProvide3` |
| 执行单参数函数 | `of.Invoke1(fn)` 或返回错误的 `of.TryInvoke1(fn)` |
| 提取实例 | `var svc *Service`，将 `of.Populate(&svc)` 传给 `New` |
| 任意固定参数数量 | `of.Provide(fn)` 和 `of.Invoke(fn)`，通过反射调用，可与泛型混用 |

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

在构造函数或调用函数中注入 `*of.Lifecycle`，在 `New` 期间通过 `Append` 注册 `of.Hook`。完整示例见 [example_test.go](example_test.go)。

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

Apple M2 Max，darwin/arm64，Go 1.24.3，Fx v1.24.0。下表为五轮中位数，单位 ns/op，倍数按 Fx 耗时除以 Omnifuse 耗时计算。

| 场景 | Fx | Omnifuse 反射 | Omnifuse 泛型 | 泛型加速比 |
| --- | ---: | ---: | ---: | ---: |
| 4 个构造函数，共享配置 | 71,036 | 1,381 | 391.4 | 181× |
| 同一依赖图，含一组启动和关闭钩子 | 95,737 | 1,502 | 478.4 | 200× |
| 20 层依赖链 | 175,823 | 5,789 | 1,621 | 108× |

每次迭代重新注册、创建应用、构造实例并调用末端函数。Fx 使用 `fx.NopLogger`。测试使用轻量构造函数，不含网络、磁盘或数据库 I/O。泛型路径直接调用函数，在这三项测试中达到 100× 目标。反射路径约为 30–64×。结果衡量框架装配和启停开销，不能推算业务请求吞吐量或其他依赖图的加速比。

[模块对照测试](bench/parity_test.go) 同时使用私有依赖、装饰器、命名值、可选依赖、展开值组和生命周期钩子，并检查两个框架的结果是否一致。耗时中位数为 **Omnifuse 13,916 ns/op，Fx 155,152 ns/op，加速约 11.1×**。使用高级选项时，整张图由内置的作用域解析器处理，包括其中的泛型构造函数。100× 目标只在上表三个泛型基准中达成。

在仓库根目录运行本地基准，无需联网。

```sh
GOPROXY=off go test ./bench -bench=. -benchmem -count=5
```

可选的 [Fx 对照脚本](bench/compare.sh) 在临时 Go 模块中运行参考框架及其间接依赖。如果本地没有缓存这些模块，这一步需要联网。

```sh
sh bench/compare.sh -run TestParity -bench=. -benchmem -count=5
```
