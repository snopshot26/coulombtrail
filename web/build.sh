#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
mkdir -p docs
GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" -o docs/analyzer.wasm ./cmd/web
lib="$(go env GOROOT)/lib/wasm"
if [ ! -f "$lib/wasm_exec.js" ]; then lib="$(go env GOROOT)/misc/wasm"; fi
cp "$lib/wasm_exec.js" web/worker.js docs/
license="$(go env GOROOT)/LICENSE"
if [ ! -f "$license" ]; then license="/usr/share/doc/$(basename "$(go env GOROOT)" | sed s/^go-/golang-/)-src/copyright"; fi
if [ ! -f "$license" ]; then license=/usr/share/doc/golang-src/copyright; fi
cp "$license" docs/go-license.txt
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
go build -o "$work/ct" ./cmd/coulombtrail
"$work/ct" demo -out "$work/sample"
"$work/ct" compare -marker D0 -html "$work/standalone.html" -json docs/example.json "$work/sample/before.csv" "$work/sample/after.csv"
python3 web/assemble.py "$work/standalone.html" "$work/sample"
