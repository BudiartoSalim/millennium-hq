#!/usr/bin/env bash
# Full local check for this repository: the plugin scripts' file modes, gofmt, go vet for every release target
# OS, the engine's test suite, the launcher's, the pi extension's and the eval
# harness's tests, and the engine auditing its own source. Run it
# before calling a change done, on Linux, macOS or WSL.
# Written for the bash 3.2 that macOS ships.
set -euo pipefail

# Elsewhere, Git Bash included, links, file modes and some tools differ, and
# the run would fail in confusing ways or prove less than it says.
case "$(uname -s)" in
Linux | Darwin) ;;
*)
	echo "verify: this script runs on Linux and macOS only; on Windows, run it in WSL." >&2
	exit 1
	;;
esac

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root/code-qc"

echo "== file modes"
bash "$root/scripts/test-check-modes.sh"
bash "$root/scripts/check-modes.sh"

echo "== platform refusal"
bash "$root/scripts/test-platform-refusal.sh"

# The TypeScript analyzer's tests skip without their fixture, and a skip is
# not a pass: refuse to start rather than report an incomplete run as done.
if [ -z "${MILLENNIUM_TYPESCRIPT:-}" ] || [ ! -f "$MILLENNIUM_TYPESCRIPT/node_modules/typescript/package.json" ]; then
	printf 'verify: MILLENNIUM_TYPESCRIPT must point at the TypeScript test fixture.\n' >&2
	# shellcheck disable=SC2016 # the command is printed for the user to copy, unexpanded
	printf 'Set it up once with: eval "$(bash scripts/setup-fixtures.sh)"\n' >&2
	exit 1
fi

echo "== gofmt"
unformatted="$(gofmt -l .)"
if [ -n "$unformatted" ]; then
	printf 'not gofmt-formatted (run: gofmt -w code-qc):\n%s\n' "$unformatted" >&2
	exit 1
fi

echo "== go vet"
for target_os in linux darwin windows; do
	GOOS="$target_os" go vet ./...
done

echo "== go test"
go test -count=1 ./...

echo "== launcher"
bash "$root/scripts/test-launcher.sh"

# The pi extension type-checks with the pinned TypeScript of its lockfile,
# which is the fixture's, linked in rather than installed into the repository.
echo "== pi extension"
ln -sfn "$MILLENNIUM_TYPESCRIPT/node_modules" "$root/pi/node_modules"
(cd "$root/pi" && node node_modules/typescript/bin/tsc --noEmit -p . && node --test "src/**/*.test.ts")

# The eval harness, the same way. Its tests talk only to their own fake
# server on 127.0.0.1 and never to a model; the key is replaced by a test
# value so that a real one in the caller's environment is never used.
echo "== eval harness"
ln -sfn "$MILLENNIUM_TYPESCRIPT/node_modules" "$root/evals/node_modules"
(cd "$root/evals" && node node_modules/typescript/bin/tsc --noEmit -p . &&
	MILLENNIUM_EVAL_API_KEY=example-eval-key-for-tests node --test "src/**/*.test.ts")

# The plugin practises what it enforces: the engine audits its own source
# against .millennium/config.json, so a rule it would block in a user's
# repository fails this repository too.
echo "== self-audit"
bin_dir="$(mktemp -d)"
trap 'rm -rf "$bin_dir"' EXIT
go build -o "$bin_dir/millennium-code-qc" .
(cd "$root" && "$bin_dir/millennium-code-qc" audit)

echo "verify: all checks passed"
