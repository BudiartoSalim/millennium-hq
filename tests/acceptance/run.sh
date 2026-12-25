#!/usr/bin/env bash
# Runs the black-box acceptance tests: builds millennium-code-qc from this
# checkout's source into a temporary directory (never an installed engine),
# then runs every tests/acceptance/*.test.mjs with Node's test runner.
#
#   bash tests/acceptance/run.sh                       # every test
#   bash tests/acceptance/run.sh tests/acceptance/ac09-git-config-writes.test.mjs
#   bash tests/acceptance/run.sh --test-name-pattern '^AC-12'          # eval-scoring-and-hardening.md
#   bash tests/acceptance/run.sh --test-name-pattern '^trusted AC-12'  # hook-runs-only-trusted-code.md
#   bash tests/acceptance/run.sh --test-name-pattern '^lean AC-19'     # small-model-phase-2.md
#
# The trusted-*.test.mjs tests need MILLENNIUM_TYPESCRIPT and
# MILLENNIUM_TYPESCRIPT_OLDEST (see README.md); without them they fail.
#
# Set ACCEPTANCE_KEEP=1 to keep the temporary directory for inspection.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/../.." && pwd)"

work="$(mktemp -d "${TMPDIR:-/tmp}/millennium-acceptance.XXXXXX")"
cleanup() {
	if [ "${ACCEPTANCE_KEEP:-}" = 1 ]; then
		printf 'kept %s\n' "$work" >&2
	else
		chmod -R u+rwX "$work" 2>/dev/null || true
		rm -rf "$work"
	fi
}
trap cleanup EXIT

export GOTOOLCHAIN="${GOTOOLCHAIN:-local}"
printf 'building the engine from %s/code-qc\n' "$root" >&2
(cd "$root/code-qc" && env -u GOFLAGS go build -o "$work/millennium-code-qc" .)

export ACCEPTANCE_ENGINE="$work/millennium-code-qc"
mkdir "$work/tmp"
export TMPDIR="$work/tmp"

files=()
opts=()
for a in "$@"; do
	case "$a" in
	*.test.mjs) files+=("$a") ;;
	*) opts+=("$a") ;;
	esac
done
if [ "${#files[@]}" -eq 0 ]; then
	files=("$here"/*.test.mjs)
fi

cd "$root"
node --test --test-concurrency="${ACCEPTANCE_CONCURRENCY:-4}" ${opts[@]+"${opts[@]}"} "${files[@]}"
