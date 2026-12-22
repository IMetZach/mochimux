#!/usr/bin/env bash
# Copyright (c) 2026 Zach
# SPDX-License-Identifier: MIT
#
# Build MochiMux packages: static CGO_ENABLED=0 binaries, .deb, RPM, and
# Homebrew tarballs plus a formula. VERSION, when set, is the stamp and
# package version (leading "v" is stripped). Otherwise the VERSION file is
# used. Tagged releases pass VERSION from the git tag.
# Usage:
#   scripts/package.sh dist|deb|rpm|homebrew|all|dry-run

set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

MODE="${1:-all}"

resolve_version() {
	local raw
	if [ -n "${VERSION:-}" ]; then
		raw="$VERSION"
	else
		raw="$(cat VERSION)"
	fi
	raw="$(printf '%s' "$raw" | tr -d '[:space:]')"
	raw="${raw#v}"
	if [ -z "$raw" ]; then
		echo "VERSION is empty" >&2
		exit 1
	fi
	case "$raw" in
		*[!A-Za-z0-9._~+-]*)
			echo "invalid VERSION: $raw" >&2
			exit 1
			;;
	esac
	printf '%s' "$raw"
}

VERSION="$(resolve_version)"
DEB_VERSION="${VERSION//-/\~}"
COMMIT="$(git rev-parse --short=12 HEAD 2>/dev/null || echo unknown)"
DATE="$(date -u +%Y-%m-%d)"
MODULE="github.com/IMetZach/mochimux"
LDFLAGS="-s -w -X ${MODULE}/internal/version.stamped=${VERSION} -X ${MODULE}/internal/version.commit=${COMMIT} -X ${MODULE}/internal/version.date=${DATE}"

export CGO_ENABLED=0
export GOTOOLCHAIN=local

DIST="$ROOT/dist"
STAGE="$DIST/stage"

sha256_file() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | awk '{print $1}'
	else
		shasum -a 256 "$1" | awk '{print $1}'
	fi
}

need() {
	command -v "$1" >/dev/null 2>&1 || {
		echo "missing tool: $1" >&2
		exit 1
	}
}

build_bin() {
	local goos="$1" goarch="$2" goarm="${3:-}" out="$4"
	mkdir -p "$(dirname "$out")"
	if [ -n "$goarm" ]; then
		GOOS="$goos" GOARCH="$goarch" GOARM="$goarm" \
			go build -trimpath -ldflags "$LDFLAGS" -o "$out" ./cmd/mochimux
	else
		GOOS="$goos" GOARCH="$goarch" \
			go build -trimpath -ldflags "$LDFLAGS" -o "$out" ./cmd/mochimux
	fi
}

native_bin() {
	local out="$DIST/mochimux-native"
	mkdir -p "$DIST"
	go build -trimpath -ldflags "$LDFLAGS" -o "$out" ./cmd/mochimux
	printf '%s\n' "$out"
}

stage_unix() {
	local bin="$1" root="$2"
	rm -rf "$root"
	mkdir -p \
		"$root/usr/bin" \
		"$root/usr/share/doc/mochimux" \
		"$root/usr/share/licenses/mochimux"
	install -m 0755 "$bin" "$root/usr/bin/mochimux"
	install -m 0644 LICENSE README.md "$root/usr/share/doc/mochimux/"
	install -m 0644 LICENSE "$root/usr/share/licenses/mochimux/LICENSE"
}

build_deb() {
	local debarch="$1" goarch="$2" goarm="${3:-}"
	need dpkg-deb
	local bin="$DIST/bin/mochimux-linux-${goarch}${goarm:+v$goarm}"
	build_bin linux "$goarch" "$goarm" "$bin"
	local root="$STAGE/deb-${debarch}"
	stage_unix "$bin" "$root"
	mkdir -p "$root/DEBIAN"
	cat > "$root/DEBIAN/control" <<EOF
Package: mochimux
Version: ${DEB_VERSION}
Section: utils
Priority: optional
Architecture: ${debarch}
Maintainer: Zach <mochimux@localhost>
Homepage: https://github.com/IMetZach/mochimux
Description: Client/server terminal multiplexer
 MochiMux is a pure Go client/server terminal multiplexer. One binary owns
 sessions, windows, panes, and ptys. Part of the NuriNet suite.
 License: MIT
EOF
	local out="$DIST/mochimux_${DEB_VERSION}_${debarch}.deb"
	dpkg-deb --build --root-owner-group "$root" "$out"
	echo "deb $out"
}

build_rpm() {
	need rpmbuild
	local bin="$DIST/bin/mochimux-linux-amd64"
	build_bin linux amd64 "" "$bin"
	local root="$STAGE/rpm-x86_64"
	stage_unix "$bin" "$root"
	local top="$STAGE/rpmbuild"
	rm -rf "$top"
	mkdir -p "$top"/{BUILD,RPMS,SOURCES,SPECS,SRPMS}
	local spec="$top/SPECS/mochimux.spec"
	cat > "$spec" <<EOF
Name:           mochimux
Version:        ${DEB_VERSION}
Release:        1
Summary:        Client/server terminal multiplexer
License:        MIT
URL:            https://github.com/IMetZach/mochimux
BuildArch:      x86_64
AutoReqProv:    no

%description
MochiMux is a pure Go client/server terminal multiplexer. One binary owns
sessions, windows, panes, and ptys. Part of the NuriNet suite. The binary
is static (CGO_ENABLED=0).

%install
rm -rf %{buildroot}
mkdir -p %{buildroot}
cp -a ${root}/usr %{buildroot}/

%files
%license /usr/share/licenses/mochimux/LICENSE
%doc /usr/share/doc/mochimux/README.md
/usr/bin/mochimux
/usr/share/doc/mochimux/LICENSE

%changelog
* Tue Dec 22 2026 Zach <mochimux@localhost> - ${DEB_VERSION}-1
- Packaging phase static binary
EOF
	rpmbuild --define "_topdir $top" --define "_build_id_links none" -bb "$spec"
	local built
	built="$(find "$top/RPMS" -name 'mochimux-*.rpm' | head -n 1)"
	local out="$DIST/mochimux-${DEB_VERSION}-1.x86_64.rpm"
	cp "$built" "$out"
	echo "rpm $out"
}

build_homebrew() {
	local arch="$1"
	local bin="$DIST/bin/mochimux-darwin-${arch}"
	build_bin darwin "$arch" "" "$bin"
	local root="$STAGE/brew-${arch}"
	rm -rf "$root"
	mkdir -p "$root/bin"
	install -m 0755 "$bin" "$root/bin/mochimux"
	install -m 0644 LICENSE README.md "$root/"
	local tar="$DIST/mochimux-${VERSION}-darwin-${arch}.tar.gz"
	tar -C "$root" -czf "$tar" .
	echo "brew $tar"
}

write_formula() {
	local formula="$DIST/mochimux.rb"
	local arm sha_arm amd sha_amd
	arm="$DIST/mochimux-${VERSION}-darwin-arm64.tar.gz"
	amd="$DIST/mochimux-${VERSION}-darwin-amd64.tar.gz"
	sha_arm="$(sha256_file "$arm")"
	sha_amd="$(sha256_file "$amd")"
	local sum
	for sum in "$sha_arm" "$sha_amd"; do
		if ! [[ "$sum" =~ ^[0-9a-f]{64}$ ]]; then
			echo "invalid sha256: $sum" >&2
			exit 1
		fi
	done
	local url_arm url_amd tag
	if [ -n "${GITHUB_REF_NAME:-}" ] && [[ "${GITHUB_REF_NAME}" == v* ]]; then
		tag="${GITHUB_REF_NAME}"
		url_arm="https://github.com/IMetZach/mochimux/releases/download/${tag}/mochimux-${VERSION}-darwin-arm64.tar.gz"
		url_amd="https://github.com/IMetZach/mochimux/releases/download/${tag}/mochimux-${VERSION}-darwin-amd64.tar.gz"
	else
		url_arm="file://${arm}"
		url_amd="file://${amd}"
	fi
	local url
	for url in "$url_arm" "$url_amd"; do
		case "$url" in
			https://github.com/IMetZach/mochimux/releases/download/v*/mochimux-"${VERSION}"-darwin-*.tar.gz) ;;
			file:///*) ;;
			*)
				echo "invalid formula url: $url" >&2
				exit 1
				;;
		esac
	done
	cat > "$formula" <<EOF
# Copyright (c) 2026 Zach
# SPDX-License-Identifier: MIT
# typed: false
# frozen_string_literal: true
class Mochimux < Formula
  desc "Client/server terminal multiplexer"
  homepage "https://github.com/IMetZach/mochimux"
  version "${VERSION}"
  license "MIT"

  on_macos do
    on_arm do
      url "${url_arm}"
      sha256 "${sha_arm}"
    end
    on_intel do
      url "${url_amd}"
      sha256 "${sha_amd}"
    end
  end

  def install
    bin.install "bin/mochimux"
  end

  test do
    output = shell_output("#{bin}/mochimux -V")
    assert_match "mochimux", output
    assert_match "${VERSION}", output
  end
end
EOF
	echo "formula $formula"
}

do_dist() {
	mkdir -p "$DIST/bin"
	build_bin darwin arm64 "" "$DIST/bin/mochimux-darwin-arm64"
	build_bin darwin amd64 "" "$DIST/bin/mochimux-darwin-amd64"
	build_bin linux amd64 "" "$DIST/bin/mochimux-linux-amd64"
	build_bin linux arm64 "" "$DIST/bin/mochimux-linux-arm64"
	build_bin linux arm 6 "$DIST/bin/mochimux-linux-armv6"
	local f
	for f in "$DIST/bin"/mochimux-*; do
		file "$f" || true
	done
}

do_deb() {
	mkdir -p "$DIST/bin"
	build_deb amd64 amd64
	build_deb arm64 arm64
	build_deb armhf arm 6
}

do_rpm() {
	mkdir -p "$DIST/bin"
	build_rpm
}

do_homebrew() {
	mkdir -p "$DIST/bin"
	build_homebrew arm64
	build_homebrew amd64
	write_formula
}

verify() {
	local native
	native="$(native_bin)"
	"$native" -V | grep -F "mochimux"
	"$native" -V | grep -F "$VERSION"

	local deb rpm
	for deb in "$DIST"/mochimux_"${DEB_VERSION}"_*.deb; do
		[ -f "$deb" ] || continue
		dpkg-deb -I "$deb" | grep -F "Package: mochimux"
		dpkg-deb -I "$deb" | grep -F "Version: ${DEB_VERSION}"
		dpkg-deb -I "$deb" | grep -F "MIT" || dpkg-deb -c "$deb" | grep -F LICENSE
		dpkg-deb -c "$deb" | grep -F "./usr/bin/mochimux"
		echo "verified $deb"
	done
	for rpm in "$DIST"/mochimux-"${DEB_VERSION}"-*.rpm; do
		[ -f "$rpm" ] || continue
		rpm -qip "$rpm" | grep -F "Name        : mochimux"
		rpm -qip "$rpm" | grep -F "Version     : ${DEB_VERSION}"
		rpm -qip "$rpm" | grep -F "License     : MIT"
		rpm -qlp "$rpm" | grep -F "/usr/bin/mochimux"
		echo "verified $rpm"
	done
	if [ -f "$DIST/mochimux.rb" ]; then
		grep -F "license \"MIT\"" "$DIST/mochimux.rb"
		grep -F "version \"${VERSION}\"" "$DIST/mochimux.rb"
		grep -F "mochimux-${VERSION}-darwin-arm64.tar.gz" "$DIST/mochimux.rb"
		grep -F "mochimux-${VERSION}-darwin-amd64.tar.gz" "$DIST/mochimux.rb"
		grep -Eq 'sha256 "[0-9a-f]{64}"' "$DIST/mochimux.rb"
		if grep -Eq 'version "v' "$DIST/mochimux.rb"; then
			echo "formula version must not keep a leading v" >&2
			exit 1
		fi
		echo "verified $DIST/mochimux.rb"
	fi
	# Static binaries: no PT_INTERP on Linux builds when file(1) is available.
	if command -v file >/dev/null 2>&1 && [ -f "$DIST/bin/mochimux-linux-amd64" ]; then
		file "$DIST/bin/mochimux-linux-amd64" | grep -Eiq 'statically linked|static-pie'
	fi
}

case "$MODE" in
	dist) do_dist ;;
	deb) do_deb ;;
	rpm) do_rpm ;;
	homebrew) do_homebrew ;;
	all)
		do_dist
		do_deb
		do_rpm
		do_homebrew
		;;
	dry-run)
		do_dist
		do_deb
		do_rpm
		do_homebrew
		verify
		;;
	*)
		echo "usage: $0 dist|deb|rpm|homebrew|all|dry-run" >&2
		exit 2
		;;
esac
