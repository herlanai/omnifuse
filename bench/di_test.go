package bench

import (
	"context"
	"testing"

	of "github.com/herlanai/omnifuse"
)

type config struct{ port int }
type store struct{ cfg *config }
type service struct{ db *store }
type server struct {
	cfg     *config
	svc     *service
	running bool
}

func newConfig() *config                      { return &config{8080} }
func newStore(c *config) (*store, error)      { return &store{c}, nil }
func newService(db *store) *service           { return &service{db} }
func newServer(c *config, s *service) *server { return &server{cfg: c, svc: s} }

var sink *server

func use(s *server) {
	if s.cfg != s.svc.db.cfg || s.cfg.port != 8080 {
		panic("invalid graph")
	}
	sink = s
}

func (s *server) start(context.Context) error { s.running = true; return nil }
func (s *server) stop(context.Context) error {
	if !s.running {
		panic("missing start")
	}
	s.running = false
	return nil
}

func ofServer(c *config, s *service, lc *of.Lifecycle) *server {
	srv := newServer(c, s)
	lc.Append(of.Hook{OnStart: srv.start, OnStop: srv.stop})
	return srv
}

func standard() (*of.App, error) {
	return of.New(of.Provide(newConfig), of.Provide(newStore), of.Provide(newService), of.Provide(newServer), of.Invoke(use))
}
func typed() (*of.App, error) {
	return of.New(of.Provide0(newConfig), of.TryProvide1(newStore), of.Provide1(newService), of.Provide2(newServer), of.Invoke1(use))
}

type application interface {
	Start(context.Context) error
	Stop(context.Context) error
}

func measure[A application](b *testing.B, build func() (A, error), lifecycle bool) {
	b.Helper()
	ctx := context.Background()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		a, err := build()
		if err != nil {
			b.Fatal(err)
		}
		if lifecycle {
			if err = a.Start(ctx); err != nil {
				b.Fatal(err)
			}
			if err = a.Stop(ctx); err != nil {
				b.Fatal(err)
			}
		}
	}
}

func BenchmarkNew(b *testing.B) {
	b.Run("Build", func(b *testing.B) {
		measure(b, func() (*of.App, error) {
			return of.Build(newConfig, newStore, newService, newServer, use)
		}, false)
	})
	b.Run("Omnifuse", func(b *testing.B) { measure(b, standard, false) })
	b.Run("Typed", func(b *testing.B) { measure(b, typed, false) })
}

func BenchmarkLifecycle(b *testing.B) {
	b.Run("Build", func(b *testing.B) {
		measure(b, func() (*of.App, error) {
			return of.Build(newConfig, newStore, newService, ofServer, use)
		}, true)
	})
	b.Run("Omnifuse", func(b *testing.B) {
		measure(b, func() (*of.App, error) {
			return of.New(of.Provide(newConfig), of.Provide(newStore), of.Provide(newService), of.Provide(ofServer), of.Invoke(use))
		}, true)
	})
	b.Run("Typed", func(b *testing.B) {
		measure(b, func() (*of.App, error) {
			return of.New(of.Provide0(newConfig), of.TryProvide1(newStore), of.Provide1(newService), of.Provide3(ofServer), of.Invoke1(use))
		}, true)
	})
}

// Match the quick start: supply one value, call one constructor, return its result.
func BenchmarkResolve(b *testing.B) {
	cfg := newConfig()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		db, err := of.Resolve[*store](cfg, newStore)
		if err != nil || db == nil || db.cfg != cfg {
			b.Fatalf("unexpected store %v, err %v", db, err)
		}
	}
}
