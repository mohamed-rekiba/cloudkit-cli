#!/usr/bin/env bash
# Checks that a commit subject or a pull request title follows Conventional
# Commits. release-please reads these subjects to set the version, so a bad
# one is lost from the changelog.
#
# Usage:
#   check-commit-subject.sh "<subject>"
#   check-commit-subject.sh --file <commit-message-file>   (the commit-msg hook)
set -euo pipefail

if [ "${1:-}" = "--file" ]; then
    subject="$(grep -v '^#' "${2:?a message file is required}" | head -n 1)"
else
    subject="${1-}"
fi

# The area in parentheses is optional here, and it holds lower case letters,
# digits, and . _ / -. A ! before the colon marks a breaking change.
types='feat|fix|docs|style|refactor|perf|test|build|ci|chore|revert'
pattern="^($types)(\([a-z0-9._/-]+\))?!?: [^ ].*"

if [[ "$subject" =~ $pattern ]]; then
    exit 0
fi

{
    echo "Not a Conventional Commits subject: '$subject'"
    echo "Use: <type>(<area>): <subject>, for example 'fix(ec2): keep the lock'."
    echo "Types: ${types//|/, }. The area is optional and lower case."
} >&2
exit 1
