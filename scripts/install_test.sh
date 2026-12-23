#!/usr/bin/env bash
# Tests install.sh against a fake release directory. Run: bash scripts/install_test.sh
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

case "$(uname -s)" in
  Darwin*) os=darwin ;;
  MINGW*|MSYS*|CYGWIN*) os=windows; work="$(cygpath -m "$work")" ;;
  *) os=linux ;;
esac
arch=amd64; case "$(uname -m)" in arm64|aarch64) arch=arm64 ;; esac
ext=tar.gz; exe=
if [ "$os" = windows ]; then ext=zip; exe=.exe; fi
archive="orangebeard-pipeline-summary_1.2.3_${os}_${arch}.${ext}"

release="$work/releases/download/v1.2.3"
mkdir -p "$release" "$work/pkg"
printf '#!/bin/sh\necho hello from the cli\n' > "$work/pkg/orangebeard-pipeline-summary$exe"
if [ "$os" = windows ]; then
  # Git Bash has no zip; the tar that ships with Windows can write one
  "$(cygpath -u "$SYSTEMROOT")/System32/tar.exe" -a -cf "$release/$archive" -C "$work/pkg" "orangebeard-pipeline-summary$exe"
else
  tar -czf "$release/$archive" -C "$work/pkg" orangebeard-pipeline-summary
fi
( cd "$release" && { sha256sum "$archive" 2>/dev/null || shasum -a 256 "$archive"; } | sed "s/ [*]/  /" > checksums.txt )  # two spaces, as in the real releases

# file:///tmp/... or file:///C:/...
releases="file:///$(echo "$work/releases" | sed 's|^/||')"

fail() { echo "FAIL: $1" >&2; exit 1; }

# a pinned version installs and runs
bin="$(ORANGEBEARD_PS_BASE_URL="$releases" ORANGEBEARD_PS_VERSION=1.2.3 bash "$here/install.sh" "$work/out")"
[ "$("$bin")" = "hello from the cli" ] || fail "installed binary does not run"

# a leading v is accepted
ORANGEBEARD_PS_BASE_URL="$releases" ORANGEBEARD_PS_VERSION=v1.2.3 bash "$here/install.sh" "$work/out2" >/dev/null || fail "v prefix"

# a directory with backslashes works, such as RUNNER_TEMP on the Windows runners of GitHub (D:\a\_temp)
if [ "$os" = windows ]; then backslash="$(cygpath -w "$work")\\back\\slash"; else backslash="$work/back\\slash"; fi
bin="$(ORANGEBEARD_PS_BASE_URL="$releases" ORANGEBEARD_PS_VERSION=1.2.3 bash "$here/install.sh" "$backslash")" || fail "directory with a backslash"
[ "$("$bin")" = "hello from the cli" ] || fail "binary in a directory with a backslash does not run"

# without unzip, as on the Windows runners of GitHub: a PATH with only these tools
mkdir -p "$work/tools"
for tool in chmod curl cut cygpath grep gzip mkdir sha256sum shasum tar uname; do
  real="$(command -v "$tool")" || continue
  printf '#!/bin/sh\nexec "%s" "$@"\n' "$real" > "$work/tools/$tool"
  chmod +x "$work/tools/$tool"
done
tools="$work/tools"; [ "$os" = windows ] && tools="$(cygpath -u "$tools")"
bash="$(command -v bash)"
if PATH="$tools" "$bash" -c 'command -v unzip' >/dev/null; then fail "unzip is still in PATH"; fi
bin="$(PATH="$tools" ORANGEBEARD_PS_BASE_URL="$releases" ORANGEBEARD_PS_VERSION=1.2.3 "$bash" "$here/install.sh" "$backslash-no-unzip")" || fail "no unzip"
[ "$("$bin")" = "hello from the cli" ] || fail "binary installed without unzip does not run"

# a tampered archive is refused
echo tampered >> "$release/$archive"
if ORANGEBEARD_PS_BASE_URL="$releases" ORANGEBEARD_PS_VERSION=1.2.3 bash "$here/install.sh" "$work/out3" 2>"$work/err"; then fail "tampered archive was accepted"; fi
grep -q "checksum mismatch" "$work/err" || fail "no checksum message"
if ORANGEBEARD_PS_BASE_URL="$releases" ORANGEBEARD_PS_VERSION=1.2.3 bash "$here/install.sh" "$backslash" 2>"$work/err"; then fail "tampered archive was accepted in a directory with a backslash"; fi
grep -q "checksum mismatch" "$work/err" || fail "no checksum message for a directory with a backslash"

# an unknown version fails
if ORANGEBEARD_PS_BASE_URL="$releases" ORANGEBEARD_PS_VERSION=9.9.9 bash "$here/install.sh" "$work/out4" 2>/dev/null; then fail "unknown version was accepted"; fi

echo "install.sh ok"
