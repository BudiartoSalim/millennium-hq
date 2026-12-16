#!/usr/bin/env bash
# Tests that verify.sh and release-build.sh start on Linux and macOS only, and
# point to WSL anywhere else, before they run or change anything. Each runs as
# a copy in an otherwise empty repository, with a stand-in uname: a script that
# does start fails at its first step, where the rest of the repository is
# missing. verify.sh runs it.
# Written for the bash 3.2 that macOS ships.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
failures=0

repo="$work/repo"
mkdir -p "$repo/scripts" "$work/bin"
cp "$root/scripts/verify.sh" "$root/scripts/release-build.sh" "$repo/scripts/"
cat >"$work/bin/uname" <<'UNAME'
#!/bin/sh
echo "$SYSTEM"
exit "${UNAME_STATUS:-0}"
UNAME
chmod +x "$work/bin/uname"

# check NAME WANT REJECT SCRIPT SYSTEM [VAR=value ...]: runs SCRIPT on SYSTEM;
# it must fail, with WANT in its output and not REJECT.
check() {
	local name="$1" want="$2" reject="$3" script="$4" system="$5"
	shift 5
	local code=0 out
	out="$(env LC_ALL=C PATH="$work/bin:$PATH" SYSTEM="$system" "$@" bash "$repo/scripts/$script" 9.9.9 2>&1)" || code=$?
	if [ "$code" = 0 ] || ! printf '%s' "$out" | grep -q -- "$want" || printf '%s' "$out" | grep -q -- "$reject"; then
		printf 'FAIL %s %s: exit %s, output: %s\n' "$script" "$name" "$code" "$out" >&2
		failures=$((failures + 1))
	else
		printf 'ok   %s %s\n' "$script" "$name"
	fi
}

# check_script SCRIPT STARTED: STARTED is in what SCRIPT prints when it starts
# and misses the rest of the repository.
check_script() {
	local script="$1" started="$2" system
	for system in MINGW64_NT-10.0-26100 MSYS_NT-10.0-26100 CYGWIN_NT-10.0-26100 FreeBSD; do
		check "refuses $system" "run it in WSL" "$started" "$script" "$system"
	done
	check "refuses when uname fails" "run it in WSL" "$started" "$script" "" UNAME_STATUS=1
	for system in Linux Darwin; do
		check "starts on $system" "$started" "WSL" "$script" "$system"
	done
}
check_script verify.sh "code-qc: No such file"
check_script release-build.sh "check-modes.sh: No such file"

if [ "$failures" -gt 0 ]; then
	printf '%s platform refusal test(s) failed\n' "$failures" >&2
	exit 1
fi
