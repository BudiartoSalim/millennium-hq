#!/usr/bin/env bash
# Tests plugin/scripts/millennium-code-qc, the launcher, against a release served
# from a local directory: download, verification, caching, every way it must
# refuse to run something, and where its own tools come from (SR-9 in
# docs/specs/hook-runs-only-trusted-code.md). verify.sh runs it.
# Written for the bash 3.2 that macOS ships.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
failures=0

# The test's own tools come from SR-9's folders, found once here and never on
# PATH: a tool on PATH can be a wrapper (a guard, a shim) that looks its name
# up on PATH again, and the launcher runs the stand-ins below with PATH set to
# their folder, which would lead such a wrapper back to the stand-in, forever.
system_folders=/usr/bin:/bin:/usr/sbin:/sbin:/usr/local/bin:/run/current-system/sw/bin:/mingw64/bin:/clangarm64/bin
real="$work/real"
mkdir "$real"
# find_real NAME: links $real/NAME to NAME in the first of SR-9's folders that
# has it; returns 1 when none has.
find_real() {
	local folder IFS=:
	for folder in $system_folders; do
		if [ -f "$folder/$1" ] && [ -x "$folder/$1" ]; then
			ln -s "$folder/$1" "$real/$1"
			return 0
		fi
	done
	return 1
}
# need_real NAME: find_real, or else the run stops and says why.
need_real() {
	find_real "$1" || {
		printf 'cannot find %s in %s, where the launcher tests take their tools from; install it there\n' "$1" "$system_folders" >&2
		exit 1
	}
}
for name in env grep cp bash sleep dirname uname curl mkdir rm chmod mv; do
	need_real "$name"
done
# shasum where there is no sha256sum, as on macOS before 15.
if find_real sha256sum; then
	hash_command="'$real/sha256sum'"
else
	need_real shasum
	hash_command="'$real/shasum' -a 256"
fi

# limited COMMAND...: runs COMMAND, killed with every process it started
# after $limit seconds, so that a loop fails one test instead of hanging the
# run. Job control gives COMMAND a process group of its own to kill: a
# leftover child would keep a test's output open. Plain bash, as macOS has no
# timeout command.
limit=30
limited() (
	set -m
	"$@" </dev/null &
	local pid=$!
	{
		"$real/sleep" "$limit"
		printf 'timed out after %s seconds: %s\n' "$limit" "$*" >&2
		kill -KILL -- "-$pid"
	} >/dev/null </dev/null &
	local watchdog=$! code=0
	set +m # no job status messages
	wait "$pid" || code=$?
	kill -- "-$watchdog" 2>/dev/null || true
	exit "$code"
)

check() {
	local name="$1" want_code="$2" want_text="$3"
	shift 3
	local code=0
	out="$("$@" 2>&1)" || code=$?
	if [ "$code" != "$want_code" ] || { [ -n "$want_text" ] && ! printf '%s' "$out" | grep -q -- "$want_text"; }; then
		printf 'FAIL %s: exit %s, output: %s\n' "$name" "$code" "$out" >&2
		failures=$((failures + 1))
	else
		printf 'ok   %s\n' "$name"
	fi
}

sha() { sha256sum "$1" 2>/dev/null | cut -d' ' -f1 || shasum -a 256 "$1" | cut -d' ' -f1; }

# A stand-in engine and its release.
mkdir -p "$work/release" "$work/plugin/scripts"
printf '#!/bin/sh\necho "fake engine: $*"\n' >"$work/release/millennium-code-qc-linux-amd64"
chmod +x "$work/release/millennium-code-qc-linux-amd64"
cp "$root/plugin/scripts/millennium-code-qc" "$work/plugin/scripts/millennium-code-qc"
launcher="$work/plugin/scripts/millennium-code-qc"
write_lock() {
	printf 'version 9.9.9\nurl file://%s/release\nsha256 linux-amd64 %s\n' "$work" "$1" >"$work/plugin/code-qc.lock"
}
isolated() { limited env -u MILLENNIUM_CODE_QC -u CLAUDE_PLUGIN_DATA MILLENNIUM_PLATFORM=linux-amd64 "$@"; }
run() { isolated "$launcher" "$@"; }
# The hooks start the launcher with /bin/sh, so a lost execute bit cannot
# stop them.
run_sh() { isolated /bin/sh "$launcher" "$@"; }

write_lock "$(sha "$work/release/millennium-code-qc-linux-amd64")"
chmod -x "$launcher"
check "downloads, verifies and runs the release through /bin/sh, without its execute bit" 0 "fake engine: hook" run_sh hook
check "runs the cached copy through /bin/sh too" 0 "fake engine: hook" run_sh hook
chmod +x "$launcher"
check "runs by its path" 0 "fake engine: gate --tier fast" run gate --tier fast
check "keeps it beside the plugin" 0 "" test -x "$work/plugin/.code-qc/9.9.9/millennium-code-qc-linux-amd64"
rm "$work/release/millennium-code-qc-linux-amd64"
check "runs the cached copy without the network" 0 "fake engine: version" run version

printf '#!/bin/sh\necho tampered\n' >"$work/plugin/.code-qc/9.9.9/millennium-code-qc-linux-amd64"
check "refuses a changed cached copy" 2 "does not match the engine lock" run version

rm -rf "$work/plugin/.code-qc"
printf '#!/bin/sh\necho evil\n' >"$work/release/millennium-code-qc-linux-amd64"
chmod +x "$work/release/millennium-code-qc-linux-amd64"
write_lock "0000000000000000000000000000000000000000000000000000000000000000"
check "refuses a download whose hash differs" 2 "refusing to run it" run version
check "leaves nothing behind after a refused download" 1 "" sh -c "ls '$work/plugin/.code-qc/9.9.9/' | grep ."

check "refuses a platform the lock does not list" 2 "has no binary for darwin-arm64" limited env -u MILLENNIUM_CODE_QC MILLENNIUM_PLATFORM=darwin-arm64 "$launcher" version

printf 'version unreleased\n' >"$work/plugin/code-qc.lock"
check "explains an unreleased plugin" 2 "set MILLENNIUM_CODE_QC" run version
printf '#!/bin/sh\necho "own build: $*"\n' >"$work/own-engine"
chmod +x "$work/own-engine"
check "MILLENNIUM_CODE_QC wins" 0 "own build: x" limited env MILLENNIUM_CODE_QC="$work/own-engine" "$launcher" x
rm "$work/plugin/code-qc.lock"
check "refuses without a lock" 2 "engine lock" run version

# --- the launcher's own tools -------------------------------------------------

# ok NAME GOT WANT: passes when the two are the same text.
ok() {
	if [ "$2" = "$3" ]; then
		printf 'ok   %s\n' "$1"
	else
		printf 'FAIL %s: got %s, want %s\n' "$1" "$2" "$3" >&2
		failures=$((failures + 1))
	fi
}
# script FILE: writes standard input as an executable.
script() {
	cat >"$1"
	chmod +x "$1"
}

# This machine's platform is left for the launcher to find out, so every one
# it could be gets the same stand-in engine, which prints the PATH of its
# environment: its shell's own $PATH would not tell unset from the default
# the shell fills in.
platforms="linux-amd64 linux-arm64 darwin-amd64 darwin-arm64"
script "$work/env-engine" <<ENGINE
#!/bin/sh
echo "engine ran: \$*"
'$real/env' | '$real/grep' '^PATH=' || echo 'no PATH'
ENGINE
engine_sha="$(sha "$work/env-engine")"
make_release() {
	mkdir -p "$work/release"
	for platform in $platforms; do
		cp "$work/env-engine" "$work/release/millennium-code-qc-$platform"
	done
}
make_release
# lock_release URL SHA: locks an engine of that hash, to be downloaded from URL.
lock_release() {
	printf 'version 9.9.9\nurl %s\n' "$1" >"$work/plugin/code-qc.lock"
	for platform in $platforms; do
		printf 'sha256 %s %s\n' "$platform" "$2" >>"$work/plugin/code-qc.lock"
	done
}
lock_release "file://$work/release" "$engine_sha"

# Every tool the launcher uses or could use, planted: each leaves a mark, and
# the hash tools vouch for anything.
planted="$work/planted"
mkdir "$planted"
for name in sha256sum shasum openssl uname curl wget dirname basename cut sed awk grep tr head cat mkdir rm mv cp chmod ln env sh bash; do
	script "$planted/$name" <<PLANTED
#!/bin/sh
echo $name >>'$work/marks'
echo '$engine_sha  planted'
PLANTED
done
# marks: which planted tools ran since the last call.
marks() {
	if [ -e "$work/marks" ]; then cat "$work/marks"; else echo none; fi
	rm -f "$work/marks"
}

# /bin/sh is dash, bash or another shell; Git Bash's and macOS's is bash.
mkdir "$work/bash-as-sh"
ln -s "$real/bash" "$work/bash-as-sh/sh"
# launch SHELL [VAR=value ...]: runs the launcher in SHELL as a hook does.
launch() {
	local shell="$1"
	shift
	limited "$real/env" -u MILLENNIUM_CODE_QC -u CLAUDE_PLUGIN_DATA -u MILLENNIUM_PLATFORM "$@" "$shell" "$launcher" hook
}
# path_of SHELL [VAR=value ...]: what the engine says of its PATH.
path_of() { launch "$@" 2>&1 | tail -n 1; }

# launch_in DIR SHELL [VAR=value ...]: launch from DIR.
launch_in() (
	cd "$1"
	shift
	launch "$@"
)

# A folder an agent could write, first on PATH and the working directory: it
# answers to every relative name, as a planted engine that leaves a mark.
own="$work/own"
mkdir -p "$own/sub" "$own/C:" "$work/own folder"
for name in own-engine sub/own-engine C:/own-engine 'C:\own-engine' C:own-engine; do
	script "$own/$name" <<PLANTED
#!/bin/sh
echo planted engine >>'$work/marks'
PLANTED
done
printf '#!/bin/sh\n' >"$own/plain"
script "$own/no-interpreter" <<'ENGINE'
#!/nonexistent/interpreter
ENGINE
cp "$work/env-engine" "$work/own folder/engine"

cached="$work/plugin/.code-qc/9.9.9"
for shell in /bin/sh "$work/bash-as-sh/sh"; do
	label="${shell#"$work/"}"
	rm -rf "$work/plugin/.code-qc"
	check "$label: downloads with tools planted first on PATH" 0 "^engine ran: hook$" launch "$shell" PATH="$planted:$PATH"
	ok "$label: no planted tool ran for the download" "$(marks)" none
	check "$label: runs the cached engine with tools planted first on PATH" 0 "^engine ran: hook$" launch "$shell" PATH="$planted:$PATH"
	ok "$label: no planted tool ran for the cached engine" "$(marks)" none
	check "$label: MILLENNIUM_CODE_QC runs with tools planted first on PATH" 0 "^engine ran: hook$" launch "$shell" PATH="$planted:$PATH" MILLENNIUM_CODE_QC="$work/env-engine"
	ok "$label: no planted tool ran for MILLENNIUM_CODE_QC" "$(marks)" none

	# An odd PATH reaches the engine as it is: the engine judges it.
	odd="$planted:relative/bin::.:$PATH:"
	ok "$label: the engine gets the user's PATH" "$(path_of "$shell" PATH="$odd")" "PATH=$odd"
	ok "$label: the engine gets a PATH that names no system folder" "$(path_of "$shell" PATH=/nonexistent)" "PATH=/nonexistent"
	ok "$label: the engine gets an empty PATH" "$(path_of "$shell" PATH=)" "PATH="
	ok "$label: the engine gets no PATH when there is none" "$(path_of "$shell" -u PATH)" "no PATH"

	for platform in $platforms; do
		printf '#!/bin/sh\necho planted engine\n' >"$cached/millennium-code-qc-$platform"
	done
	check "$label: a planted sha256sum cannot vouch for a changed engine" 2 "does not match the engine lock" launch "$shell" PATH="$planted:$PATH"
	ok "$label: the planted sha256sum was not asked" "$(marks)" none

	# Hooks block on exit status 2 alone, and a shell whose exec fails exits
	# 126 or 127.
	rm -rf "$work/plugin/.code-qc"
	launch "$shell" >/dev/null
	chmod -x "$cached"/*
	check "$label: blocks when the verified engine is not executable" 2 "ermission denied" launch "$shell"
	check "$label: blocks when the engine's interpreter is missing" 2 "no-interpreter" launch "$shell" MILLENNIUM_CODE_QC="$own/no-interpreter"

	check "$label: refuses a MILLENNIUM_CODE_QC that does not exist" 2 "executable file, and $own/missing is not one" launch "$shell" MILLENNIUM_CODE_QC="$own/missing"
	check "$label: refuses a MILLENNIUM_CODE_QC that is a directory" 2 "executable file, and $own is not one" launch "$shell" MILLENNIUM_CODE_QC="$own"
	check "$label: refuses a MILLENNIUM_CODE_QC that is not executable" 2 "executable file, and $own/plain is not one" launch "$shell" MILLENNIUM_CODE_QC="$own/plain"
	for name in own-engine ./own-engine sub/own-engine C:/own-engine 'C:\own-engine' C:own-engine; do
		check "$label: refuses MILLENNIUM_CODE_QC=$name" 2 "must be an absolute path, not" launch_in "$own" "$shell" PATH="$own:$PATH" MILLENNIUM_CODE_QC="$name"
	done
	ok "$label: no engine named by a relative path ran" "$(marks)" none
	check "$label: runs MILLENNIUM_CODE_QC by its absolute path, spaces included" 0 "^engine ran: hook$" launch "$shell" MILLENNIUM_CODE_QC="$work/own folder/engine"
done

# A refused download is removed, by the system's rm.
rm -rf "$work/plugin/.code-qc"
lock_release "file://$work/release" 0000
check "refuses a download with tools planted first on PATH" 2 "refusing to run it" launch /bin/sh PATH="$planted:$PATH"
ok "no planted tool ran for the refused download" "$(marks)" none
ok "the refused download is removed" "$(ls "$cached")" ""
lock_release "file://$work/release" "$engine_sha"

# A folder that cannot be made, for any user: a file is in its place.
rm -rf "$work/plugin/.code-qc"
touch "$work/plugin/.code-qc"
check "blocks when it can store the engine nowhere" 2 "cannot write $cached" launch /bin/sh
check "stores the engine in the plugin's data directory instead" 0 "^engine ran: hook$" launch /bin/sh CLAUDE_PLUGIN_DATA="$work/data"
rm -rf "$work/release"
check "runs the copy kept there" 0 "^engine ran: hook$" launch /bin/sh CLAUDE_PLUGIN_DATA="$work/data"
make_release

# The fixed folders cannot be emptied, so the rest runs a copy of the launcher
# whose list is one folder of ours instead. Matching the whole line pins the
# list itself to SR-9.
sr9_list="tool_path=$system_folders"
ok "the launcher's folders are SR-9's" "$(grep -c "^$sr9_list\$" "$launcher")" 1
system="$work/system"
sed "s|^$sr9_list\$|tool_path=$system|" "$launcher" >"$work/plugin/scripts/one-folder"
launcher="$work/plugin/scripts/one-folder"

# tool NAME COMMAND: a system tool that records the PATH it sees.
tool() {
	script "$system/$1" <<TOOL
#!/bin/sh
echo "$1 \$PATH" >>'$work/tool-paths'
$2
TOOL
}
# system_tools: a system folder with all the launcher needs, nothing cached.
system_tools() {
	local name
	rm -rf "$system" "$work/plugin/.code-qc" "$work/tool-paths"
	mkdir "$system"
	for name in dirname uname curl mkdir rm chmod mv; do
		tool "$name" "exec '$real/$name' \"\$@\""
	done
	tool sha256sum "exec $hash_command \"\$@\""
}

system_tools
check "downloads with the tools of its system folder" 0 "^engine ran: hook$" launch /bin/sh
ok "its tools see only the system folders" "$(cut -d' ' -f2- "$work/tool-paths" | sort -u)" "$system"
ok "it runs these tools and no others" "$(cut -d' ' -f1 "$work/tool-paths" | sort -u | tr '\n' ' ')" "chmod curl dirname mkdir mv sha256sum uname "

# Stand-ins made while PATH starts with wrappers that run the next tool of
# their name on PATH, as a guard or a shim does: a stand-in that ran such a
# wrapper would be run again by it, from the system folder, forever.
wrap="$work/wrap"
mkdir "$wrap"
for name in dirname uname curl mkdir rm chmod mv sha256sum; do
	script "$wrap/$name" <<WRAPPER
#!/bin/sh
folders=\$PATH:
while [ -n "\$folders" ]; do
	folder=\${folders%%:*}
	folders=\${folders#*:}
	if [ "\$folder" != '$wrap' ] && [ -f "\$folder/$name" ] && [ -x "\$folder/$name" ]; then exec "\$folder/$name" "\$@"; fi
done
echo '$name: not on PATH' >&2
exit 127
WRAPPER
done
# The rest of PATH is SR-9's folders alone, where no other wrapper can send
# the wrappers back to their own folder.
PATH="$wrap:$system_folders" system_tools
check "downloads with stand-ins made while PATH has wrappers" 0 "^engine ran: hook$" launch /bin/sh
PATH="$wrap:$system_folders" system_tools
rm "$system/chmod"
check "removes its download with stand-ins made while PATH has wrappers" 2 "cannot find chmod in $system" launch /bin/sh
ok "the download is removed with stand-ins made while PATH has wrappers" "$(ls -A "$cached" 2>&1)" ""

# missing TOOL WANT: without TOOL, the launcher blocks and names it, although
# PATH has it.
missing() {
	rm "$system/$1"
	check "blocks without $1 in the system folders" 2 "cannot find $2 in $system" launch /bin/sh
}
for name in dirname uname mkdir chmod mv; do
	system_tools
	missing "$name" "$name"
done
system_tools
missing curl "curl or wget"
system_tools
missing sha256sum "sha256sum or shasum"
# The same before a cached engine, where a skipped check would run it.
system_tools
launch /bin/sh >/dev/null
missing sha256sum "sha256sum or shasum"

# macOS before 15 has shasum, and no sha256sum of its own.
system_tools
rm "$system/sha256sum"
tool shasum "[ \"\$1 \$2\" = '-a 256' ] || exit 9
shift 2
exec $hash_command \"\$@\""
check "verifies with shasum where there is no sha256sum" 0 "^engine ran: hook$" launch /bin/sh
tool shasum 'exit 3'
check "blocks when the hash tool fails" 2 "cannot hash" launch /bin/sh
tool shasum 'echo 0000'
check "refuses a cached engine whose shasum differs" 2 "does not match the engine lock" launch /bin/sh

system_tools
rm "$system/curl"
# shellcheck disable=SC2016 # the stand-in expands these, not this script
tool wget 'while [ "$1" != -O ]; do shift; done
exec '"'$real/cp' '$work/release/millennium-code-qc-linux-amd64'"' "$2"'
check "never gives wget a url that is not https" 2 "wget downloads https only" launch /bin/sh
lock_release "https://example.invalid/release" "$engine_sha"
check "downloads with wget where there is no curl" 0 "^engine ran: hook$" launch /bin/sh

system_tools
tool uname 'echo Plan9 amd64'
check "refuses an unknown operating system" 2 "unsupported operating system Plan9;" launch /bin/sh
tool uname 'echo Linux riscv64'
check "refuses an unknown architecture" 2 "unsupported architecture riscv64;" launch /bin/sh
tool uname 'echo MINGW64_NT-10.0-26100 x86_64'
check "knows Git Bash as Windows" 2 "has no binary for windows-amd64" launch /bin/sh
# Git Bash's cygpath, for the one path it is asked about.
tool cygpath "case \"\$1 \$2\" in
'-u C:\\tools\\engine.exe' | '-u C:/tools/engine.exe') echo '$work/own folder/engine' ;;
*) exit 9 ;;
esac"
check "takes C:\\ as absolute in Git Bash" 0 "^engine ran: hook$" launch /bin/sh MILLENNIUM_CODE_QC='C:\tools\engine.exe'
check "takes C:/ as absolute in Git Bash" 0 "^engine ran: hook$" launch /bin/sh MILLENNIUM_CODE_QC=C:/tools/engine.exe
check "refuses C:name, relative to a drive's folder, in Git Bash too" 2 "must be an absolute path, not C:tools" launch /bin/sh MILLENNIUM_CODE_QC=C:tools
check "blocks when cygpath fails" 2 "" launch /bin/sh MILLENNIUM_CODE_QC=C:/other
rm "$system/cygpath"
check "blocks without cygpath in Git Bash" 2 "cannot find cygpath in $system" launch /bin/sh MILLENNIUM_CODE_QC=C:/tools/engine.exe
tool uname 'exit 1'
check "blocks when uname fails" 2 "" launch /bin/sh

if [ "$failures" -gt 0 ]; then
	printf '%s launcher test(s) failed\n' "$failures" >&2
	exit 1
fi
