// docs/specs/hook-runs-only-trusted-code.md, AC-14 (the build scripts refuse
// to start anywhere but Linux and macOS) and what AC-5, AC-14 and AC-15 ask
// of the documentation, read at the head commit like docs-statements.test.mjs.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './lib/common.mjs';
import * as tr from './lib/trusted.mjs';

// --- AC-14: the build scripts -------------------------------------------------

// Runs a copy of a script with a system name of our choice. Every tool it
// could build with is a stub that marks its run and fails, so a script that
// does not refuse shows itself and still builds nothing.
function runScript(name, args, system, ostype) {
  const root = c.mkTemp('acc-scripts-');
  fs.cpSync(path.join(c.repoRoot, 'scripts'), path.join(root, 'scripts'), { recursive: true });
  const marker = tr.newMarker();
  const bin = c.mkTemp('acc-stubs-');
  for (const t of ['go', 'gofmt', 'git', 'node', 'npm', 'npx', 'curl']) c.write(path.join(bin, t), `#!/bin/sh\necho '${t} ran' >> '${marker}'\nexit 99\n`, 0o755);
  c.write(path.join(bin, 'uname'), `#!/bin/sh\ncase "$1" in -m) echo x86_64 ;; -r) echo 1.0 ;; *) echo '${system}' ;; esac\n`, 0o755);
  const r = c.run('bash', [path.join(root, 'scripts', name), ...args], {
    cwd: root,
    env: tr.env({ PATH: tr.pathWith(bin), OSTYPE: ostype, MSYSTEM: ostype === 'msys' ? 'MINGW64' : undefined }),
    timeout: 60_000,
  });
  return { ...r, marker };
}

for (const [script, args] of [['verify.sh', []], ['release-build.sh', ['9.9.9']]]) {
  for (const [label, system, ostype] of [['Git Bash', 'MINGW64_NT-10.0-26100', 'msys'], ['Cygwin', 'CYGWIN_NT-10.0-26100', 'cygwin'], ['FreeBSD', 'FreeBSD', 'freebsd14.0']]) {
    test(`trusted AC-14: scripts/${script} refuses to start on ${label}, exits non-zero and points to WSL`, () => {
      const r = runScript(script, args, system, ostype);
      tr.assertNothingRan(r.marker, 'the script started work');
      assert.notEqual(r.status, 0, 'the script exited 0');
      assert.match(r.stdout + r.stderr, /WSL/, `the script does not say to run it in WSL:\n${r.stdout}${r.stderr}`);
    });
  }

  for (const [label, system, ostype] of [['Linux', 'Linux', 'linux-gnu'], ['macOS', 'Darwin', 'darwin24.0']]) {
    test(`trusted AC-14: scripts/${script} is not refused on ${label}`, () => {
      const r = runScript(script, args, system, ostype);
      assert.doesNotMatch(r.stdout + r.stderr, /\bWSL\b/, `the script refuses ${label}:\n${r.stdout}${r.stderr}`);
    });
  }
}

// --- documentation ----------------------------------------------------------------

function doc(rel) {
  const text = c.headFile(rel);
  assert.ok(text, `${rel} is not committed`);
  return text;
}

// The paragraphs, list items and table rows of a document.
function passages(text) {
  return text.split(/\n\s*\n|\n(?=\s*(?:[-*]|\d+\.|\|)\s*)/).map((p) => p.replace(/\s+/g, ' '));
}

// Asserts that one passage matches every pattern, so that words spread over
// a long page do not count.
function states(text, what, ...patterns) {
  const parts = passages(text);
  assert.ok(parts.some((p) => patterns.every((re) => re.test(p))), `${what}: no passage matches ${patterns.join(' and ')}`);
}

test('trusted AC-5: docs/releasing.md says when and how to run the script that makes the TypeScript list', () => {
  const releasing = doc('docs/releasing.md');
  states(releasing, 'docs/releasing.md', /typescript/i, /scripts\/[\w.-]+/);
  // Not the fixture script, which installs a compiler for the unit tests.
  const named = passages(releasing)
    .filter((p) => /typescript/i.test(p))
    .flatMap((p) => [...p.matchAll(/scripts\/[\w./-]+/g)].map((m) => m[0].replace(/[./]+$/, '')))
    .filter((s) => !s.includes('fixtures'));
  assert.ok(named.length > 0, 'docs/releasing.md names no script of the TypeScript list');
  for (const s of new Set(named)) {
    assert.ok(c.headList(path.posix.dirname(s)).includes(s), `${s} is not committed`);
  }
  states(releasing, 'docs/releasing.md', /typescript/i, /signature/i);
});

test('trusted AC-14: docs/releasing.md says to run the scripts on Linux or macOS, and in WSL on Windows', () => {
  states(doc('docs/releasing.md'), 'docs/releasing.md', /WSL/, /Linux/, /macOS/);
});

test('trusted AC-15: docs/checks.md describes the genuine TypeScript releases, trusted tools, mypy\'s tier and the go settings', () => {
  const checks = doc('docs/checks.md');
  states(checks, 'TypeScript: the listed releases', /typescript/i, /4\.0/, /\b6\.0/);
  states(checks, 'TypeScript: the fix', /typescript/i, /(changed|byte|hash|genuine|patched)/i, /npm ci/);
  states(checks, 'trusted tools: where they may lie', /PATH/, /\.venv|node_modules\/\.bin/, /worktree|working tree|repository/i);
  states(checks, 'mypy runs in the full tier only', /mypy/, /full/i, /only|not run/i);
  states(checks, 'the go settings', /GOCACHEPROG/, /GOROOT/, /\bCC\b/);
  assert.match(checks, /go env -u/);
  states(checks, 'build-info files', /tsBuildInfoFile|build-info|tsbuildinfo/i);
});

test('trusted AC-15: docs/hooks.md describes what a hook runs, the launcher\'s folders and what is not covered', () => {
  const hooks = doc('docs/hooks.md');
  states(hooks, 'the launcher\'s folders', /\/usr\/bin/, /\/run\/current-system\/sw\/bin/, /\/mingw64\/bin/);
  states(hooks, 'trusted tools', /PATH/, /worktree/i, /git/);
  const all = `${hooks}\n\n${doc('docs/checks.md')}\n\n${doc('docs/design.md')}`;
  states(all, 'the limit of version-manager shims', /asdf/i, /shim|path:/i);
});

test('trusted AC-15: docs/configuration.md says that mypy runs in the full tier', () => {
  states(doc('docs/configuration.md'), 'docs/configuration.md', /typeCheck/, /mypy/, /full/i);
});

test('trusted AC-15: docs/design.md describes the private compiler copy and the trusted tools', () => {
  const design = doc('docs/design.md');
  states(design, 'docs/design.md', /typescript/i, /hash/i, /copy/i);
  states(design, 'docs/design.md', /PATH/, /agent/i, /trusted/i);
});

test('trusted AC-15: the changelog\'s newest section lists the breaking changes', () => {
  const latest = doc('CHANGELOG.md').split(/^## /m)[1];
  assert.match(latest, /^### Breaking/m);
  const breaking = latest.split(/^### Breaking/m)[1].split(/^### /m)[0];
  states(breaking, 'tools found only in .venv or node_modules/.bin', /\.venv/, /node_modules\/\.bin/);
  states(breaking, 'patched compilers', /typescript/i, /patched|changed|modified/i);
  states(breaking, 'no reuse of the build-info file', /tsBuildInfoFile|build-info|tsbuildinfo/i);
  states(breaking, 'mypy in the full tier', /mypy/, /full/i);
});
