#!/usr/bin/env bash
# Tests for scripts/install.sh. They use fake releases in a temp folder over
# file:// URLs, and a fake uname, so they need no network.
# Run from the repo root: bash test/test_install.sh
set -uo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
INSTALL="$REPO_ROOT/scripts/install.sh"

PASS=0
FAIL=0
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

pass() {
    echo "  PASS: $1"
    PASS=$((PASS + 1))
}
failed() {
    echo "  FAIL: $1" >&2
    FAIL=$((FAIL + 1))
}

sha() {
    if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | cut -d ' ' -f 1; else shasum -a 256 "$1" | cut -d ' ' -f 1; fi
}

# release VERSION OS ARCH writes a fake release with one archive.
release() {
    local version="$1" os="$2" arch="$3"
    local dir="$WORK/releases/download/v$version" stage="$WORK/stage-$version-$os-$arch"
    local archive="cloudkit_${version}_${os}_${arch}.tar.gz"
    mkdir -p "$dir" "$stage"
    # The stub prints its version, and logs its arguments to CK_TEST_LOG.
    cat >"$stage/ck" <<EOF
#!/bin/sh
if [ -n "\${CK_TEST_LOG:-}" ]; then echo "\$*" >>"\$CK_TEST_LOG"; fi
if [ "\$#" -eq 0 ]; then echo "ck $version"; fi
EOF
    chmod 755 "$stage/ck"
    printf 'MIT\n' >"$stage/LICENSE"
    tar -czf "$dir/$archive" -C "$stage" ck LICENSE
    printf '%s  %s\n' "$(sha "$dir/$archive")" "$archive" >>"$dir/checksums.txt"
}

# fake_uname OS ARCH puts a uname on PATH that prints them.
fake_uname() {
    mkdir -p "$WORK/bin"
    # shellcheck disable=SC2016 # $1 belongs to the stub, so it must not expand here
    printf '#!/bin/sh\ncase "$1" in -s) echo %s ;; -m) echo %s ;; esac\n' "$1" "$2" >"$WORK/bin/uname"
    chmod 755 "$WORK/bin/uname"
}

# run_install DIR [VAR=VALUE...] runs install.sh with the fakes, in sh.
run_install() {
    local dir="$1"
    shift
    env PATH="$WORK/bin:$PATH" HOME="$WORK/home" CK_BASE_URL="file://$WORK/releases" CK_INSTALL_DIR="$dir" CK_TTY="$WORK/no-tty" "$@" sh "$INSTALL" >"$WORK/out" 2>&1
}

# run_install_args DIR ARGS... is run_install with arguments for the script.
run_install_args() {
    local dir="$1"
    shift
    env PATH="$WORK/bin:$PATH" HOME="$WORK/home" CK_BASE_URL="file://$WORK/releases" CK_INSTALL_DIR="$dir" CK_TTY="$WORK/no-tty" CK_VERSION=1.2.0 sh "$INSTALL" "$@" >"$WORK/out" 2>&1
}

echo "=== install.sh ==="

release 1.2.0 linux amd64
release 1.2.0 darwin arm64
fake_uname Linux x86_64

if run_install "$WORK/a" CK_VERSION=1.2.0 && [ "$("$WORK/a/ck")" = "ck 1.2.0" ]; then
    pass "installs the archive for linux/amd64"
else
    failed "installs the archive for linux/amd64: $(cat "$WORK/out")"
fi

if [ ! -e "$WORK/a/LICENSE" ] && [ ! -e "$WORK/a/.ck.new" ]; then
    pass "installs only ck"
else
    failed "installs only ck: $(ls -A "$WORK/a")"
fi

if grep -q "Add $WORK/a to your PATH" "$WORK/out"; then
    pass "says to add the folder to PATH"
else
    failed "says to add the folder to PATH: $(cat "$WORK/out")"
fi

if run_install "$WORK/b" CK_VERSION=v1.2.0 && [ -x "$WORK/b/ck" ]; then
    pass "takes a version with a leading v"
else
    failed "takes a version with a leading v: $(cat "$WORK/out")"
fi

fake_uname Darwin arm64
if run_install "$WORK/c" CK_VERSION=1.2.0 && [ "$("$WORK/c/ck")" = "ck 1.2.0" ]; then
    pass "installs the archive for darwin/arm64"
else
    failed "installs the archive for darwin/arm64: $(cat "$WORK/out")"
fi

fake_uname Linux x86_64
if ! run_install "$WORK/d" CK_VERSION=9.9.9 && [ ! -e "$WORK/d/ck" ] && grep -q "could not download" "$WORK/out"; then
    pass "fails on a version with no release"
else
    failed "fails on a version with no release: $(cat "$WORK/out")"
fi

cp "$WORK/releases/download/v1.2.0/checksums.txt" "$WORK/sums"
sed 's/^[0-9a-f]\{4\}/0000/' "$WORK/sums" >"$WORK/releases/download/v1.2.0/checksums.txt"
if ! run_install "$WORK/e" CK_VERSION=1.2.0 && [ ! -e "$WORK/e/ck" ] && grep -q "does not match" "$WORK/out"; then
    pass "fails, and installs nothing, when the checksum does not match"
else
    failed "fails when the checksum does not match: $(cat "$WORK/out")"
fi
cp "$WORK/sums" "$WORK/releases/download/v1.2.0/checksums.txt"

fake_uname FreeBSD amd64
if ! run_install "$WORK/f" CK_VERSION=1.2.0 && grep -q "no build for FreeBSD" "$WORK/out"; then
    pass "fails on an OS with no build"
else
    failed "fails on an OS with no build: $(cat "$WORK/out")"
fi

fake_uname Linux riscv64
if ! run_install "$WORK/g" CK_VERSION=1.2.0 && grep -q "no build for riscv64" "$WORK/out"; then
    pass "fails on an arch with no build"
else
    failed "fails on an arch with no build: $(cat "$WORK/out")"
fi

# A file:// URL has no redirect, so releases/latest that is not a tag
# shows the error for a missing release.
fake_uname Linux x86_64
mkdir -p "$WORK/releases"
: >"$WORK/releases/latest"
if ! run_install "$WORK/h" && grep -q "found no release" "$WORK/out"; then
    pass "fails when it finds no latest release"
else
    failed "fails when it finds no latest release: $(cat "$WORK/out")"
fi

# The question about the shell. CK_TTY stands in for /dev/tty.
fake_uname Linux x86_64
printf 'y\n' >"$WORK/tty-yes"
printf 'n\n' >"$WORK/tty-no"
printf '\n' >"$WORK/tty-enter"
rm -f "$WORK/log"

if run_install "$WORK/i" CK_VERSION=1.2.0 CK_TTY="$WORK/tty-yes" CK_TEST_LOG="$WORK/log" && [ "$(cat "$WORK/log")" = "shell install --yes" ] && grep -q "Load ck in your shell? \[Y/n\]" "$WORK/out"; then
    pass "asks to load ck in the shell, and runs ck shell install --yes on yes"
else
    failed "asks and runs ck shell install --yes on yes: $(cat "$WORK/out") log: $(cat "$WORK/log" 2>/dev/null)"
fi

rm -f "$WORK/log"
if run_install "$WORK/j" CK_VERSION=1.2.0 CK_TTY="$WORK/tty-enter" CK_TEST_LOG="$WORK/log" && [ "$(cat "$WORK/log")" = "shell install --yes" ]; then
    pass "takes an empty answer as yes"
else
    failed "takes an empty answer as yes: $(cat "$WORK/out")"
fi

rm -f "$WORK/log"
if run_install "$WORK/k" CK_VERSION=1.2.0 CK_TTY="$WORK/tty-no" CK_TEST_LOG="$WORK/log" && [ ! -e "$WORK/log" ] && grep -q "ck shell install" "$WORK/out"; then
    pass "runs nothing on no, and prints the command"
else
    failed "runs nothing on no: $(cat "$WORK/out")"
fi

rm -f "$WORK/log"
if run_install "$WORK/l" CK_VERSION=1.2.0 CK_TEST_LOG="$WORK/log" && [ ! -e "$WORK/log" ] && grep -q "no terminal" "$WORK/out" && grep -q "ck shell install" "$WORK/out" && [ -x "$WORK/l/ck" ]; then
    pass "with no terminal, skips the question, prints the hint, and still installs"
else
    failed "with no terminal: $(cat "$WORK/out")"
fi

rm -f "$WORK/log"
if run_install "$WORK/m" CK_VERSION=1.2.0 CK_TTY="$WORK/tty-yes" CK_NO_MODIFY_RC=1 CK_TEST_LOG="$WORK/log" && [ ! -e "$WORK/log" ] && ! grep -q "Load ck in your shell?" "$WORK/out"; then
    pass "CK_NO_MODIFY_RC=1 skips the question"
else
    failed "CK_NO_MODIFY_RC=1 skips the question: $(cat "$WORK/out")"
fi

rm -f "$WORK/log"
if CK_TEST_LOG="$WORK/log" CK_TTY="$WORK/tty-yes" run_install_args "$WORK/n" --no-modify-rc && [ ! -e "$WORK/log" ] && ! grep -q "Load ck in your shell?" "$WORK/out"; then
    pass "--no-modify-rc skips the question"
else
    failed "--no-modify-rc skips the question: $(cat "$WORK/out")"
fi

if ! run_install_args "$WORK/o" --bogus && grep -q "unknown option --bogus" "$WORK/out"; then
    pass "fails on an unknown option"
else
    failed "fails on an unknown option: $(cat "$WORK/out")"
fi

echo "  Tests: $((PASS + FAIL))  PASS: $PASS  FAIL: $FAIL"
[ "$FAIL" -eq 0 ]
