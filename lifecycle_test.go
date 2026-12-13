package omnifuse_test

import (
	"context"
	"errors"
	"testing"

	of "github.com/herlanai/omnifuse"
)

func withHooks(t *testing.T, hooks ...of.Hook) *of.App {
	t.Helper()
	app, err := of.New(of.Invoke1(func(l *of.Lifecycle) {
		for _, h := range hooks {
			l.Append(h)
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	return app
}

func TestLifecycle(t *testing.T) {
	ctx := context.Background()
	a, b := errors.New("a"), errors.New("b")
	order := ""
	record := func(s string, err error) func(context.Context) error {
		return func(context.Context) error { order += s; return err }
	}
	app := withHooks(t, of.Hook{OnStart: record("A", nil), OnStop: record("a", a)}, of.Hook{OnStart: record("B", nil), OnStop: record("b", b)})
	if err := app.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := app.Stop(ctx); !errors.Is(err, a) || !errors.Is(err, b) {
		t.Fatal(err)
	}
	if app.Stop(ctx) != nil || app.Start(ctx) != of.ErrState || order != "ABba" {
		t.Fatalf("order=%s", order)
	}
}

func TestRollback(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	start, stop := errors.New("start"), errors.New("stop")
	app := withHooks(t, of.Hook{OnStop: func(c context.Context) error {
		if c.Err() != nil {
			t.Fatal("cancelled rollback")
		}
		return stop
	}}, of.Hook{OnStart: func(context.Context) error { cancel(); return start }, OnStop: func(context.Context) error { t.Fatal("stopped failed hook"); return nil }})
	if err := app.Start(ctx); !errors.Is(err, start) || !errors.Is(err, stop) {
		t.Fatal(err)
	}
	if err := app.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if err := withHooks(t).Start(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestConcurrentTransitions(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	app := withHooks(t, of.Hook{OnStart: func(context.Context) error { close(entered); <-release; return nil }})
	ctx := context.Background()
	done := make(chan error)
	go func() { done <- app.Start(ctx) }()
	<-entered
	if app.Start(ctx) != of.ErrState || app.Stop(ctx) != of.ErrState {
		t.Error("overlapping transition")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := app.Stop(ctx); err != nil {
		t.Fatal(err)
	}
}

// waitingContext signals when Run has begun waiting for shutdown.
type waitingContext struct {
	context.Context
	waiting chan struct{}
}

func (c waitingContext) Done() <-chan struct{} {
	close(c.waiting)
	return c.Context.Done()
}

func TestRun(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopped := errors.New("shutdown")
	app := withHooks(t, of.Hook{OnStop: func(c context.Context) error {
		if c.Err() != nil {
			return c.Err()
		}
		return stopped
	}})
	done := make(chan error, 1)
	waiting := make(chan struct{})
	go func() { done <- app.Run(waitingContext{ctx, waiting}) }()
	<-waiting
	cancel()
	if err := <-done; !errors.Is(err, stopped) {
		t.Fatal(err)
	}
}
