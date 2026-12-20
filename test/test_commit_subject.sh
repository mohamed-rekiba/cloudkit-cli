#!/usr/bin/env bash
# Tests for scripts/check-commit-subject.sh.
# Run from the repo root: bash test/test_commit_subject.sh
set -uo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
CHECK="$REPO_ROOT/scripts/check-commit-subject.sh"

PASS=0
FAIL=0

expect() {
    local want="$1" subject="$2" got=0
    bash "$CHECK" "$subject" >/dev/null 2>&1 || got=$?
    if { [ "$want" = ok ] && [ "$got" -eq 0 ]; } || { [ "$want" = bad ] && [ "$got" -ne 0 ]; }; then
        echo "  PASS: $want: $subject"
        PASS=$((PASS + 1))
    else
        echo "  FAIL: want $want, got exit $got: $subject" >&2
        FAIL=$((FAIL + 1))
    fi
}

echo "=== commit subject check ==="
expect ok  "feat: add sync"
expect ok  "fix(ec2): stop the loop after 5 tries"
expect ok  "feat(aws)!: rename the command tree"
expect ok  "ci: run make ci in one hardened job"
expect ok  "chore(main): release 1.0.0"
expect ok  'revert: feat(ec2): add sync'
expect bad "add sync"
expect bad "Feat: add sync"
expect bad "feat:add sync"
expect bad "feat: "
expect bad "feature: add sync"
expect bad "feat(EC2): add sync"
expect bad ""

# A commit message file: only the first line counts, and git comments are skipped.
msg="$(mktemp)"
printf '# a comment\nfix(ec2): keep the lock\n\nThe body is free text.\n' >"$msg"
if bash "$CHECK" --file "$msg" >/dev/null 2>&1; then
    echo "  PASS: a message file with a comment line"; PASS=$((PASS + 1))
else
    echo "  FAIL: a message file with a comment line" >&2; FAIL=$((FAIL + 1))
fi
printf 'WIP\n' >"$msg"
if ! bash "$CHECK" --file "$msg" >/dev/null 2>&1; then
    echo "  PASS: a bad message file fails"; PASS=$((PASS + 1))
else
    echo "  FAIL: a bad message file fails" >&2; FAIL=$((FAIL + 1))
fi
rm -f "$msg"

# The message of a bad subject names the part in parentheses "area".
msgtext="$(bash "$CHECK" "add sync" 2>&1 >/dev/null || true)"
if [[ "$msgtext" == *"<type>(<area>): <subject>"* && "$msgtext" == *"The area is optional"* && "$msgtext" != *scope* ]]; then
    echo "  PASS: the error message says area"; PASS=$((PASS + 1))
else
    echo "  FAIL: the error message does not say area: $msgtext" >&2; FAIL=$((FAIL + 1))
fi

echo "  Tests: $((PASS + FAIL))  PASS: $PASS  FAIL: $FAIL"
[ "$FAIL" -eq 0 ]
