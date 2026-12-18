#!/usr/bin/env bash
set -euo pipefail

# Smoke test for the release installation and SHA-256 verification commands
# documented in docs/installation.md. Runs offline with synthetic archives.

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
DOC_FILE="$ROOT_DIR/docs/installation.md"
WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/dbraft-install-test.XXXXXX")"
trap 'rm -rf "$WORK_DIR"' EXIT

# Extract the exact shell snippet from the "Install a release archive" section.
SNIPPET="$WORK_DIR/install-snippet.sh"
awk '
  { sub(/\r$/, "") }
  /^## Install a release archive/ { in_section=1; next }
  in_section && /^```sh$/ { in_code=1; next }
  in_code && /^```$/ { exit }
  in_code { print }
' "$DOC_FILE" > "$SNIPPET"

test -s "$SNIPPET"
sh -n "$SNIPPET"

VERSION="$(sed -n 's/^[[:space:]]*version=\([^[:space:]]*\).*/\1/p' "$SNIPPET" | head -n 1)"
test -n "$VERSION"

RELEASE_DIR="$WORK_DIR/release"
STUB_BIN="$WORK_DIR/stub-bin"
mkdir -p "$RELEASE_DIR" "$STUB_BIN"

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
}

make_fixture_archive() {
  local os="$1"
  local arch="$2"
  local pkg="dbraft-${VERSION}-${os}-${arch}"
  local stage="$WORK_DIR/stage-${os}-${arch}"
  mkdir -p "$stage/$pkg"
  cat > "$stage/$pkg/dbraft" <<EOF
#!/usr/bin/env sh
printf 'dbraft %s (%s/%s)\n' "$VERSION" "$os" "$arch"
EOF
  chmod 755 "$stage/$pkg/dbraft"
  tar -czf "$RELEASE_DIR/${pkg}.tar.gz" -C "$stage" "$pkg"
}

make_fixture_archive linux amd64
make_fixture_archive linux arm64
make_fixture_archive darwin arm64

write_checksums() {
  local target="$1"
  shift
  : > "$target"
  for archive in "$@"; do
    printf '%s  %s\n' "$(sha256_file "$RELEASE_DIR/$archive")" "$archive" >> "$target"
  done
}

write_checksums "$RELEASE_DIR/SHA256SUMS.txt" \
  "dbraft-${VERSION}-linux-amd64.tar.gz" \
  "dbraft-${VERSION}-linux-arm64.tar.gz" \
  "dbraft-${VERSION}-darwin-arm64.tar.gz"

# Offline curl stub serving files from $FAKE_RELEASE_DIR.
cat > "$STUB_BIN/curl" <<'EOF'
#!/usr/bin/env sh
set -eu
out=""
url=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift 2 ;;
    -*) shift ;;
    *) url="$1"; shift ;;
  esac
done
file="${url##*/}"
cp "$FAKE_RELEASE_DIR/$file" "$out"
EOF
chmod 755 "$STUB_BIN/curl"

# Controlled uname stub to test AMD64, ARM64, Darwin, and unsupported mappings.
cat > "$STUB_BIN/uname" <<'EOF'
#!/usr/bin/env sh
case "${1:-}" in
  -s) printf '%s\n' "$FAKE_UNAME_S" ;;
  -m) printf '%s\n' "$FAKE_UNAME_M" ;;
  *) /usr/bin/uname "$@" ;;
esac
EOF
chmod 755 "$STUB_BIN/uname"

run_install() {
  local os="$1"
  local arch="$2"
  local dest="$3"
  local rel="${4:-$RELEASE_DIR}"
  PATH="$STUB_BIN:$PATH" \
    FAKE_UNAME_S="$os" \
    FAKE_UNAME_M="$arch" \
    FAKE_RELEASE_DIR="$rel" \
    DBRAFT_INSTALL_DIR="$dest" \
    sh "$SNIPPET"
}

# 1. Valid Linux AMD64 install succeeds and prints expected version.
DEST_AMD64="$WORK_DIR/dest-amd64"
OUT_AMD64="$(run_install Linux x86_64 "$DEST_AMD64")"
test -x "$DEST_AMD64/dbraft"
printf '%s\n' "$OUT_AMD64" | grep -Fq "dbraft ${VERSION} (linux/amd64)"

# 2. Valid Linux ARM64 (aarch64 -> arm64) install succeeds.
DEST_ARM64="$WORK_DIR/dest-arm64"
OUT_ARM64="$(run_install Linux aarch64 "$DEST_ARM64")"
test -x "$DEST_ARM64/dbraft"
printf '%s\n' "$OUT_ARM64" | grep -Fq "dbraft ${VERSION} (linux/arm64)"

# 3. Valid macOS ARM64 mapping succeeds.
DEST_DARWIN="$WORK_DIR/dest-darwin"
OUT_DARWIN="$(run_install Darwin arm64 "$DEST_DARWIN")"
test -x "$DEST_DARWIN/dbraft"
printf '%s\n' "$OUT_DARWIN" | grep -Fq "dbraft ${VERSION} (darwin/arm64)"

# 4. Tampered archive must fail BEFORE installing a binary.
TAMPER_DIR="$WORK_DIR/release-tampered"
cp -R "$RELEASE_DIR" "$TAMPER_DIR"
printf '\0' >> "$TAMPER_DIR/dbraft-${VERSION}-linux-amd64.tar.gz"
DEST_TAMPER="$WORK_DIR/dest-tamper"
if run_install Linux x86_64 "$DEST_TAMPER" "$TAMPER_DIR" >/dev/null 2>&1; then
  echo "FAIL: tampered archive unexpectedly succeeded" >&2
  exit 1
fi
test ! -e "$DEST_TAMPER/dbraft"

# 5. Missing checksum entry must fail BEFORE installing a binary.
MISSING_DIR="$WORK_DIR/release-missing"
cp -R "$RELEASE_DIR" "$MISSING_DIR"
write_checksums "$MISSING_DIR/SHA256SUMS.txt" "dbraft-${VERSION}-linux-arm64.tar.gz"
DEST_MISSING="$WORK_DIR/dest-missing"
if run_install Linux x86_64 "$DEST_MISSING" "$MISSING_DIR" >/dev/null 2>&1; then
  echo "FAIL: missing checksum entry unexpectedly succeeded" >&2
  exit 1
fi
test ! -e "$DEST_MISSING/dbraft"

# 6. Unsupported architecture must fail closed before downloading.
DEST_UNSUP="$WORK_DIR/dest-unsupported"
if run_install Linux i386 "$DEST_UNSUP" "$RELEASE_DIR" >/dev/null 2>&1; then
  echo "FAIL: unsupported arch unexpectedly succeeded" >&2
  exit 1
fi
test ! -e "$DEST_UNSUP/dbraft"

echo "PASS: install-checksum smoke test passed (amd64, arm64, darwin, tampered, missing checksum, unsupported arch)"
