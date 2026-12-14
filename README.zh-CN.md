# Omnifuse

本项目的代码由 AI 编写。

[English](README.md) | **简体中文**

Omnifuse 是面向 Go 1.22+ 的依赖注入框架，只依赖标准库。它借鉴了 [Uber Fx](https://github.com/uber-go/fx) 的构造函数注入和应用生命周期设计。**用 `Build` 装配应用，用 `Module` 组织代码。** 两处都直接传值和 Go 函数。

## 快速开始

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

运行后输出 `Hello, Go`。`Build` 根据函数签名决定如何装配。

| 传入的内容 | 行为 |
| --- | --- |
| 普通值 | 按实际类型注册 |
| 返回值的函数，例如 `func(*Config) (*Service, error)` | 作为构造函数按需执行，每个应用最多调用一次。支持多个结果和末尾的 `error` |
| 没有返回值或只返回 `error` 的函数 | 作为初始化函数，在注册完成后按声明顺序执行 |

构造函数可以任意排序。上面的 `*Service` 实现了 `Greeter`，框架会自动匹配。只需要取出实例时，把 `of.Into(&svc)` 作为初始化函数传给 `Build`，其中 `svc` 是已声明的变量。

## 组织模块

下面的 `infra` 模块使用已有的配置、日志器和仓储构造函数。假设 `repository.New` 返回具体的仓储指针和可选的错误。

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

在应用入口中，直接把模块和业务函数放在一起。

```go
app, err := of.Build(infra.Module(cfg, logger, dialect), register)
if err != nil {
	return err
}
return app.Run()
```

- `log.Slog` 是绑定到当前日志器的方法。只有依赖它返回的类型时，框架才会调用它。
- `Local` 把值或构造函数限制在当前模块及其子模块内。上例中 `dialect` 保留形参的 `gorm.Dialector` 类型。其余依赖默认公开。子模块的初始化函数先于父模块执行。
- 如果仓储实现了 `repo.Reader`、`repo.Writer` 和 `repo.ProductStore`，这三个接口和具体类型共享同一个实例。
- 优先匹配显式类型。未命名的非空接口会在最近的可见作用域中查找唯一实现。多个实现会报错，可通过 `of.Bind[repo.Reader](chosen)` 指定实例。`of.Bind(fn)` 可以把函数本身当作值注入。

### 结构体原地初始化

对于需要先创建接收者再初始化的类型，在模块里声明 `of.Component[Store]()`。框架按需分配新的 `*Store`，然后向它的 `New` 方法注入依赖。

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

方法名必须导出为 `New`。见[可运行示例](example_test.go)。

## 生命周期与高级用法

- `Build` 完成装配与初始化后返回。常驻应用调用 `app.Run()` 启动，收到 SIGINT、SIGTERM 或注入的 `Shutdowner` 发出的退出请求后关闭。`app.Run(ctx)` 也响应上下文取消。
- 初始化时注入 `*of.Lifecycle`，用 `lc.Append(of.StartStopHook(start, stop))` 注册钩子。按注册顺序启动，逆序关闭。启动失败会回滚已完成的钩子。测试可以手动调用 `app.Start(ctx)` 和 `app.Stop(ctx)`。
- `StartTimeout` 和 `StopTimeout` 默认各 15 秒。钩子应主动响应取消。`app.Done()` 接收信号，`app.Wait()` 同时接收退出码。`Run` 返回错误，不调用 `os.Exit`。
- 命名、分组和可选依赖统一使用结构体标签。参数结构体嵌入 `of.In`，结果结构体嵌入 `of.Out`。支持 `name:"db"`、`optional:"true"`、`group:"plugins"`、输出切片的 `,flatten` 和输入切片的 `,soft`。[示例](bench/parity_test.go)
- `Decorate` 和 `Replace` 分别在当前模块内修改和替换依赖。`Validate` 接受与 `Build` 相同的参数，只检查依赖图。可注入 `DotGraph` 或用 `VisualizeError` 查看图。`RecoverFromPanics` 将装配期间的 panic 转为错误，`ErrorHook` 处理初始化错误，`WithLogger` 接入事件日志。

## 性能

Apple M5，darwin/arm64，Go 1.26.2，Fx v1.24.0（`fx.NopLogger`）。下表为五轮中位数，单位 ns/op，加速比为 Fx 耗时除以 Omnifuse 耗时。

| 场景 | Omnifuse | Fx | 加速比 |
| --- | ---: | ---: | ---: |
| 注入配置并取出一个实例 | 179.7 | 52,242 | 291× |
| 4 个构造函数共享配置 | 310.2 | 56,978 | 184× |
| 同一依赖图加启动和关闭钩子 | 375.8 | 78,375 | 209× |
| 20 层依赖链 | 1,179 | 192,345 | 163× |
| 仓储模块，装配计划命中缓存 | 1,022 | 124,540 | 122× |
| 仓储模块，交替注册顺序使计划每次失效 | 5,711 | 124,540 | 22× |
| 含装饰器、标签、分组和生命周期的复杂模块 | 8,931 | 201,006 | 23× |

[仓储基准](bench/infra_test.go) 每次都创建应用并检查三个接口的实例一致性。简单依赖图最多缓存 32 项的类型和调用顺序，不缓存用户闭包或实例。首次装配需要解析依赖。**100 倍是部分基准的测量结果，不能推算实际请求吞吐量。** 测试不包含数据库和网络 I/O。

标准 Go 编译器（gc）的 amd64 和 arm64 版本对最多 32 项、每个函数至多 3 个指针参数、构造函数返回单个指针及可选 `error` 的简单图使用 `unsafe` 直接调用。该路径依赖编译器调用约定，可用 `-tags purego` 关闭。模块和接口注入使用可移植的反射路径。

```sh
go test -race ./...
go test -tags=purego ./...
go vet ./...
sh bench/compare.sh -run TestParity -bench=. -benchmem -count=5 -benchtime=300ms
```

[Fx 对照脚本](bench/compare.sh) 在临时 Go 模块中运行。首次下载依赖可能需要联网。
