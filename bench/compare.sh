#!/bin/sh
# Only the external reference benchmark needs third-party modules.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/omnifuse-compare.XXXXXXXX")
trap 'rm -rf "$tmp"' EXIT
cp "$root"/bench/*_test.go "$root"/bench/testdata/fx_test.go "$tmp/"
cd "$tmp"
export GOWORK=off
go mod init omnifuse.local/compare
go mod edit -go=1.22 -require=github.com/herlanai/omnifuse@v0.0.0 \
    -replace="github.com/herlanai/omnifuse=$root" \
    -require=go.uber.org/fx@v1.24.0 -require=golang.org/x/sys@v0.28.0
go test -mod=mod "$@"
