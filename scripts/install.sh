#!/bin/sh
# Builds asdlc-init from this checkout and installs it for the current user.
# When Go is missing or too old, it first downloads Go, checks the published
# checksum, and keeps it apart from any other Go. It needs no root access.
#
# Usage: scripts/install.sh
#   BINDIR  where asdlc-init goes    (default: ~/.local/bin)
#   GO_DIR  where a downloaded Go goes (default: ~/.local/share/asdlc-init)
#   VERSION the version to build in
set -eu

GO_VERSION=1.27.5
SHA256_LINUX_AMD64=174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91
SHA256_LINUX_ARM64=6646f0fca41f88090aef3ebbfc2b93a80b33c329f16f8a140302809eea0ebbdb
SHA256_DARWIN_AMD64=830cfc7aa9cac957f03908131bee2a0e0e5d5b22f1596e2b5dcdd8740e1ee597
SHA256_DARWIN_ARM64=fc3e42ad253316ca380b8c79650e5949a2070035240bcba14020400eef19d2b0

root=$(cd "$(dirname "$0")/.." && pwd)
bindir=${BINDIR:-$HOME/.local/bin}
go_dir=${GO_DIR:-${XDG_DATA_HOME:-$HOME/.local/share}/asdlc-init}
version=${VERSION:-0.1.0}
needed=$(awk '$1 == "go" { print $2; exit }' "$root/go.mod")

fail() {
	echo "$*" >&2
	exit 1
}

# Usage: recent_enough <go program>. True when it is at least the version in go.mod.
recent_enough() {
	# Outside the checkout and with "local", Go reports itself and downloads nothing.
	have=$(cd / && GOTOOLCHAIN=local "$1" env GOVERSION 2>/dev/null) || return 1
	echo "${have#go} $needed" | awk '{
		split($1, a, "."); split($2, b, ".")
		for (i = 1; i <= 3; i++) if (a[i] + 0 != b[i] + 0) exit !(a[i] + 0 > b[i] + 0)
	}'
}

download() {
	if command -v curl >/dev/null 2>&1; then
		curl -fL --retry 3 --progress-bar -o "$2" "$1"
	elif command -v wget >/dev/null 2>&1; then
		wget -O "$2" "$1"
	else
		fail "Install curl or wget first, for example: sudo apt install curl"
	fi
}

checksum() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1"
	else
		shasum -a 256 "$1"
	fi | cut -d ' ' -f 1
}

install_go() {
	case "$(uname -s) $(uname -m)" in
	"Linux x86_64" | "Linux amd64") platform=linux-amd64 want=$SHA256_LINUX_AMD64 ;;
	"Linux aarch64" | "Linux arm64") platform=linux-arm64 want=$SHA256_LINUX_ARM64 ;;
	"Darwin x86_64") platform=darwin-amd64 want=$SHA256_DARWIN_AMD64 ;;
	"Darwin arm64") platform=darwin-arm64 want=$SHA256_DARWIN_ARM64 ;;
	*) fail "No Go download is set up for $(uname -s) $(uname -m). Install Go $needed or newer from https://go.dev/dl/ and run this again" ;;
	esac
	mkdir -p "$go_dir"
	work=$(mktemp -d "$go_dir/.download-XXXXXX")
	trap 'rm -rf "$work"' EXIT
	trap 'exit 1' INT TERM
	echo "Downloading Go $GO_VERSION to $1"
	download "https://go.dev/dl/go$GO_VERSION.$platform.tar.gz" "$work/go.tar.gz"
	[ "$(checksum "$work/go.tar.gz")" = "$want" ] || fail "The Go download does not match its published checksum. Nothing was installed"
	tar -xzf "$work/go.tar.gz" -C "$work"
	mv "$work/go" "$1"
}

go=
own=$go_dir/go$GO_VERSION
for candidate in "$(command -v go || true)" /usr/local/go/bin/go "$own/bin/go"; do
	if [ -n "$candidate" ] && [ -x "$candidate" ] && recent_enough "$candidate"; then
		go=$candidate
		break
	fi
done
if [ -z "$go" ]; then
	echo "asdlc-init needs Go $needed or newer, and this machine has none."
	[ ! -e "$own" ] || fail "$own exists but does not work. Delete it and run this again"
	install_go "$own"
	go=$own/bin/go
fi

echo "Building asdlc-init $version with $(cd / && GOTOOLCHAIN=local "$go" env GOVERSION)"
mkdir -p "$bindir"
bindir=$(cd "$bindir" && pwd)
# GOROOT of another Go would mix two versions. Git refuses a checkout that
# another user owns, as on a Windows drive in WSL, and the build needs no Git.
(cd "$root" && unset GOROOT && CGO_ENABLED=0 GOTOOLCHAIN=local GOOS='' GOARCH='' \
	"$go" build -trimpath -buildvcs=false -ldflags "-s -w -X main.version=$version" -o "$bindir/asdlc-init" ./cmd/asdlc-init)
echo "Installed $bindir/asdlc-init"

found=$(command -v asdlc-init || true)
if [ -z "$found" ]; then
	echo
	echo "Your shell does not look in $bindir yet. Run this once:"
	case "${SHELL:-}" in
	*/zsh) rc=.zshrc ;;
	*) rc=.bashrc ;;
	esac
	echo "  echo 'export PATH=\"$bindir:\$PATH\"' >> ~/$rc && . ~/$rc"
elif [ "$found" != "$bindir/asdlc-init" ]; then
	echo "Another asdlc-init comes first in your PATH: $found. Delete it to use the new one."
fi
echo
echo "Start with: asdlc-init new"
