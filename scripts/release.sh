#!/usr/bin/env bash
# Build release archives for every supported system into dist/.
# Usage: scripts/release.sh 0.1.0
set -euo pipefail

version=${1:?usage: scripts/release.sh VERSION}
version=${version#v}
if [[ ! $version =~ ^[0-9]+\.[0-9]+\.[0-9]+([-.][0-9A-Za-z.]+)?$ ]]; then
  echo "version should look like 0.1.0" >&2
  exit 1
fi
cd "$(dirname "$0")/.."

# GOOS/GOARCH. 32-bit ARM is built for ARMv6, which also runs on ARMv7.
targets=(
  linux/amd64 linux/arm64 linux/arm linux/386 linux/riscv64
  darwin/amd64 darwin/arm64
  freebsd/amd64 freebsd/arm64 openbsd/amd64 netbsd/amd64
)

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# notices prints the licences of Go and of every library in the program, which
# have to be included with it.
notices() {
  echo "shelp includes the following software."
  {
    echo "Go $(go env GOROOT)"
    go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' . | sort -u
  } | while read -r module dir; do
    local found=
    for file in "$dir"/LICEN[CS]E* "$dir"/COPYING*; do
      [[ -f $file ]] || continue
      found=1
      printf '\n======== %s ========\n\n' "$module"
      cat "$file"
    done
    if [[ -z $found ]]; then
      echo "no licence found for $module" >&2
      exit 1
    fi
  done
}

build() {
  local version=$1 work=$2 os=${3%/*} arch=${3#*/}
  local name=shelp_${version}_${os}_${arch/%arm/armv6}
  mkdir -p "$work/$name"
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch GOARM=6 go build -trimpath -buildvcs=false \
    -ldflags "-s -w -X main.version=$version" -o "$work/$name/shelp" .
  cp README.md LICENSE "$work/$name/"
  mkdir "$work/$name/docs"
  cp docs/reference.md "$work/$name/docs/"
  GOOS=$os GOARCH=$arch notices > "$work/$name/THIRD_PARTY_LICENSES"
  # Keep the builder's user name out of the archive.
  tar --owner=0 --group=0 --numeric-owner -C "$work" -czf "$work/$name.tar.gz" "$name"
  echo "built $name"
}
export -f build notices

printf '%s\n' "${targets[@]}" |
  xargs -P 4 -I{} bash -euc 'build "$@"' _ "$version" "$work" {}

mkdir -p dist
rm -f dist/shelp_*.tar.gz dist/checksums.txt
mv "$work"/*.tar.gz dist/
(cd dist && sha256sum shelp_*.tar.gz > checksums.txt)
echo "release $version is in dist/"
