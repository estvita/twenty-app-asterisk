#!/bin/bash
# Builds the archives of a release into agent/dist: build.sh <version>
set -euo pipefail
cd "$(dirname "$0")"
version=$1
rm -rf dist
for arch in amd64 arm64 armv7 386; do
  name=twenty-agent-linux-$arch
  mkdir -p "dist/$name"
  goarch=$arch goarm=
  if [ "$arch" = armv7 ]; then goarch=arm goarm=7; fi
  CGO_ENABLED=0 GOOS=linux GOARCH=$goarch GOARM=$goarm \
    go build -trimpath -ldflags "-s -w -X main.version=$version" -o "dist/$name/twenty-agent" .
  cp examples/config.ini examples/twenty-agent.service README.md ../LICENSE "dist/$name/"
  tar -C dist --owner=0 --group=0 -czf "dist/$name.tar.gz" "$name"
  rm -r "dist/${name:?}"
done
cd dist && sha256sum ./*.tar.gz | sed 's|\./||' > SHA256SUMS
