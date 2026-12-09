#!/bin/sh
# Runs the guard tests of a manifest and fails if one of them is missing,
# skipped or failing. Without this check, a guard test that is deleted,
# renamed or skipped leaves the test run green.
#
# Usage: check-guards.sh <manifest>
# Manifest lines: <package> <test name>. Empty lines and # comments are ignored.
set -eu

manifest=${1:?usage: check-guards.sh <manifest>}
failed=0

entries=$(grep -Ev '^[[:space:]]*(#|$)' "$manifest" || true)
if [ -z "$entries" ]; then
	echo "guards: $manifest lists no tests" >&2
	exit 1
fi

for package in $(printf '%s\n' "$entries" | awk '{print $1}' | sort -u); do
	names=$(printf '%s\n' "$entries" | awk -v package="$package" '$1 == package {print $2}')
	pattern="^($(printf '%s\n' "$names" | paste -sd '|' -))\$"
	output=$(go test -count=1 -v -run "$pattern" "$package" 2>&1) || true
	for name in $names; do
		if printf '%s\n' "$output" | grep -q "^--- PASS: $name "; then
			continue
		fi
		failed=1
		if printf '%s\n' "$output" | grep -q "^--- SKIP: $name "; then
			echo "guards: $package $name is skipped" >&2
		elif printf '%s\n' "$output" | grep -q "^--- FAIL: $name "; then
			echo "guards: $package $name fails" >&2
		else
			echo "guards: $package $name is missing or did not run" >&2
		fi
	done
done

if [ "$failed" -ne 0 ]; then
	echo "guards: a guard test pins a hard rule of AGENTS.md. Restore it; do not edit $manifest." >&2
	exit 1
fi
echo "guards: $(printf '%s\n' "$entries" | wc -l | tr -d ' ') guard tests pass"
