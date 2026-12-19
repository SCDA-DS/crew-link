#!/usr/bin/env bash
# Builds CrewLink.exe reproducibly (Go 1.24.7, no cgo, no VCS stamp) into public/download/, with its SHA-256.
# CI rebuilds it and checks the hash, so the exe on the website always matches this source.
set -euo pipefail
cd "$(dirname "$0")"
out=../public/download
mkdir -p "$out"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags "-H windowsgui -s -w -buildid=" -o "$out/CrewLink.exe" .
( cd "$out" && sha256sum CrewLink.exe > CrewLink.exe.sha256 && cat CrewLink.exe.sha256 )
ver=$(sed -n 's/^const version = "\(.*\)"/\1/p' app.go)
sha=$(cut -d' ' -f1 "$out/CrewLink.exe.sha256")
printf '{"version":"%s","sha256":"%s","file":"CrewLink.exe"}\n' "$ver" "$sha" > "$out/version.json"
