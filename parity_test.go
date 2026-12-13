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
	_, err := of.New(
		of.Provide(func() (result, int, error) { count++; return result{Name: "a", Items: []int{1, 2}}, 3, nil },
			of.Annotated{Group: "items", Target: func() int { return 4 }}),
		of.Populate(&p, &n),
		of.Invoke(func(p params) int { return len(p.Items) }, func(...int) {}),
	)
	if err != nil || count != 1 || n != 3 || p.Name != "a" || len(p.Items) != 3 || p.Missing != nil {
		t.Fatalf("%+v %d %d %v", p, n, count, err)
	}
}

func TestScope(t *testing.T) {
	var got string
	_, err := of.New(of.Options(of.Supply("x", 2)),
		of.Module("sub",
			of.Provide(func() bool { return true }, of.Private),
			of.Replace(3),
			of.Decorate(func(s string) string { return s + "y" }),
			of.Invoke(func(s string, n int, private bool) {
				if n != 3 || !private {
					t.Error("child")
				}
				got += s
			})),
		of.Invoke(func(s string, n int) {
			if n != 2 {
				t.Error("parent")
			}
			got += s
		}),
	)
	if err != nil || got != "xyx" {
		t.Fatalf("got %q %v", got, err)
	}
	if err := of.ValidateApp(of.Module("private", of.Supply(1, of.Private)), of.Invoke1(func(int) {})); err == nil {
		t.Fatal("escaped module")
	}
}

func TestAnnotation(t *testing.T) {
	type named struct {
		of.In
		Name string `name:"n"`
	}
	var name string
	var r io.Reader
	var w io.Writer
	var b *bytes.Buffer
	order := ""
	app, err := of.New(
		of.Supply(of.Annotated{Name: "n", Target: "test"}),
		of.Provide(of.Annotate(bytes.NewBufferString, of.ParamTags(`name:"n"`), of.As(new(io.Reader)), of.As(new(io.Writer)), of.As(of.Self()),
			of.OnStart(func(ctx context.Context, v *bytes.Buffer) error { order += v.String(); return nil }),
			of.OnStop(func(s named) { order += s.Name }))),
		of.Populate(of.Annotate(&name, of.ParamTags(`name:"n"`)), &r, &w, &b),
		of.Invoke(of.Annotate(func(buf io.Reader) {
			if buf != b {
				t.Fatal("From")
			}
		}, of.From(new(*bytes.Buffer)))),
	)
	if err != nil {
		t.Fatal(err)
	}
	if name != "test" || r != b || w != b {
		t.Fatal("identity")
	}
	ctx := context.Background()
	if err = app.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err = app.Stop(ctx); err != nil || order != "testtest" {
		t.Fatal(order, err)
	}
}

func TestValidate(t *testing.T) {
	cause := errors.New("failure")
	var n int
	opts := []of.Option{of.Provide0(func() int { n++; return 7 }), of.Invoke1(func(int) { n++ }), of.Populate(&n)}
	if err := of.ValidateApp(opts...); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if _, err := of.New(opts...); err != nil || n != 7 {
		t.Fatal(n, err)
	}
	if err := of.ValidateApp(of.Invoke1(func(int) {})); err == nil {
		t.Fatal("missing")
	} else if dot, e := of.VisualizeError(err); e != nil || !strings.Contains(dot, "digraph") {
		t.Fatal(dot, e)
	}
	if _, err := of.New(of.Error(cause)); !errors.Is(err, cause) {
		t.Fatal(err)
	}
	if _, err := of.New(of.RecoverFromPanics(), of.Invoke(func() { panic("oops") })); err == nil || !strings.Contains(err.Error(), "oops") {
		t.Fatal(err)
	}
	var graph of.DotGraph
	if _, err := of.New(of.Supply(1), of.Populate(&graph)); err != nil || !strings.Contains(string(graph), "digraph") {
		t.Fatal(graph, err)
	}
}

func TestShutdown(t *testing.T) {
	var s of.Shutdowner
	var calls string
	app, err := of.New(of.StartTimeout(2*time.Second), of.StopTimeout(time.Second),
		of.Populate(&s), of.Invoke1(func(l *of.Lifecycle) {
			l.Append(of.StartStopHook(func() { calls += "a" }, func(context.Context) error { calls += "b"; return nil }))
		}))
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
	var count int
	_, err := of.New(
		of.Provide(of.Annotate(func() int { count++; return 2 }, of.ResultTags(`group:"g"`))),
		of.Invoke(of.Annotate(func(items ...int) {
			if len(items) != 0 {
				t.Fatal(items)
			}
		}, of.ParamTags(`group:"g,soft"`)),
			of.Annotate(func(items ...int) {
				if len(items) != 1 {
					t.Fatal(items)
				}
			}, of.ParamTags(`group:"g"`))),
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
	_, err := of.New(of.ErrorHook(h), of.Invoke1(func(int) {}))
	if err == nil || h.err != err {
		t.Fatal("handler did not receive original error")
	}
	_, err = of.New(of.Invoke1(func(int) {}))
	if dot, e := of.VisualizeError(err); e != nil || !strings.Contains(dot, "digraph") {
		t.Fatal(dot, e)
	}
	l := new(logger)
	app, err := of.New(
		of.Supply("log"),
		of.WithLogger(func(s string) of.EventLogger { return l }),
		of.Invoke1(func(lc *of.Lifecycle) {
			lc.Append(of.StartHook(func() error { return nil }))
			lc.Append(of.StopHook(func(context.Context) {}))
		}),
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

func TestNestedOptions(t *testing.T) {
	var result string
	_, err := of.New(of.Options(of.Options(of.Supply(4)), of.Options()), of.Provide(func(n int) bool { return n == 4 }, func(ok bool) string {
		if ok {
			return "ok"
		}
		return ""
	}), of.Invoke(func(s string) { result = s }, func() {}))
	if err != nil || result != "ok" {
		t.Fatal(result, err)
	}
}

func TestValidationFailures(t *testing.T) {
	for _, opt := range []of.Option{
		of.Provide(of.Annotate(func() int { return 3 }, of.As(new(io.Reader)))),
		of.Provide(of.Annotate(func(s string) int { return 3 }, of.From(new(int)))),
		of.Provide(of.Annotate(func() int { return 3 }, of.OnStop(func(string) {}))),
		of.Supply(of.Annotated{Name: "x", Group: "g", Target: 1}),
		of.Invoke(of.Annotate(func(int) {}, of.ParamTags("a"), of.ParamTags("b"))),
		of.Provide(func() (int, int) { return 1, 2 }),
		of.Decorate(nil),
		of.Populate(new(int), (*string)(nil)),
	} {
		if err := of.ValidateApp(opt); err == nil {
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
	var dest struct {
		X int `name:"x"`
	}
	var got int
	_, err := of.New(
		of.Module("m", of.Supply(5, of.Private), of.Provide1(func(n int) inner { return inner{X: n} })),
		of.Invoke1(func(p inputs) { got = p.X }), of.Extract(&dest),
	)
	if err != nil || got != 5 || dest.X != 5 {
		t.Fatal(got, dest, err)
	}
}

func TestRunTimeoutRollback(t *testing.T) {
	cleaned := false
	app, err := of.New(of.StartTimeout(20*time.Millisecond), of.StopTimeout(time.Second),
		of.Invoke1(func(l *of.Lifecycle) {
			l.Append(of.StopHook(func(ctx context.Context) { cleaned = ctx.Err() == nil }))
			l.Append(of.StartHook(func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }))
		}))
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
	_, err := of.New(of.Supply[io.Reader](bytes.NewBufferString("old")),
		of.Replace(of.Annotate(replacement, of.As(new(io.Reader)))),
		of.Populate(&got))
	if err != nil || got != replacement {
		t.Fatal(got, err)
	}
}

func TestConcurrentShutdown(t *testing.T) {
	app, err := of.New()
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
