#!/usr/bin/env bash
# Tests for the ec2 service helpers.
# Run from repo root: bash test/test_ec2.sh
#
# ssh, aws, rsync, pgrep, and sleep are replaced with shell functions, so no AWS
# credentials, SSH config, network access, or waiting are required.

# shellcheck disable=SC2016  # scripts passed to `bash -c` expand variables in the child shell

_test_sh_dir="$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" && pwd)"
REPO_ROOT="$(cd "$_test_sh_dir/.." && pwd)"

set -euo pipefail

# ---------------------------------------------------------------------------
# Test harness
# ---------------------------------------------------------------------------

PASS=0
FAIL=0

pass() { echo "  PASS: $*"; PASS=$((PASS + 1)); }
fail() { echo "  FAIL: $*" >&2; FAIL=$((FAIL + 1)); }

assert_eq() {
    local desc="$1" expected="$2" actual="$3"
    if [ "$expected" = "$actual" ]; then
        pass "$desc"
    else
        fail "$desc — expected='$expected' actual='$actual'"
    fi
}

assert_output_contains() {
    local desc="$1" substring="$2" output="$3"
    if echo "$output" | grep -qF -- "$substring"; then
        pass "$desc"
    else
        fail "$desc — output did not contain '$substring'. Got: $output"
    fi
}

assert_output_not_contains() {
    local desc="$1" substring="$2" output="$3"
    if echo "$output" | grep -qF -- "$substring"; then
        fail "$desc — output should NOT contain '$substring'. Got: $output"
    else
        pass "$desc"
    fi
}

summary() {
    echo ""
    echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
    echo "  Tests: $((PASS + FAIL))  PASS: $PASS  FAIL: $FAIL"
    echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
    if [ "$FAIL" -gt 0 ]; then
        exit 1
    fi
}

# ---------------------------------------------------------------------------
# Mocks and fixtures
# ---------------------------------------------------------------------------

MOCK_DIR=$(mktemp -d)
trap 'rm -rf "$MOCK_DIR"' EXIT
export MOCK_DIR
export MAIN_SH="$REPO_ROOT/main.sh"
export MOCKS="$MOCK_DIR/mocks.sh"

# The mocks read these variables:
#   MOCK_SSH_G       file printed by `ssh -G`
#   MOCK_STS         ok | fail | fail-until-login
#   MOCK_PUBLIC_IP   public IP returned by describe-instances ("None" if absent)
#   MOCK_PRIVATE_IP  private IP returned by describe-instances
#   MOCK_SSH_EXITS   exit codes of the tunnel ssh, one for each try (default: 0)
#   MOCK_KILLED      pid that the stale-session cleanup prints (default: none)
#   MOCK_PGREP       pids that pgrep prints (default: none)
#   MOCK_RSYNC_EXITS exit codes of rsync, one for each try (default: 0)
cat > "$MOCKS" << 'EOF'
ssh() {
    if [ "$1" = "-G" ]; then
        echo "$2" >> "$MOCK_DIR/ssh_hosts"
        cat "$MOCK_SSH_G"
        return 0
    fi
    if [ "$1" = "-N" ]; then
        local tries code
        tries=$(( $(cat "$MOCK_DIR/ssh_tries" 2>/dev/null || echo 0) + 1 ))
        echo "$tries" > "$MOCK_DIR/ssh_tries"
        code=$(echo "${MOCK_SSH_EXITS:-0}" | cut -d' ' -f"$tries")
        echo "SSH_TUNNEL try=$tries args=[$*] profile=${AWS_PROFILE:-} region=${AWS_REGION:-}"
        return "${code:-0}"
    fi
    if [ "$1" = "-o" ] && [ "$2" = "ClearAllForwardings=yes" ]; then
        echo "CLEANUP" >> "$MOCK_DIR/cleanups"
        [ -n "${MOCK_KILLED:-}" ] && echo "$MOCK_KILLED"
        return 0
    fi
    echo "unexpected ssh call: $*" >&2
    return 99
}

rsync() {
    local tries code
    tries=$(( $(cat "$MOCK_DIR/rsync_tries" 2>/dev/null || echo 0) + 1 ))
    echo "$tries" > "$MOCK_DIR/rsync_tries"
    code=$(echo "${MOCK_RSYNC_EXITS:-0}" | cut -d' ' -f"$tries")
    echo "RSYNC try=$tries args=[$*] profile=${AWS_PROFILE:-}"
    return "${code:-0}"
}

pgrep() { [ -n "${MOCK_PGREP:-}" ] && echo "$MOCK_PGREP"; return 0; }

sleep() { echo "SLEEP $1"; }

# The tunnel does not use autossh. This mock stops a test from starting a real one.
autossh() { echo "UNEXPECTED_AUTOSSH $*"; }

aws() {
    case "$*" in
        "sts get-caller-identity"*)
            case "${MOCK_STS:-ok}" in
                ok) return 0 ;;
                fail) echo "mock sts error" >&2; return 1 ;;
                fail-until-login)
                    [ -f "$MOCK_DIR/logged_in" ] && return 0
                    echo "token expired" >&2
                    return 1
                    ;;
            esac
            ;;
        "sso login"*)
            echo "SSO_LOGIN $*"
            touch "$MOCK_DIR/logged_in"
            ;;
        "ec2 describe-instances"*)
            printf '%s\t%s\n' "${MOCK_PUBLIC_IP:-54.1.2.3}" "${MOCK_PRIVATE_IP:-10.0.0.5}"
            ;;
        *)
            echo "unexpected aws call: $*" >&2
            return 99
            ;;
    esac
}
EOF

# ssh -G output, in the bracketed format OpenSSH prints for forwards
cat > "$MOCK_DIR/tunnel.conf" << 'EOF'
hostname i-0123456789abcdef0
user ec2-user
remoteforward [0.0.0.0]:8080 [localhost]:8080
proxycommand sh -c "aws ssm start-session --target %h --document-name AWS-StartSSHSession --parameters 'portNumber=%p' --region us-east-1 --profile my-profile"
EOF

cat > "$MOCK_DIR/loopback.conf" << 'EOF'
hostname i-0123456789abcdef0
remoteforward 9090 [localhost]:3000
proxycommand sh -c "aws ssm start-session --target %h --region us-east-1 --profile my-profile"
EOF

cat > "$MOCK_DIR/no-forward.conf" << 'EOF'
hostname i-0123456789abcdef0
proxycommand sh -c "aws ssm start-session --target %h --region us-east-1 --profile my-profile"
EOF

# ssh -G echoes the alias as hostname when ~/.ssh/config has no entry
cat > "$MOCK_DIR/unknown.conf" << 'EOF'
hostname not-configured
EOF

# HOME with an SSO profile, for _detect_credential_type
mkdir -p "$MOCK_DIR/sso-home/.aws"
cat > "$MOCK_DIR/sso-home/.aws/config" << 'EOF'
[profile my-profile]
sso_session = my-session
sso_account_id = 111111111111
region = us-east-1
EOF

# HOME with a static-key profile
mkdir -p "$MOCK_DIR/keys-home/.aws"
cat > "$MOCK_DIR/keys-home/.aws/config" << 'EOF'
[profile my-profile]
aws_access_key_id = AKIAIOSFODNN7EXAMPLE
region = us-east-1
EOF

# The lock file of the tunnel goes under TMPDIR, so the tests keep it in MOCK_DIR.
export TMPDIR="$MOCK_DIR"

TUNNEL='source "$MAIN_SH" 2>/dev/null; source "$MOCKS"; ec2 tunnel "$@"'

# run_tunnel SCRIPT [ARGS...]
# Runs SCRIPT in a fresh bash and sets OUT (stdout + stderr, with ANSI
# colour codes removed so assertions can match across colour changes) and RC.
run_tunnel() {
    rm -f "$MOCK_DIR/logged_in" "$MOCK_DIR/ssh_hosts" "$MOCK_DIR/ssh_tries" "$MOCK_DIR/cleanups" "$MOCK_DIR/rsync_tries"
    rm -f "$MOCK_DIR"/cloudkit-ec2-*.pid
    RC=0
    OUT=$(bash -c "$1" _ "${@:2}" 2>&1) || RC=$?
    OUT=$(printf '%s' "$OUT" | sed $'s/\033\\[[0-9;]*m//g')
}

# ---------------------------------------------------------------------------
# Happy path
# ---------------------------------------------------------------------------

echo ""
echo "=== ec2 tunnel: happy path ==="

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel "$TUNNEL"

assert_eq "ec2 tunnel returns 0 when ssh exits cleanly" "0" "$RC"
assert_output_not_contains "does not run autossh" "UNEXPECTED_AUTOSSH" "$OUT"
assert_output_contains "banner shows the instance ID from HostName" \
    "i-0123456789abcdef0" "$OUT"
assert_output_contains "banner shows the profile from ProxyCommand" \
    "profile: my-profile" "$OUT"
assert_output_contains "banner shows public IP and remote port" \
    "54.1.2.3:8080" "$OUT"
assert_output_contains "banner shows the local target without brackets" \
    "-> localhost:8080" "$OUT"
assert_output_not_contains "no loopback note when the forward binds to 0.0.0.0" \
    "loopback" "$OUT"
assert_output_contains "ssh runs with -N, keep-alives, and the default host" \
    "SSH_TUNNEL try=1 args=[-N -o ServerAliveInterval=10 -o ServerAliveCountMax=3 -o ExitOnForwardFailure=yes ec2-tunnel]" "$OUT"
assert_output_contains "AWS_PROFILE comes from the ProxyCommand --profile" \
    "profile=my-profile" "$OUT"
assert_output_contains "AWS_REGION comes from the ProxyCommand --region" \
    "region=us-east-1" "$OUT"
assert_eq "ssh -G reads the default host ec2-tunnel" \
    "ec2-tunnel" "$(cat "$MOCK_DIR/ssh_hosts")"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel "$TUNNEL" my-other-tunnel
assert_output_contains "a host argument overrides the default host" \
    "ExitOnForwardFailure=yes my-other-tunnel]" "$OUT"

# ---------------------------------------------------------------------------
# IP lookup and forward parsing
# ---------------------------------------------------------------------------

echo ""
echo "=== ec2 tunnel: IP lookup and forward parsing ==="

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" MOCK_PUBLIC_IP=None run_tunnel "$TUNNEL"
assert_output_contains "falls back to the private IP when there is no public IP" \
    "10.0.0.5:8080 (private, reachable only inside the VPC)" "$OUT"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" MOCK_PUBLIC_IP=None MOCK_PRIVATE_IP=None run_tunnel "$TUNNEL"
assert_output_contains "shows <unknown> when the IP lookup returns nothing" \
    "<unknown>:8080 (IP lookup failed)" "$OUT"
assert_eq "an IP lookup failure does not stop the tunnel" "0" "$RC"

MOCK_SSH_G="$MOCK_DIR/loopback.conf" run_tunnel "$TUNNEL"
assert_output_contains "a port-only RemoteForward gives the remote port" \
    "54.1.2.3:9090" "$OUT"
assert_output_contains "a port-only RemoteForward gives the local target" \
    "-> localhost:3000" "$OUT"
assert_output_contains "a port-only RemoteForward prints the loopback note" \
    "loopback only" "$OUT"

# ---------------------------------------------------------------------------
# Config errors
# ---------------------------------------------------------------------------

echo ""
echo "=== ec2 tunnel: config errors ==="

MOCK_SSH_G="$MOCK_DIR/unknown.conf" run_tunnel "$TUNNEL" not-configured
assert_eq "returns 1 when the host is not in ~/.ssh/config" "1" "$RC"
assert_output_contains "explains that HostName is not an instance ID" \
    "is not an instance ID (got 'not-configured')" "$OUT"
assert_output_not_contains "does not start the tunnel for an unknown host" \
    "SSH_TUNNEL" "$OUT"

MOCK_SSH_G="$MOCK_DIR/no-forward.conf" run_tunnel "$TUNNEL"
assert_eq "returns 1 when there is no RemoteForward" "1" "$RC"
assert_output_contains "explains that RemoteForward is missing" \
    "No RemoteForward found for 'ec2-tunnel'" "$OUT"

# command -v finds shell functions, so remove the mock and empty PATH
MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel \
    'source "$MAIN_SH" 2>/dev/null; source "$MOCKS"; unset -f ssh; PATH=/nonexistent; ec2 tunnel'
assert_eq "returns 1 when ssh is not installed" "1" "$RC"
assert_output_contains "names ssh as the missing tool" \
    "ssh is required" "$OUT"

# /usr/bin and /bin hold the base tools and no autossh
MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel \
    'source "$MAIN_SH" 2>/dev/null; source "$MOCKS"; unset -f autossh; PATH=/usr/bin:/bin; ec2 tunnel'
assert_eq "autossh is not needed" "0" "$RC"

# ---------------------------------------------------------------------------
# Credentials
# ---------------------------------------------------------------------------

echo ""
echo "=== ec2 tunnel: credentials ==="

HOME="$MOCK_DIR/keys-home" MOCK_SSH_G="$MOCK_DIR/tunnel.conf" MOCK_STS=fail run_tunnel "$TUNNEL"
assert_eq "returns 1 when non-SSO credentials are invalid" "1" "$RC"
assert_output_contains "shows the AWS error for invalid non-SSO credentials" \
    "mock sts error" "$OUT"
assert_output_not_contains "does not run SSO login for a non-SSO profile" \
    "SSO_LOGIN" "$OUT"

HOME="$MOCK_DIR/sso-home" MOCK_SSH_G="$MOCK_DIR/tunnel.conf" MOCK_STS=fail-until-login run_tunnel "$TUNNEL"
assert_eq "returns 0 after a successful SSO login" "0" "$RC"
assert_output_contains "runs SSO login for the ProxyCommand profile" \
    "SSO_LOGIN sso login --profile my-profile" "$OUT"
assert_output_contains "starts the tunnel after SSO login" \
    "SSH_TUNNEL" "$OUT"

HOME="$MOCK_DIR/sso-home" MOCK_SSH_G="$MOCK_DIR/tunnel.conf" MOCK_STS=fail run_tunnel "$TUNNEL"
assert_eq "returns 1 when credentials are still invalid after SSO login" "1" "$RC"
assert_output_contains "reports the failed authentication" \
    "Failed to authenticate with profile: my-profile" "$OUT"
assert_output_not_contains "does not start the tunnel when authentication fails" \
    "SSH_TUNNEL" "$OUT"

# ---------------------------------------------------------------------------
# Reconnect
# ---------------------------------------------------------------------------

echo ""
echo "=== ec2 tunnel: reconnect ==="

# A dropped link leaves the old session on the instance, and it keeps the port
# bound. So each try closes it first, or the new forward fails for ever.
MOCK_SSH_G="$MOCK_DIR/tunnel.conf" MOCK_SSH_EXITS="255 255 255 255 255 0" run_tunnel "$TUNNEL"
assert_eq "returns 0 when a later try exits cleanly" "0" "$RC"
assert_output_contains "tries again after each failure" "SSH_TUNNEL try=6" "$OUT"
assert_eq "closes the old session on the instance before each try" \
    "6" "$(wc -l < "$MOCK_DIR/cleanups" | tr -d ' ')"
assert_output_contains "says that the tunnel dropped, with the ssh exit code" \
    "Tunnel dropped (ssh exit 255). Reconnecting in 5s" "$OUT"
assert_eq "waits 5s, then doubles the wait up to 30s" \
    "SLEEP 5,SLEEP 10,SLEEP 20,SLEEP 30,SLEEP 30" "$(echo "$OUT" | grep '^SLEEP' | paste -sd, -)"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" MOCK_SSH_EXITS="255 0" MOCK_KILLED=4242 run_tunnel "$TUNNEL"
assert_output_contains "names the old session that a try closed" \
    "Closed old tunnel session (pid 4242)" "$OUT"

# ---------------------------------------------------------------------------
# One tunnel for each host
# ---------------------------------------------------------------------------

echo ""
echo "=== ec2 tunnel: one tunnel for each host ==="

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel '
source "$MAIN_SH" 2>/dev/null; source "$MOCKS"
command sleep 30 & echo $! > "$TMPDIR/cloudkit-ec2-tunnel-ec2-tunnel.pid"
ec2 tunnel; rc=$?; kill %1 2>/dev/null; exit $rc'
assert_eq "returns 1 when a tunnel for the host is already running" "1" "$RC"
assert_output_contains "names the pid of the running tunnel" \
    "a tunnel for 'ec2-tunnel' is already running (pid" "$OUT"
assert_output_not_contains "does not start a second tunnel" "SSH_TUNNEL" "$OUT"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel '
source "$MAIN_SH" 2>/dev/null; source "$MOCKS"
echo 999999 > "$TMPDIR/cloudkit-ec2-tunnel-ec2-tunnel.pid"
ec2 tunnel'
assert_eq "starts when the lock file names a process that is gone" "0" "$RC"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" MOCK_PGREP=777 run_tunnel "$TUNNEL"
assert_eq "returns 1 when an old autossh tunnel is running" "1" "$RC"
assert_output_contains "names the pid of the old autossh tunnel" "(pid 777)" "$OUT"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel "$TUNNEL"
assert_eq "removes its lock file when it stops" "0" \
    "$(ls "$MOCK_DIR"/cloudkit-ec2-tunnel-*.pid 2>/dev/null | wc -l | tr -d ' ')"

# ---------------------------------------------------------------------------
# ec2 sync: push, pull, and usage
# ---------------------------------------------------------------------------

echo ""
echo "=== ec2 sync: push, pull, and usage ==="

SYNC='source "$MAIN_SH" 2>/dev/null; source "$MOCKS"; ec2 sync "$@"'
RSYNC_OPTS='-az --partial -e ssh -o ServerAliveInterval=10 -o ServerAliveCountMax=3'
mkdir -p "$MOCK_DIR/src" "$MOCK_DIR/dst"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel "$SYNC" "$MOCK_DIR/src/" ec2-tunnel:/data/
assert_eq "push returns 0 when rsync exits cleanly" "0" "$RC"
assert_output_contains "push runs rsync from the local path to the remote path" \
    "RSYNC try=1 args=[$RSYNC_OPTS $MOCK_DIR/src/ ec2-tunnel:/data/]" "$OUT"
assert_output_contains "sync uses the profile from the ProxyCommand" \
    "profile=my-profile" "$OUT"
assert_output_contains "banner shows the instance ID" "i-0123456789abcdef0" "$OUT"
assert_output_contains "banner shows the push direction" "push" "$OUT"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel "$SYNC" ec2-tunnel:/data/ "$MOCK_DIR/dst/"
assert_eq "pull returns 0 when rsync exits cleanly" "0" "$RC"
assert_output_contains "pull runs rsync from the remote path to the local path" \
    "RSYNC try=1 args=[$RSYNC_OPTS ec2-tunnel:/data/ $MOCK_DIR/dst/]" "$OUT"
assert_output_contains "banner shows the pull direction" "pull" "$OUT"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel "$SYNC"
assert_eq "returns 1 with no arguments" "1" "$RC"
assert_output_contains "prints the usage line with no arguments" "Usage: ec2 sync" "$OUT"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel "$SYNC" "$MOCK_DIR/src" "$MOCK_DIR/dst"
assert_eq "returns 1 when both paths are local" "1" "$RC"
assert_output_contains "explains that one path must be remote" "Exactly one of source and destination must be remote" "$OUT"
assert_output_not_contains "does not run rsync for two local paths" "RSYNC" "$OUT"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel "$SYNC" ec2-tunnel:/a ec2-tunnel:/b
assert_eq "returns 1 when both paths are remote" "1" "$RC"
assert_output_not_contains "does not run rsync for two remote paths" "RSYNC" "$OUT"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel "$SYNC" --bogus "$MOCK_DIR/src" ec2-tunnel:/data
assert_eq "returns 1 for an unknown option" "1" "$RC"
assert_output_contains "names the unknown option" "Unknown option: --bogus" "$OUT"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel "$SYNC" "$MOCK_DIR/missing" ec2-tunnel:/data
assert_eq "returns 1 when the local source does not exist" "1" "$RC"
assert_output_contains "names the missing local path" "does not exist" "$OUT"
assert_output_not_contains "does not run rsync for a missing source" "RSYNC" "$OUT"

MOCK_SSH_G="$MOCK_DIR/unknown.conf" run_tunnel "$SYNC" "$MOCK_DIR/src" not-configured:/data
assert_eq "returns 1 when the host is not in ~/.ssh/config" "1" "$RC"
assert_output_contains "explains that HostName is not an instance ID" \
    "is not an instance ID (got 'not-configured')" "$OUT"
assert_output_not_contains "does not run rsync for an unknown host" "RSYNC" "$OUT"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel \
    'source "$MAIN_SH" 2>/dev/null; source "$MOCKS"; unset -f rsync; PATH=/nonexistent; ec2 sync "$@"' \
    "$MOCK_DIR/src" ec2-tunnel:/data
assert_eq "returns 1 when rsync is not installed" "1" "$RC"
assert_output_contains "names rsync as the missing tool" "rsync is required" "$OUT"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" MOCK_STS=fail run_tunnel "$SYNC" "$MOCK_DIR/src" ec2-tunnel:/data
assert_eq "returns 1 when credentials are invalid" "1" "$RC"
assert_output_not_contains "does not run rsync when credentials are invalid" "RSYNC" "$OUT"

# ---------------------------------------------------------------------------
# ec2 sync: flags and reconnect
# ---------------------------------------------------------------------------

echo ""
echo "=== ec2 sync: flags and reconnect ==="

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel "$SYNC" --delete --dry-run \
    --exclude node_modules --exclude '*.log' "$MOCK_DIR/src/" ec2-tunnel:/data/
assert_output_contains "passes --exclude, --delete, and --dry-run to rsync" \
    "args=[$RSYNC_OPTS --exclude node_modules --exclude *.log --delete --dry-run $MOCK_DIR/src/ ec2-tunnel:/data/]" "$OUT"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel "$SYNC" "$MOCK_DIR/src/" ec2-tunnel:/data/
assert_output_not_contains "does not delete by default" "--delete" "$OUT"
assert_output_not_contains "does not dry-run by default" "--dry-run" "$OUT"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel "$SYNC" --exclude
assert_eq "returns 1 when --exclude has no pattern" "1" "$RC"

# rsync exits 255 or 12 when the ssh link drops, and 30 on a timeout
MOCK_SSH_G="$MOCK_DIR/tunnel.conf" MOCK_RSYNC_EXITS="255 12 30 0" \
    run_tunnel "$SYNC" "$MOCK_DIR/src/" ec2-tunnel:/data/
assert_eq "returns 0 when a later try succeeds" "0" "$RC"
assert_output_contains "tries again after a dropped link" "RSYNC try=4" "$OUT"
assert_output_contains "says that the sync dropped, with the rsync exit code" \
    "Sync dropped (rsync exit 255). Reconnecting in 5s" "$OUT"
assert_eq "waits 5s, then doubles the wait" \
    "SLEEP 5,SLEEP 10,SLEEP 20" "$(echo "$OUT" | grep '^SLEEP' | paste -sd, -)"

# Exit 23 is a partial transfer, for example a file that rsync cannot read.
# A new try cannot fix it, so the sync must stop and pass the code on.
MOCK_SSH_G="$MOCK_DIR/tunnel.conf" MOCK_RSYNC_EXITS="23 0" \
    run_tunnel "$SYNC" "$MOCK_DIR/src/" ec2-tunnel:/data/
assert_eq "passes on an exit code that a retry cannot fix" "23" "$RC"
assert_output_not_contains "does not retry after exit 23" "RSYNC try=2" "$OUT"

# A permanent failure, such as a wrong key or a stopped instance, also exits
# 255. The sync must give up instead of retrying for ever.
MOCK_SSH_G="$MOCK_DIR/tunnel.conf" MOCK_RSYNC_EXITS="255 255 255 255 255 255 0" \
    run_tunnel "$SYNC" "$MOCK_DIR/src/" ec2-tunnel:/data/
assert_eq "stops with the rsync exit code after 5 failed tries in a row" "255" "$RC"
assert_output_not_contains "does not make a 6th try" "RSYNC try=6" "$OUT"
assert_output_contains "tells the user that it gave up" "Giving up after 5 failed tries" "$OUT"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" MOCK_RSYNC_EXITS="255 255 0 255 255 0 99" \
    run_tunnel "$SYNC" --watch "$MOCK_DIR/src/" ec2-tunnel:/data/
assert_output_not_contains "a clean pass resets the count of failed tries" \
    "Giving up" "$OUT"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel "$SYNC" --exclude=node_modules "$MOCK_DIR/src/" ec2-tunnel:/data/
assert_output_contains "accepts --exclude=PATTERN" "--exclude node_modules" "$OUT"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel "$SYNC" --watch --dry-run "$MOCK_DIR/src/" ec2-tunnel:/data/
assert_eq "returns 1 for --watch with --dry-run" "1" "$RC"
assert_output_contains "explains why --watch and --dry-run do not mix" "--watch and --dry-run" "$OUT"
assert_output_not_contains "does not run rsync for --watch with --dry-run" "RSYNC" "$OUT"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel "$SYNC" "$MOCK_DIR/src/" ec2-tunnel:
assert_eq "accepts an empty remote path (the home folder)" "0" "$RC"
assert_output_contains "passes the empty remote path to rsync" "$MOCK_DIR/src/ ec2-tunnel:]" "$OUT"

# Exit 24 means a source file vanished during the transfer. That is normal for
# a folder that changes, and not an error.
MOCK_SSH_G="$MOCK_DIR/tunnel.conf" MOCK_RSYNC_EXITS="24" \
    run_tunnel "$SYNC" "$MOCK_DIR/src/" ec2-tunnel:/data/
assert_eq "treats exit 24 (a file vanished) as success" "0" "$RC"

# ---------------------------------------------------------------------------
# ec2 sync: watch and one sync for each path
# ---------------------------------------------------------------------------

echo ""
echo "=== ec2 sync: watch and one sync for each path ==="

# The mock ends the watch loop with exit 99, which no retry can fix.
MOCK_SSH_G="$MOCK_DIR/tunnel.conf" MOCK_RSYNC_EXITS="0 0 99" \
    run_tunnel "$SYNC" --watch "$MOCK_DIR/src/" ec2-tunnel:/data/
assert_output_contains "watch runs rsync again after a clean pass" "RSYNC try=3" "$OUT"
assert_eq "watch waits 5s between passes" "SLEEP 5,SLEEP 5" \
    "$(echo "$OUT" | grep '^SLEEP' | paste -sd, -)"
assert_eq "watch ends with the exit code that a retry cannot fix" "99" "$RC"
assert_output_contains "watch tells the user how to stop" "Press Ctrl+C" "$OUT"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" MOCK_RSYNC_EXITS="0 255 0 99" \
    run_tunnel "$SYNC" --watch "$MOCK_DIR/src/" ec2-tunnel:/data/
assert_eq "watch keeps going after a dropped link" "RSYNC try=4" \
    "$(echo "$OUT" | grep -o 'RSYNC try=4')"

# The lock key is the host plus a checksum of the remote path without trailing slashes.
CK_DATA=$(printf '%s' "/data" | cksum | cut -d' ' -f1)
export LOCK_DATA="$MOCK_DIR/cloudkit-ec2-sync-ec2-tunnel-$CK_DATA.pid"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel '
source "$MAIN_SH" 2>/dev/null; source "$MOCKS"
command sleep 30 & echo $! > "$LOCK_DATA"
ec2 sync "$@"; rc=$?; kill %1 2>/dev/null; exit $rc' "$MOCK_DIR/src/" ec2-tunnel:/data/
assert_eq "returns 1 when a sync for the same remote path is already running" "1" "$RC"
assert_output_contains "names the pid of the running sync" \
    "a sync for 'ec2-tunnel:/data/' is already running (pid" "$OUT"
assert_output_not_contains "does not start a second sync" "RSYNC" "$OUT"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel '
source "$MAIN_SH" 2>/dev/null; source "$MOCKS"
command sleep 30 & echo $! > "$LOCK_DATA"
ec2 sync "$@"; rc=$?; kill %1 2>/dev/null; exit $rc' "$MOCK_DIR/src/" ec2-tunnel:/other/
assert_eq "starts when a sync runs for a different remote path" "0" "$RC"

# The same remote path with and without a trailing slash is one lock, and two
# paths that differ in a character outside [A-Za-z0-9._-] are two locks.
MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel '
source "$MAIN_SH" 2>/dev/null; source "$MOCKS"
command sleep 30 & echo $! > "$LOCK_DATA"
ec2 sync "$@"; rc=$?; kill %1 2>/dev/null; exit $rc' "$MOCK_DIR/src/" ec2-tunnel:/data
assert_eq "a trailing slash on the remote path does not change the lock" "1" "$RC"

CK_AB=$(printf '%s' "/a_b" | cksum | cut -d' ' -f1)
export LOCK_AB="$MOCK_DIR/cloudkit-ec2-sync-ec2-tunnel-$CK_AB.pid"
MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel '
source "$MAIN_SH" 2>/dev/null; source "$MOCKS"
command sleep 30 & echo $! > "$LOCK_AB"
ec2 sync "$@"; rc=$?; kill %1 2>/dev/null; exit $rc' "$MOCK_DIR/src/" ec2-tunnel:/a/b
assert_eq "remote paths that differ only in an unsafe character use two locks" "0" "$RC"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel '
source "$MAIN_SH" 2>/dev/null; source "$MOCKS"
command sleep 30 & echo $! > "$LOCK_DATA"
ec2 sync "$@"; rc=$?; kill %1 2>/dev/null; exit $rc' ec2-tunnel:/data/ "$MOCK_DIR/dst/"
assert_eq "a pull of a path that a push holds is refused" "1" "$RC"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel '
source "$MAIN_SH" 2>/dev/null; source "$MOCKS"
echo 999999 > "$LOCK_DATA"
ec2 sync "$@"' "$MOCK_DIR/src/" ec2-tunnel:/data/
assert_eq "starts when the lock file names a process that is gone" "0" "$RC"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel "$SYNC" "$MOCK_DIR/src/" ec2-tunnel:/data/
assert_eq "removes its lock file when the sync ends" "0" \
    "$(ls "$MOCK_DIR"/cloudkit-ec2-sync-*.pid 2>/dev/null | wc -l | tr -d ' ')"

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" MOCK_RSYNC_EXITS="23" \
    run_tunnel "$SYNC" "$MOCK_DIR/src/" ec2-tunnel:/data/
assert_eq "removes its lock file when the sync fails" "0" \
    "$(ls "$MOCK_DIR"/cloudkit-ec2-sync-*.pid 2>/dev/null | wc -l | tr -d ' ')"

# ---------------------------------------------------------------------------
# Caller shell isolation
# ---------------------------------------------------------------------------

echo ""
echo "=== ec2 tunnel: caller shell isolation ==="

MOCK_SSH_G="$MOCK_DIR/tunnel.conf" run_tunnel '
source "$MAIN_SH" 2>/dev/null
source "$MOCKS"
export AWS_PROFILE=caller-profile
ec2 tunnel > /dev/null
echo "after_profile=$AWS_PROFILE"
echo "after_trap=[$(trap -p INT)]"
'
assert_output_contains "AWS_PROFILE in the caller shell is unchanged" \
    "after_profile=caller-profile" "$OUT"
assert_output_contains "no INT trap is left in the caller shell" \
    "after_trap=[]" "$OUT"

# ---------------------------------------------------------------------------
# Summary
# ---------------------------------------------------------------------------

summary
