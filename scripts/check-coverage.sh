#!/bin/sh
# Fails if the statement coverage of a package is below its floor, or if a
# package has no floor. Only the maintainer changes a floor.
#
# Usage: check-coverage.sh <coverage profile>
# The profile comes from `make test`.
set -eu

profile=${1:?usage: check-coverage.sh <coverage profile>}
if [ ! -s "$profile" ]; then
	echo "coverage: $profile is missing or empty; run 'make test' first" >&2
	exit 1
fi

awk '
BEGIN {
	# Floors in percent, a few points below the coverage measured when they
	# were set, so that a small refactoring does not trip them.
	floor["github.com/ishuar/technitium_exporter"] = 75
	floor["github.com/ishuar/technitium_exporter/internal/collector"] = 95
	floor["github.com/ishuar/technitium_exporter/internal/technitium"] = 88
}
NR == 1 { next } # the "mode:" line
{
	# Line format: file.go:startLine.column,endLine.column statements count
	package = $1
	sub(/\/[^\/]*$/, "", package)
	statements[package] += $2
	if ($3 > 0) covered[package] += $2
}
END {
	failed = 0
	for (package in floor) {
		if (!(package in statements)) {
			printf "coverage: %s has a floor but is not in the profile\n", package
			failed = 1
		}
	}
	for (package in statements) {
		percent = 100 * covered[package] / statements[package]
		if (!(package in floor)) {
			printf "coverage: %s (%.1f%%) has no floor; ask the maintainer to add one to scripts/check-coverage.sh\n", package, percent
			failed = 1
		} else if (percent < floor[package]) {
			printf "coverage: %s is at %.1f%%, below its floor of %d%%; add tests\n", package, percent, floor[package]
			failed = 1
		} else {
			printf "coverage: %s %.1f%% (floor %d%%)\n", package, percent, floor[package]
		}
	}
	exit failed
}' "$profile"
