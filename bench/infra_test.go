package bench

import (
	"testing"

	of "github.com/herlanai/omnifuse"
)

// Mirrors a configuration, a logger adapter, a private database dialect
// and a repository consumed through its concrete type and three interfaces.
type dialect interface{ Name() string }
type driver struct{}

func (driver) Name() string { return "test" }

type logger struct{ log *logAdapter }
type logAdapter struct{}

func (l *logger) Slog() *logAdapter { return l.log }

type reader interface{ Read() }
type writer interface{ Write() }
type productStore interface{ Product() }
type repository struct {
	port   int
	log    *logAdapter
	driver dialect
}

func (*repository) Read()    {}
func (*repository) Write()   {}
func (*repository) Product() {}
func (r *repository) New(c config, l *logAdapter, d dialect) error {
	r.port, r.log, r.driver = c.port, l, d
	return nil
}
func newRepository(c config, l *logAdapter, d dialect) (*repository, error) {
	r := new(repository)
	return r, r.New(c, l, d)
}
func useRepository(r *repository, read reader, write writer, products productStore) {
	if read != r || write != r || products != r || r.port != 8080 || r.log == nil || r.driver.Name() != "test" {
		panic("incorrect repository wiring")
	}
}
func infra(c config, l *logger, d dialect) of.Option {
	return of.Module("infra", c, l, l.Slog, of.Local(d), newRepository)
}
func BenchmarkInfra(b *testing.B) {
	c, l, d := config{8080}, &logger{&logAdapter{}}, dialect(driver{})
	b.Run("Module", func(b *testing.B) {
		measure(b, func() (*of.App, error) { return of.Build(infra(c, l, d), useRepository) }, false)
	})
	b.Run("Component", func(b *testing.B) {
		measure(b, func() (*of.App, error) {
			return of.Build(of.Module("infra", c, l, l.Slog, of.Local(d), of.Component[repository]()), useRepository)
		}, false)
	})
	// Alternating the first two types forces a plan miss for every app.
	b.Run("Alternating", func(b *testing.B) {
		swap := false
		measure(b, func() (*of.App, error) {
			swap = !swap
			if swap {
				return of.Build(of.Module("infra", l, c, l.Slog, of.Local(d), newRepository), useRepository)
			}
			return of.Build(infra(c, l, d), useRepository)
		}, false)
	})
}
