#!/bin/sh
# Installs ck, the cloudkit command, from a GitHub release.
#
#   curl -fsSL https://mohamed-rekiba.github.io/cloudkit-cli/install.sh | sh
#
# Settings, all optional:
#   CK_VERSION      the version to install, such as 1.2.0. Default: the latest release.
#   CK_INSTALL_DIR  the folder for ck. Default: ~/.local/bin.
#   CK_NO_MODIFY_RC set to 1, or pass --no-modify-rc, to skip the question that
#                   loads ck in your shell. With curl: sh -s -- --no-modify-rc
#
# At the end, the script asks "Load ck in your shell? [Y/n]". It reads the
# answer from /dev/tty, so the question works with `curl | sh`. With no
# terminal, it skips the question and prints the command to run.
#
# The script checks the archive against checksums.txt of the release
# before it installs anything. It runs in sh, because `curl | sh` gives no
# other shell for sure.
set -eu

REPO="mohamed-rekiba/cloudkit-cli"
# CK_BASE_URL points the tests at a folder of fake releases.
BASE_URL="${CK_BASE_URL:-https://github.com/$REPO/releases}"
# CK_TTY points the tests at a file with the answer. A user has no need for it.
TTY="${CK_TTY:-/dev/tty}"
INSTALL_DIR="${CK_INSTALL_DIR:-$HOME/.local/bin}"

say() { printf '%s\n' "$*" >&2; }
fail() {
    say "error: $*"
    exit 1
}

need() {
    command -v "$1" >/dev/null 2>&1 || fail "$1 is not installed. Install it, then run this script again."
}

# detect_os names the OS as the archive names it. Windows has its own script.
detect_os() {
    case "$(uname -s)" in
    Linux) echo linux ;;
    Darwin) echo darwin ;;
    *) fail "cloudkit has no build for $(uname -s). It runs on Linux and macOS." ;;
    esac
}

# detect_arch names the CPU as the archive names it.
detect_arch() {
    case "$(uname -m)" in
    x86_64 | amd64) echo amd64 ;;
    arm64 | aarch64) echo arm64 ;;
    *) fail "cloudkit has no build for $(uname -m). It runs on amd64 and arm64." ;;
    esac
}

# latest_version reads the tag from the redirect of releases/latest, so it
# needs no GitHub API call and no token.
latest_version() {
    url="$(curl -fsSL -o /dev/null -w '%{url_effective}' "$BASE_URL/latest")" ||
        fail "could not reach $BASE_URL/latest"
    tag="${url##*/}"
    case "$tag" in
    v[0-9]*) echo "${tag#v}" ;;
    *) fail "found no release at $BASE_URL. Set CK_VERSION to choose one." ;;
    esac
}

# sha256 prints the hash of a file. Linux has sha256sum. macOS has only shasum.
sha256() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1" | cut -d ' ' -f 1
    elif command -v shasum >/dev/null 2>&1; then
        shasum -a 256 "$1" | cut -d ' ' -f 1
    else
        fail "found no sha256sum or shasum to check the download"
    fi
}

# offer_shell asks to run ck shell install. It never fails the install.
offer_shell() {
    ck="$1"
    hint="Load ck in your shell later with: ck shell install"
    if [ "$no_modify_rc" = 1 ]; then
        say "$hint"
        return 0
    fi
    # The group hides the error of a shell that cannot open the terminal.
    answer=""
    printf 'Load ck in your shell? [Y/n] ' >&2
    if ! { read -r answer <"$TTY"; } 2>/dev/null; then
        say ""
        say "There is no terminal to ask. $hint"
        return 0
    fi
    case "$answer" in
    "" | [Yy] | [Yy][Ee][Ss])
        "$ck" shell install --yes || say "ck shell install failed. $hint"
        ;;
    *) say "$hint" ;;
    esac
}

main() {
    no_modify_rc="${CK_NO_MODIFY_RC:-}"
    for arg in "$@"; do
        case "$arg" in
        --no-modify-rc) no_modify_rc=1 ;;
        *) fail "unknown option $arg. The only option is --no-modify-rc." ;;
        esac
    done
    need curl
    need tar
    os="$(detect_os)"
    arch="$(detect_arch)"
    version="${CK_VERSION:-}"
    version="${version#v}"
    if [ -z "$version" ]; then
        version="$(latest_version)"
    fi

    archive="cloudkit_${version}_${os}_${arch}.tar.gz"
    url="$BASE_URL/download/v$version"
    tmp="$(mktemp -d)"
    trap 'rm -rf "$tmp"' EXIT INT TERM

    say "Downloading cloudkit $version for $os/$arch..."
    curl -fsSL -o "$tmp/$archive" "$url/$archive" || fail "could not download $url/$archive"
    curl -fsSL -o "$tmp/checksums.txt" "$url/checksums.txt" || fail "could not download $url/checksums.txt"

    want="$(awk -v f="$archive" '$2 == f { print $1 }' "$tmp/checksums.txt")"
    [ -n "$want" ] || fail "checksums.txt has no line for $archive"
    got="$(sha256 "$tmp/$archive")"
    [ "$got" = "$want" ] || fail "the checksum of $archive does not match checksums.txt. Nothing is installed."

    tar -xzf "$tmp/$archive" -C "$tmp" ck || fail "$archive holds no ck binary"
    mkdir -p "$INSTALL_DIR"
    # Copy to a hidden file in the same folder, then rename. A rename is one
    # step on one file system, so a running ck is never half written.
    cp "$tmp/ck" "$INSTALL_DIR/.ck.new"
    chmod 755 "$INSTALL_DIR/.ck.new"
    mv -f "$INSTALL_DIR/.ck.new" "$INSTALL_DIR/ck"
    say "Installed ck $version in $INSTALL_DIR/ck"

    case ":$PATH:" in
    *":$INSTALL_DIR:"*) ;;
    *) say "Add $INSTALL_DIR to your PATH, for example in ~/.zshrc or ~/.bashrc: export PATH=\"$INSTALL_DIR:\$PATH\"" ;;
    esac
    offer_shell "$INSTALL_DIR/ck"
    say "Check the tools that ck needs with: ck doctor"
}

main "$@"
