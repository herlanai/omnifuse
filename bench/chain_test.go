package bench

import (
	"testing"

	of "github.com/herlanai/omnifuse"
	"go.uber.org/fx"
)

// Distinct types force each framework to resolve the entire chain.
type layer[ID any] struct{ depth int }

func root() *layer[[1]byte]                   { return &layer[[1]byte]{1} }
func next[A, B any](prev *layer[A]) *layer[B] { return &layer[B]{prev.depth + 1} }
func check(l *layer[[20]byte]) {
	if l.depth != 20 {
		panic("incomplete chain")
	}
}

func BenchmarkChain20(b *testing.B) {
	b.Run("Fx", func(b *testing.B) {
		measure(b, func() (*fx.App, error) {
			a := fx.New(fx.NopLogger, fx.Provide(root,
				next[[1]byte, [2]byte],
				next[[2]byte, [3]byte],
				next[[3]byte, [4]byte],
				next[[4]byte, [5]byte],
				next[[5]byte, [6]byte],
				next[[6]byte, [7]byte],
				next[[7]byte, [8]byte],
				next[[8]byte, [9]byte],
				next[[9]byte, [10]byte],
				next[[10]byte, [11]byte],
				next[[11]byte, [12]byte],
				next[[12]byte, [13]byte],
				next[[13]byte, [14]byte],
				next[[14]byte, [15]byte],
				next[[15]byte, [16]byte],
				next[[16]byte, [17]byte],
				next[[17]byte, [18]byte],
				next[[18]byte, [19]byte],
				next[[19]byte, [20]byte],
			), fx.Invoke(check))
			return a, a.Err()
		}, false)
	})
	b.Run("Omnifuse", func(b *testing.B) {
		measure(b, func() (*of.App, error) {
			return of.New(of.Provide(root),
				of.Provide(next[[1]byte, [2]byte]),
				of.Provide(next[[2]byte, [3]byte]),
				of.Provide(next[[3]byte, [4]byte]),
				of.Provide(next[[4]byte, [5]byte]),
				of.Provide(next[[5]byte, [6]byte]),
				of.Provide(next[[6]byte, [7]byte]),
				of.Provide(next[[7]byte, [8]byte]),
				of.Provide(next[[8]byte, [9]byte]),
				of.Provide(next[[9]byte, [10]byte]),
				of.Provide(next[[10]byte, [11]byte]),
				of.Provide(next[[11]byte, [12]byte]),
				of.Provide(next[[12]byte, [13]byte]),
				of.Provide(next[[13]byte, [14]byte]),
				of.Provide(next[[14]byte, [15]byte]),
				of.Provide(next[[15]byte, [16]byte]),
				of.Provide(next[[16]byte, [17]byte]),
				of.Provide(next[[17]byte, [18]byte]),
				of.Provide(next[[18]byte, [19]byte]),
				of.Provide(next[[19]byte, [20]byte]),
				of.Invoke(check))
		}, false)
	})
	b.Run("Typed", func(b *testing.B) {
		measure(b, func() (*of.App, error) {
			return of.New(of.Provide0(root),
				of.Provide1(next[[1]byte, [2]byte]),
				of.Provide1(next[[2]byte, [3]byte]),
				of.Provide1(next[[3]byte, [4]byte]),
				of.Provide1(next[[4]byte, [5]byte]),
				of.Provide1(next[[5]byte, [6]byte]),
				of.Provide1(next[[6]byte, [7]byte]),
				of.Provide1(next[[7]byte, [8]byte]),
				of.Provide1(next[[8]byte, [9]byte]),
				of.Provide1(next[[9]byte, [10]byte]),
				of.Provide1(next[[10]byte, [11]byte]),
				of.Provide1(next[[11]byte, [12]byte]),
				of.Provide1(next[[12]byte, [13]byte]),
				of.Provide1(next[[13]byte, [14]byte]),
				of.Provide1(next[[14]byte, [15]byte]),
				of.Provide1(next[[15]byte, [16]byte]),
				of.Provide1(next[[16]byte, [17]byte]),
				of.Provide1(next[[17]byte, [18]byte]),
				of.Provide1(next[[18]byte, [19]byte]),
				of.Provide1(next[[19]byte, [20]byte]),
				of.Invoke1(check))
		}, false)
	})
}
