# Omnifuse

[English](README.md) | **简体中文**

面向 Go 1.22+ 的轻量依赖注入框架。参考 [Uber Fx](https://github.com/uber-go/fx) 的构造函数注入和应用生命周期设计。核心包只依赖 Go 标准库。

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

依赖按静态类型精确匹配。需要多个同类型值时可定义不同的 Go 类型。反射构造函数返回 `T` 或 `(T, error)`，反射调用函数无返回值或返回 `error`。不支持可变参数、命名绑定或值分组。

重复注册会直接报错。解析依赖时检查缺失和循环，未使用的构造函数不会触发这两项检查。错误会保留依赖路径和原始原因，可用 `errors.Is` 判断。若后续调用失败，之前的调用可能已执行，建议把打开连接等操作放在启动钩子中。

## 生命周期

在构造函数或调用函数中注入 `*of.Lifecycle`，在 `New` 期间通过 `Append` 注册 `of.Hook`。完整示例见 [example_test.go](example_test.go)。

- `app.Start(ctx)` 按注册顺序启动。启动失败时逆序回滚已完成的钩子。失败的钩子负责清理自己已申请的资源。
- `app.Stop(ctx)` 逆序关闭，汇总所有错误。每个应用只启动一次，完成关闭后可以重复调用 Stop。
- 长驻服务可用 `app.Run(ctx)` 启动并等待取消，例如传入 `signal.NotifyContext` 创建的上下文。自动关闭和失败回滚使用独立的 15 秒超时。钩子同步执行，需自行响应上下文取消。

```sh
go test -run ExampleNew -v
go test -race -cover ./...
go vet ./...
```

## 性能

Apple M2 Max，darwin/arm64，Go 1.24.3，Fx v1.24.0。下表为五轮中位数，单位 ns/op，倍数按 Fx 耗时除以 Omnifuse 耗时计算。

| 场景 | Fx | Omnifuse 反射 | Omnifuse 泛型 | 泛型加速比 |
| --- | ---: | ---: | ---: | ---: |
| 4 个构造函数，共享配置 | 75,175 | 1,201 | 330.1 | 228× |
| 同一依赖图，含一组启动和关闭钩子 | 101,184 | 1,316 | 407.6 | 248× |
| 20 层依赖链 | 183,743 | 5,255 | 1,363 | 135× |

每次迭代重新注册、创建应用、构造实例并调用末端函数。Fx 使用 `fx.NopLogger`。测试使用轻量构造函数，不含网络、磁盘或数据库 I/O。泛型路径直接调用函数，在这三项测试中达到 100× 目标。反射路径约为 35–77×。结果衡量框架装配和启停开销，不能推算业务请求吞吐量或其他依赖图的加速比。

[基准模块](bench/) 单独管理 Fx 依赖。可在仓库根目录执行以下命令复测。

```sh
cd bench
go test -bench=. -benchmem -count=5
```
