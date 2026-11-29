#!/usr/bin/env bash
# Builds release archives for every supported platform:
#
#   scripts/build-release.sh v1.2.3 [dist]
#
# Each archive holds the binary, README.md and LICENSE: a .tar.gz for Linux
# and macOS, a .zip for Windows. SHA256SUMS lists their checksums.
set -euo pipefail

version=${1:?usage: $0 VERSION [OUTDIR]}
out=${2:-dist}
targets="linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64"

rm -rf "$out"
mkdir -p "$out"
for target in $targets; do
	os=${target%/*}
	arch=${target#*/}
	name="sl-leap-chat-tui-$version-$os-$arch"
	exe=sl-leap-chat-tui
	[ "$os" = windows ] && exe=sl-leap-chat-tui.exe

	mkdir -p "$out/$name"
	CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath \
		-ldflags "-s -w -X main.version=$version" \
		-o "$out/$name/$exe" ./cmd/sl-leap-chat-tui
	cp README.md LICENSE "$out/$name/"

	if [ "$os" = windows ]; then
		(cd "$out" && zip -qr "$name.zip" "$name")
	else
		tar -C "$out" -czf "$out/$name.tar.gz" "$name"
	fi
	rm -rf "${out:?}/$name"
	echo "built $name"
done
(cd "$out" && sha256sum -- *.tar.gz *.zip > SHA256SUMS)
