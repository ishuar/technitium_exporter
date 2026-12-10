#!/bin/sh
# Claude Code Stop hook: Claude may not end a turn while the gate is red.
#
# Runs `make check` when a file that the gate reads has uncommitted changes.
# On a failure it exits with 2, which sends the output back to Claude and
# keeps the turn open. If the gate is still red after that second attempt,
# it lets the turn end and shows the failure to the user, so that a check
# Claude cannot fix does not loop for ever.
input=$(cat)

cd "${CLAUDE_PROJECT_DIR:-.}" || exit 0

changed=$(git status --porcelain -- \
	'*.go' go.mod go.sum '*/testdata/*' Makefile .golangci.yml scripts \
	README.md AGENTS.md 2>/dev/null)
if [ -z "$changed" ]; then
	exit 0
fi

if output=$(make check 2>&1); then
	exit 0
fi

printf '%s\n' "$output" | tail -n 40 >&2
case "$input" in
*'"stop_hook_active":true'* | *'"stop_hook_active": true'*)
	echo "make check still fails. Tell the user which check is red; do not say the change is done." >&2
	exit 1
	;;
esac
echo "make check failed (AGENTS.md: a change is done when the gate is green). Fix the code, not the check. If you cannot, say which check is red and why." >&2
exit 2
