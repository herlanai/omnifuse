package omnifuse_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	of "github.com/herlanai/omnifuse"
)

func TestMultiResultAndGroups(t *testing.T) {
	type result struct {
		of.Out
		Name  string `name:"user"`
		Items []int  `group:"items,flatten"`
	}
	type params struct {
		of.In
		Name    string `name:"user"`
		Items   []int  `group:"items"`
		Missing *db    `optional:"true"`
	}
	var p params
	var n int
	count := 0
	_, err := of.Build(
		func() (result, int, error) { count++; return result{Name: "a", Items: []int{1, 2}}, 3, nil },
		struct {
			of.Out
			Item int `group:"items"`
		}{Item: 4},
		of.Into(&p), of.Into(&n),
		func(...int) {},
	)
	if err != nil || count != 1 || n != 3 || p.Name != "a" || len(p.Items) != 3 || p.Missing != nil {
		t.Fatalf("%+v %d %d %v", p, n, count, err)
	}
}

func TestScope(t *testing.T) {
	var got string
	_, err := of.Build("x", 2,
		of.Module("sub",
			of.Local(func() bool { return true }),
			of.Replace(3),
			of.Decorate(func(s string) string { return s + "y" }),
			func(s string, n int, private bool) {
				if n != 3 || !private {
					t.Error("child")
				}
				got += s
			}),
		func(s string, n int) {
			if n != 2 {
				t.Error("parent")
			}
			got += s
		},
	)
	if err != nil || got != "xyx" {
		t.Fatalf("got %q %v", got, err)
	}
	if err := of.Validate(of.Module("private", of.Local(1)), func(int) {}); err == nil {
		t.Fatal("escaped module")
	}
}

func TestNamedInterfacesAndHooks(t *testing.T) {
	type named struct {
		of.In
		Name string `name:"n"`
	}
	var r io.Reader
	var w io.Writer
	var b *bytes.Buffer
	order := ""
	app, err := of.Build(
		struct {
			of.Out
			Name string `name:"n"`
		}{Name: "test"},
		func(p named) *bytes.Buffer { return bytes.NewBufferString(p.Name) },
		of.Into(&r), of.Into(&w), of.Into(&b),
		func(buf *bytes.Buffer, p named, l *of.Lifecycle) {
			l.Append(of.StartStopHook(func() { order += buf.String() }, func() { order += p.Name }))
		},
	)
	if err != nil || r != b || w != b {
		t.Fatal(err, r, w, b)
	}
	ctx := context.Background()
	if err = app.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err = app.Stop(ctx); err != nil || order != "testtest" {
		t.Fatal(err, order)
	}
}

func TestValidate(t *testing.T) {
	cause := errors.New("failure")
	var n int
	opts := []any{func() int { n++; return 7 }, func(int) { n++ }, of.Into(&n)}
	if err := of.Validate(opts...); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if _, err := of.Build(opts...); err != nil || n != 7 {
		t.Fatal(n, err)
	}
	if err := of.Validate(func(int) {}); err == nil {
		t.Fatal("missing")
	} else if dot, e := of.VisualizeError(err); e != nil || !strings.Contains(dot, "digraph") {
		t.Fatal(dot, e)
	}
	if _, err := of.Build(of.Error(cause)); !errors.Is(err, cause) {
		t.Fatal(err)
	}
	if _, err := of.Build(of.RecoverFromPanics(), func() { panic("oops") }); err == nil || !strings.Contains(err.Error(), "oops") {
		t.Fatal(err)
	}
	var graph of.DotGraph
	if _, err := of.Build(1, of.Into(&graph)); err != nil || !strings.Contains(string(graph), "digraph") {
		t.Fatal(graph, err)
	}
}

func TestShutdown(t *testing.T) {
	var s of.Shutdowner
	var calls string
	app, err := of.Build(of.StartTimeout(2*time.Second), of.StopTimeout(time.Second),
		of.Into(&s), func(l *of.Lifecycle) {
			l.Append(of.StartStopHook(func() { calls += "a" }, func(context.Context) error { calls += "b"; return nil }))
		})
	if err != nil {
		t.Fatal(err)
	}
	if app.StartTimeout() != 2*time.Second || app.StopTimeout() != time.Second {
		t.Fatal("timeouts")
	}
	wait, done := app.Wait(), app.Done()
	if err := s.Shutdown(of.ExitCode(3)); err != nil {
		t.Fatal(err)
	}
	if err := app.Run(); err != nil || calls != "ab" {
		t.Fatal(calls, err)
	}
	if (<-wait).ExitCode != 3 || <-done == nil || (<-app.Wait()).ExitCode != 3 {
		t.Fatal("shutdown")
	}
}

func TestSoftGroupAndVariadic(t *testing.T) {
	type output struct {
		of.Out
		Value int `group:"g"`
	}
	type soft struct {
		of.In
		Items []int `group:"g,soft"`
	}
	type hard struct {
		of.In
		Items []int `group:"g"`
	}
	var count int
	_, err := of.Build(func() output { count++; return output{Value: 2} },
		func(p soft) {
			if len(p.Items) != 0 {
				t.Fatal(p.Items)
			}
		},
		func(p hard, items ...int) {
			if len(p.Items) != 1 || len(items) != 0 {
				t.Fatal(p.Items, items)
			}
		},
	)
	if err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

type handler struct{ err error }

func (h *handler) HandleError(err error) { h.err = err }

type logger struct{ events []string }

func (l *logger) LogEvent(e of.Event) { l.events = append(l.events, e.Kind) }

func TestDiagnostics(t *testing.T) {
	h := new(handler)
	_, err := of.Build(of.ErrorHook(h), func(int) {})
	if err == nil || h.err != err {
		t.Fatal("handler did not receive original error")
	}
	_, err = of.Build(func(int) {})
	if dot, e := of.VisualizeError(err); e != nil || !strings.Contains(dot, "digraph") {
		t.Fatal(dot, e)
	}
	l := new(logger)
	app, err := of.Build(
		"log",
		of.WithLogger(func(s string) of.EventLogger { return l }),
		func(lc *of.Lifecycle) {
			lc.Append(of.StartHook(func() error { return nil }))
			lc.Append(of.StopHook(func(context.Context) {}))
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err = app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err = app.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if strings.Join(l.events, ",") != "provide,invoke,start,stop" {
		t.Fatal(l.events)
	}
}

func TestNestedModules(t *testing.T) {
	var result string
	_, err := of.Build(of.Module("outer", of.Module("inner", 4)), func(n int) bool { return n == 4 }, func(ok bool) string {
		if ok {
			return "ok"
		}
		return ""
	}, func(s string) { result = s }, func() {})
	if err != nil || result != "ok" {
		t.Fatal(result, err)
	}
}

func TestValidationFailures(t *testing.T) {
	for _, opt := range []any{
		of.Local(func() {}), of.Component[int](), nil,
		func() (int, int) { return 1, 2 },
		of.Decorate(nil),
		of.Into[string](nil),
	} {
		if err := of.Validate(opt); err == nil {
			t.Errorf("expected invalid option %+v", opt)
		}
	}
}

func TestTypedObjectsAndPrivateDependency(t *testing.T) {
	type inner struct {
		of.Out
		X int `name:"x"`
	}
	type inputs struct {
		of.In
		X int `name:"x"`
	}
	var dest inputs
	var got int
	_, err := of.Build(
		of.Module("m", of.Local(5), func(n int) inner { return inner{X: n} }),
		func(p inputs) { got = p.X }, of.Into(&dest),
	)
	if err != nil || got != 5 || dest.X != 5 {
		t.Fatal(got, dest, err)
	}
}

func TestRunTimeoutRollback(t *testing.T) {
	cleaned := false
	app, err := of.Build(of.StartTimeout(20*time.Millisecond), of.StopTimeout(time.Second),
		func(l *of.Lifecycle) {
			l.Append(of.StopHook(func(ctx context.Context) { cleaned = ctx.Err() == nil }))
			l.Append(of.StartHook(func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }))
		})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Run(); !errors.Is(err, context.DeadlineExceeded) || !cleaned {
		t.Fatal(err, cleaned)
	}
}

func TestDecoratedInterface(t *testing.T) {
	var got io.Reader
	replacement := bytes.NewBufferString("new")
	_, err := of.Build(of.Bind[io.Reader](bytes.NewBufferString("old")),
		of.Replace[io.Reader](replacement),
		of.Into(&got))
	if err != nil || got != replacement {
		t.Fatal(got, err)
	}
}

func TestConcurrentShutdown(t *testing.T) {
	app, err := of.Build()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	waits := make(chan int, 20)
	for i := 0; i < cap(waits); i++ {
		go func() {
			ch := app.Wait()
			_ = app.Shutdown(of.ExitCode(42))
			waits <- (<-ch).ExitCode
		}()
	}
	for i := 0; i < cap(waits); i++ {
		if <-waits != 42 {
			t.Fatal("exit code")
		}
	}
	if err := app.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}
