#!/bin/sh
# Installs or updates shelp: https://github.com/rdingram/shelp
# Set SHELP_INSTALL_DIR to install somewhere other than ~/.local/bin.
set -eu

repo=https://github.com/rdingram/shelp

fail() {
  echo "shelp: $1" >&2
  exit 1
}

# Everything is in a function, so a download that is cut off runs nothing.
main() {
  dir=${SHELP_INSTALL_DIR:-$HOME/.local/bin}

  os=$(uname -s | tr '[:upper:]' '[:lower:]')
  case $(uname -m) in
    x86_64 | amd64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    armv6l | armv7l) arch=armv6 ;;
    i386 | i686) arch=386 ;;
    riscv64) arch=riscv64 ;;
    *) arch=$(uname -m) ;;
  esac
  case ${os}_$arch in
    linux_amd64 | linux_arm64 | linux_armv6 | linux_386 | linux_riscv64) ;;
    darwin_amd64 | darwin_arm64 | freebsd_amd64 | freebsd_arm64) ;;
    openbsd_amd64 | netbsd_amd64) ;;
    *) fail "there is no build for $os on $arch" ;;
  esac
  command -v curl >/dev/null || fail "curl is needed to download shelp"

  # The latest release page redirects to its tag.
  latest=$(curl -fsSL -o /dev/null -w '%{url_effective}' "$repo/releases/latest") ||
    fail "cannot reach $repo"
  version=${latest##*/v}
  case $version in
    [0-9]*) ;;
    *) fail "cannot find the latest release" ;;
  esac

  name=shelp_${version}_${os}_$arch
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  echo "Downloading shelp $version for $os $arch"
  for file in "$name.tar.gz" checksums.txt; do
    curl -fsSL -o "$tmp/$file" "$repo/releases/download/v$version/$file" ||
      fail "cannot download $file"
  done

  want=$(awk -v file="$name.tar.gz" '$2 == file { print $1 }' "$tmp/checksums.txt")
  if command -v sha256sum >/dev/null; then
    got=$(sha256sum "$tmp/$name.tar.gz" | cut -d ' ' -f 1)
  elif command -v shasum >/dev/null; then
    got=$(shasum -a 256 "$tmp/$name.tar.gz" | cut -d ' ' -f 1)
  else
    got=$(sha256 -q "$tmp/$name.tar.gz")
  fi
  [ -n "$want" ] && [ "$got" = "$want" ] || fail "the download is damaged, please try again"

  tar -xzf "$tmp/$name.tar.gz" -C "$tmp"
  mkdir -p "$dir"
  # Move into place, which also works while an old copy is running.
  cp "$tmp/$name/shelp" "$dir/.shelp-new"
  chmod 755 "$dir/.shelp-new"
  mv -f "$dir/.shelp-new" "$dir/shelp"
  echo "Installed $dir/shelp"

  case :$PATH: in
    *":$dir:"*) echo "Run shelp --setup to add your API key." ;;
    *)
      echo "$dir is not in your PATH. Add this line to ~/.bashrc or ~/.zshrc and open a new terminal:"
      echo "  export PATH=\"$dir:\$PATH\""
      echo "Then run shelp --setup to add your API key."
      ;;
  esac
}

main
