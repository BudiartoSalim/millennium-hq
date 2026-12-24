# Releasing the engine

The plugin runs the `millennium-code-qc` binary named in
`plugin/code-qc.lock`. A release
puts the hashes in a reviewed change first and publishes the binaries second,
so a published binary can only be one built from reviewed source.

## How it fits together

- `scripts/release-build.sh VERSION` builds the engine for linux, darwin and
  windows on amd64 and arm64, reproducibly: `CGO_ENABLED=0`, `-trimpath`, no
  VCS stamp or build id, and a pinned Go version (`go1.26.10`; `GOTOOLCHAIN`
  fetches it, verified against the Go checksum database, if your installed Go
  differs). The same source gives the same bytes on any machine.
- `plugin/code-qc.lock` records the version, the Go version, the download URL
  and each platform's SHA-256.
- `plugin/scripts/millennium-code-qc`, the launcher, downloads the binary for the
  user's platform on first use, refuses it unless its SHA-256 matches the
  lock, and checks the cached copy again on every run.
- `.github/workflows/release-code-qc.yml` runs on a pushed `code-qc/v*` tag. It
  rebuilds the tag, runs the engine's tests, and publishes the binaries only
  if their hashes match the lock committed at that tag. It uses no
  third-party actions: git clones the tag, and Go comes from the official
  tarball checked against a pinned SHA-256. The publishing job alone may
  write; the rest read.
- `.github/workflows/test-code-qc-linux.yml` runs the engine's tests on
  Linux for every pull request (see below).
- `.github/workflows/test-code-qc-windows.yml` runs the engine's
  Windows-specific tests on Windows (see below).

## Steps

Run the scripts on Linux or macOS; on Windows, run them in WSL.
`scripts/verify.sh` and `scripts/release-build.sh` refuse to start anywhere
else, Git Bash included.

1. On a branch, with the code to release merged:

   ```
   bash scripts/verify.sh
   bash scripts/release-build.sh 0.1.0 --lock
   ```

   The second command writes `plugin/code-qc.lock`. Both refuse to run
   unless the plugin's scripts are executable in git
   (`scripts/check-modes.sh`): users install from a clone and get the mode
   git records, whatever your checkout shows. Bump `version` in
   `plugin/.claude-plugin/plugin.json` too, so users' plugins update to the
   release that names this engine.

2. Open a pull request with the lock and the version bump. The reviewer can
   rebuild and compare: `bash scripts/release-build.sh 0.1.0 --check`.

3. After the merge, tag the merge commit and push the tag:

   ```
   git tag code-qc/v0.1.0 <merge commit>
   git push origin code-qc/v0.1.0
   ```

4. The workflow publishes the release `code-qc/v0.1.0` with the six binaries
   and `SHA256SUMS`. Follow it in the repository's Actions tab. Users pick up
   the new lock when they update the plugin.

## If the workflow fails

Nothing is published, because the publishing job runs only after the
verifying job passes, and rechecks the hashes itself.

- **The hashes differ from the lock**: the tag holds different engine code
  from what the lock was built from, or a different Go version. Find out why
  before doing anything else: a mismatch you cannot explain is what this
  check exists to catch.
- **Anything else fails** (a test, the network): fix it, or rerun the failed
  job from the Actions tab if it was the network.

A tag points at one commit, so a fix needs a new lock and a new tag. Prefer the
next version number. A tag whose release was never published may be deleted
and pushed again (`git push origin :refs/tags/code-qc/v0.1.0`). Never move the
tag of a published release: users' locks already name its hashes.

## Repository settings

- Protect tags matching `code-qc/v*` (Settings, Rules, tag ruleset) so only
  maintainers can create or move them.
- Keep the default workflow permissions read-only; the workflow asks for
  `contents: write` in its publishing job only.

## The Linux tests

`.github/workflows/test-code-qc-linux.yml` runs on every pull request and
every push to `main`, on a pinned `ubuntu-24.04` runner. It prints the
runner's `git --version`, then runs `go vet ./...` and
`go test -count=1 ./...` in `code-qc/`. Before it, the release workflow
was the first Linux run of the engine's tests, so a runner's newer git
could fail a release after the merge and the tag; now it fails the pull
request.

It is built like the release workflow's verifying job, with no third-party
actions. git fetches the commit (for a pull request, GitHub's merge commit)
with the job's read-only token, passed to that one fetch through
`GIT_CONFIG_COUNT` and never written to `.git/config`. Go comes from the
official `<version>.linux-amd64.tar.gz`, downloaded over HTTPS only and
checked with `sha256sum -c` against `GO_SHA256`, the release workflow's
value. `GOTOOLCHAIN` is `local`, and the job fails unless `go env GOVERSION`
is `GO_VERSION`, so the tests never run on another Go. The job reads only
(`contents: read`; the workflow's default is no permissions), and its
scripts get every value through `env`, never through `${{ }}`.

## The Windows tests

`.github/workflows/test-code-qc-windows.yml` runs on every pull request and
every push to `main`, on a pinned `windows-2025` runner. The engine has
Windows-only code that no Linux run reaches: the path walk that follows
directory junctions and volume mount points, the respelling of 8.3 short
names, the call that lists where Windows mounts a volume, and how trusted
tools and node are started there (`PATH` quoting,
`NoDefaultCurrentDirectoryInExePath`, the length of node's command line).
The job runs `go vet ./...`, the tests of `gitrepo`, `statestore`,
`toolpath`, `tsrelease`, `domain` and `interface/cli`, and
the end-to-end hook test through a junction
(`TestHookFollowsJunctionsOnWindows`), and fails unless the junction tests
and the state folder's Windows test (`TestSharedFolderAlwaysBlocksOnWindows`:
the fallback in the shared temporary directory blocks) ran and passed
rather than matched nothing. Like the release workflow it
uses no third-party actions: git fetches the commit with the job's
read-only token, and Go comes from the official
`<version>.windows-amd64.zip`, checked against `GO_SHA256_WINDOWS`. The job
reads only (`contents: read`; the workflow's default is no permissions).

A junction to a volume by its GUID is made with `mountvol` and
`mklink /J`. Hosted runners can make one, so the workflow fails unless
`TestWalkFollowsAJunctionToAVolumeByItsGUID` passes: if it skips, the
call that lists where Windows mounts a volume never ran. Run elsewhere,
such as on a machine without `mountvol`, the test reports a skip in its
log and the rest still runs. A folder-mounted second volume cannot be
made on a hosted runner, so that case is covered by the Linux tests with a
fake file system (`TestWalkFollowsVolumesWhereWindowsMountsThem`).

## The list of TypeScript releases

The engine runs a project's TypeScript only when it is a genuine release
on its list: `code-qc/internal/infrastructure/tsrelease/releases.json`, which
it embeds. The list holds every stable release from 4.0 to 6.x, each with the
size and SHA-256 of the files of it the engine reads or runs
(`lib/typescript.js`, `lib/tsc.js`, `lib/_tsc.js` where the release ships it,
and the `lib/lib*.d.ts` declarations). It is data, never edited by hand:
`scripts/typescript-releases.sh` makes it from the npm registry.

Run it when TypeScript publishes a new stable release of 6.x or older, which
users would otherwise see refused as "not a release millennium runs", and
before cutting an engine release that should accept it:

```
bash scripts/typescript-releases.sh
```

It needs Go and network access to `registry.npmjs.org`, and writes the list
in place. For each release it first checks the registry signature of
`typescript@<version>:<integrity>` with npm's public keys, which are pinned
in `code-qc/internal/infrastructure/tsrelease/maker/keys.go` and never
fetched; npm's signing key that expired on 2025-01-29 counts only for
releases published before that day. It then downloads the archive from the
registry, checks its SHA-512 against the signed integrity hash, and reads it
in memory; nothing in it is written to disk or run. A missing or wrong
signature, an unknown key, a wrong hash or a malformed archive fails the
whole run, and the list is not written. A release already in the list must
come out the same: published releases never change, so a difference means
the registry or a key cannot be trusted.

Review the change like code: only new versions should appear. Then run
`bash scripts/verify.sh` and release the engine as above. If npm adds or
rotates a signing key, the run fails with "not one of npm's pinned keys":
take the new key from `https://registry.npmjs.org/-/npm/v1/keys`, confirm
it against npm's announcement, and add it to `keys.go` in its own reviewed
change. The tool's tests run offline from
`scripts/fixtures/typescript-releases/` in the engine's test suite.

## When the Go version changes

Update `go_version` in `scripts/release-build.sh`, and `GO_VERSION` and
`GO_SHA256` in the release workflow, from
`https://go.dev/dl/?mode=json&include=all` (the `sha256` of
`<version>.linux-amd64.tar.gz`). Check the hash against
`https://dl.google.com/go/<version>.linux-amd64.tar.gz.sha256` as well.
Set the same `GO_VERSION` and `GO_SHA256` in the Linux test workflow.
Update `GO_VERSION` and `GO_SHA256_WINDOWS` in the Windows test workflow the
same way, from the `sha256` of `<version>.windows-amd64.zip`.
