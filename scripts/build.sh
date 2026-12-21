#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
mkdir -p plugin/runtime
for target in ${*:-linux-amd64 linux-arm64 darwin-amd64 darwin-arm64 windows-amd64}; do
  file="$target"
  case "$target" in windows-*) file="$file.exe";; esac
  GOOS="${target%-*}" GOARCH="${target#*-}" CGO_ENABLED=0 go build -buildvcs=false -trimpath -ldflags="-s -w" -o "plugin/runtime/$file" .
done
