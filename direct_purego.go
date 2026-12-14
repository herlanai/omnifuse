//go:build !gc || (!amd64 && !arm64) || purego

package omnifuse

func buildItems(items []any) (*App, error) {
	return New(optionsFor(items)...)
}
