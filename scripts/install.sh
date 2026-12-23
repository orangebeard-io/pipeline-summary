#!/usr/bin/env bash
# Downloads the orangebeard-pipeline-summary release for this machine, verifies its checksum and prints the path of the
# binary. The CI wrappers (GitHub Action, GitLab component, Azure DevOps task) carry a copy of this script.
#
#   install.sh <directory>
#
# ORANGEBEARD_PS_VERSION   a version such as 1.2.3 (default: the latest release)
# ORANGEBEARD_PS_BASE_URL  where the releases are (default: the GitHub releases); for tests
set -euo pipefail

dir="${1:?usage: install.sh <directory>}"
base="${ORANGEBEARD_PS_BASE_URL:-https://github.com/orangebeard-io/pipeline-summary/releases}"
version="${ORANGEBEARD_PS_VERSION:-latest}"

case "$(uname -s)" in
  Linux*) os=linux ;;
  Darwin*) os=darwin ;;
  MINGW*|MSYS*|CYGWIN*|Windows*) os=windows ;;
  *) echo "unsupported operating system: $(uname -s)" >&2; exit 1 ;;
esac
case "$(uname -m)" in
  x86_64|amd64) arch=amd64 ;;
  arm64|aarch64) arch=arm64 ;;
  *) echo "unsupported architecture: $(uname -m)" >&2; exit 1 ;;
esac

if [ "$version" = "latest" ]; then
  # the latest release page redirects to its tag
  tag="$(curl -fsSL -o /dev/null -w '%{url_effective}' "$base/latest")"
  version="${tag##*/}"
fi
version="${version#v}"

ext=tar.gz
[ "$os" = windows ] && ext=zip
archive="orangebeard-pipeline-summary_${version}_${os}_${arch}.${ext}"

mkdir -p "$dir"
curl -fsSL -o "$dir/$archive" "$base/download/v${version}/$archive"
curl -fsSL -o "$dir/checksums.txt" "$base/download/v${version}/checksums.txt"

expected="$(grep " $archive\$" "$dir/checksums.txt" | cut -d' ' -f1)"
if [ -z "$expected" ]; then echo "no checksum for $archive" >&2; exit 1; fi
# from stdin: given a file name with a backslash, as on Windows, sha256sum puts a backslash before the hash
if command -v sha256sum >/dev/null 2>&1; then
  actual="$(sha256sum < "$dir/$archive" | cut -d' ' -f1)"
else
  actual="$(shasum -a 256 < "$dir/$archive" | cut -d' ' -f1)"
fi
if [ "$expected" != "$actual" ]; then echo "checksum mismatch for $archive" >&2; exit 1; fi

if [ "$ext" != zip ]; then
  tar -xzf "$dir/$archive" -C "$dir"
elif command -v unzip >/dev/null 2>&1; then
  unzip -oq "$dir/$archive" -d "$dir"
else
  # the Windows runners of GitHub have no unzip; the tar of Windows itself reads zip files, the one of Git does not
  "$SYSTEMROOT/System32/tar.exe" -xf "$(cygpath -w "$dir/$archive")" -C "$(cygpath -w "$dir")"
fi
bin="$dir/orangebeard-pipeline-summary"
[ "$os" = windows ] && bin="$bin.exe"
chmod +x "$bin" 2>/dev/null || true
echo "$bin"
