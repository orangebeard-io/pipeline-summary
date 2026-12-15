#!/usr/bin/env bash
# Tests install.sh against a fake release directory. Run: bash scripts/install_test.sh
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

os=linux; [ "$(uname -s)" = Darwin ] && os=darwin
arch=amd64; case "$(uname -m)" in arm64|aarch64) arch=arm64 ;; esac
archive="orangebeard-pipeline-summary_1.2.3_${os}_${arch}.tar.gz"

release="$work/releases/download/v1.2.3"
mkdir -p "$release" "$work/pkg"
printf '#!/bin/sh\necho hello from the cli\n' > "$work/pkg/orangebeard-pipeline-summary"
tar -czf "$release/$archive" -C "$work/pkg" orangebeard-pipeline-summary
( cd "$release" && sha256sum "$archive" > checksums.txt 2>/dev/null || shasum -a 256 "$archive" > checksums.txt )

fail() { echo "FAIL: $1" >&2; exit 1; }

# a pinned version installs and runs
bin="$(ORANGEBEARD_PS_BASE_URL="file://$work/releases" ORANGEBEARD_PS_VERSION=1.2.3 bash "$here/install.sh" "$work/out")"
[ "$("$bin")" = "hello from the cli" ] || fail "installed binary does not run"

# a leading v is accepted
ORANGEBEARD_PS_BASE_URL="file://$work/releases" ORANGEBEARD_PS_VERSION=v1.2.3 bash "$here/install.sh" "$work/out2" >/dev/null || fail "v prefix"

# a tampered archive is refused
echo tampered >> "$release/$archive"
if ORANGEBEARD_PS_BASE_URL="file://$work/releases" ORANGEBEARD_PS_VERSION=1.2.3 bash "$here/install.sh" "$work/out3" 2>"$work/err"; then fail "tampered archive was accepted"; fi
grep -q "checksum mismatch" "$work/err" || fail "no checksum message"

# an unknown version fails
if ORANGEBEARD_PS_BASE_URL="file://$work/releases" ORANGEBEARD_PS_VERSION=9.9.9 bash "$here/install.sh" "$work/out4" 2>/dev/null; then fail "unknown version was accepted"; fi

echo "install.sh ok"
