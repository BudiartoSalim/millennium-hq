// AC-7 (REL-2), SR-7: a workflow runs the engine's tests on Linux for every
// pull request and push to main. Checked by reading the workflow files at
// the head commit (`git show HEAD:...`). Its run on the pull request is
// checked on GitHub, not here.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as c from './lib/common.mjs';

const RELEASE = '.github/workflows/release-code-qc.yml';

// The new workflow: the one at HEAD, other than the release and Windows
// workflows, that runs on ubuntu-24.04 (named test-code-qc-linux.yml in the
// spec's approach; any name is accepted).
function linuxWorkflow() {
  const names = c.headList('.github/workflows').filter((f) => /\.ya?ml$/.test(f));
  const candidates = names
    .filter((f) => f !== RELEASE && !/windows/i.test(f))
    .map((f) => ({ file: f, text: c.headFile(f) }))
    .filter((w) => /runs-on:\s*ubuntu-24\.04/.test(w.text));
  assert.equal(candidates.length, 1, `expected one Linux test workflow at HEAD besides the release workflow, found: ${candidates.map((w) => w.file).join(', ') || 'none'} (workflows: ${names.join(', ')})`);
  return candidates[0];
}

// --- a small reader for the YAML subset workflows use: indentation-based
// blocks, `key: value`, `- ` list items, and `|` block scalars.

function lines(text) {
  return text.split('\n').map((raw, i) => ({ raw, n: i + 1, indent: raw.match(/^ */)[0].length, body: raw.trim() }));
}

// The lines of the block under a top-level or nested key (exclusive).
function blockAfter(ls, index) {
  const base = ls[index].indent;
  const out = [];
  for (let i = index + 1; i < ls.length; i++) {
    const l = ls[i];
    if (l.body === '' || l.body.startsWith('#')) { out.push(l); continue; }
    if (l.indent <= base) break;
    out.push(l);
  }
  return out;
}

function topLevel(ls, key) {
  const i = ls.findIndex((l) => l.indent === 0 && new RegExp(`^${key}:`).test(l.body));
  return i < 0 ? undefined : { line: ls[i], block: blockAfter(ls, i), index: i };
}

// Every `run:` script: its text, inline or as a block scalar.
function runScripts(ls) {
  const out = [];
  ls.forEach((l, i) => {
    const m = l.body.match(/^(?:- )?run:\s*(.*)$/);
    if (!m) return;
    if (/^[|>][-+]?\s*$/.test(m[1])) {
      const indentOfKey = l.indent + (l.body.startsWith('- ') ? 2 : 0);
      const body = [];
      for (let j = i + 1; j < ls.length; j++) {
        if (ls[j].body !== '' && ls[j].indent <= indentOfKey) break;
        body.push(ls[j].raw);
      }
      out.push({ line: l.n, text: body.join('\n') });
    } else {
      out.push({ line: l.n, text: m[1] });
    }
  });
  return out;
}

// Steps of the (single) job, each with its lines.
function steps(ls) {
  const s = ls.findIndex((l) => /^steps:\s*$/.test(l.body));
  assert.ok(s >= 0, 'the job has no steps');
  const block = blockAfter(ls, s);
  const itemIndent = Math.min(...block.filter((l) => l.body.startsWith('- ')).map((l) => l.indent));
  const out = [];
  for (const l of block) {
    if (l.indent === itemIndent && l.body.startsWith('- ')) out.push([]);
    if (out.length) out[out.length - 1].push(l);
  }
  return out.map((sl) => ({ lines: sl, text: sl.map((l) => l.raw).join('\n') }));
}

function noComments(text) {
  return text.split('\n').filter((l) => !l.trim().startsWith('#')).join('\n');
}

test('AC-7 SR-7: the Linux workflow triggers only on pull_request and push to main', () => {
  const w = linuxWorkflow();
  const ls = lines(noComments(w.text));
  const on = topLevel(ls, 'on');
  assert.ok(on, '`on:` is missing');
  const events = on.block.filter((l) => l.body && l.indent === Math.min(...on.block.filter((x) => x.body).map((x) => x.indent))).map((l) => l.body.replace(/:.*$/, ''));
  assert.deepEqual(events.sort(), ['pull_request', 'push'], `events: ${events.join(', ')}`);
  const pushIdx = on.block.findIndex((l) => /^push:/.test(l.body));
  const pushBlock = on.block.slice(pushIdx + 1).filter((l) => l.indent > on.block[pushIdx].indent).map((l) => l.body).join(' ');
  assert.match(pushBlock, /branches:\s*\[\s*["']?main["']?\s*\]|branches:\s*- *["']?main["']?$/, `push is not limited to main: ${pushBlock}`);
  assert.doesNotMatch(pushBlock, /tags|paths/, 'push has more filters than main');
  assert.doesNotMatch(w.text, /pull_request_target|workflow_run|workflow_dispatch|schedule:/);
});

test('AC-7 SR-7: permissions are {} at the top and only contents: read for the job', () => {
  const w = linuxWorkflow();
  const ls = lines(noComments(w.text));
  const top = topLevel(ls, 'permissions');
  assert.ok(top, 'no top-level permissions');
  assert.match(top.line.body, /^permissions:\s*\{\s*\}\s*$/);
  const jobPerms = ls.filter((l) => l.indent > 0 && /^permissions:/.test(l.body));
  assert.equal(jobPerms.length, 1, 'expected exactly one job-level permissions block');
  const i = ls.indexOf(jobPerms[0]);
  const entries = blockAfter(ls, i).filter((l) => l.body);
  assert.deepEqual(entries.map((l) => l.body), ['contents: read']);
  const jobs = topLevel(ls, 'jobs');
  const jobNames = jobs.block.filter((l) => l.body && l.indent === Math.min(...jobs.block.filter((x) => x.body).map((x) => x.indent)));
  assert.equal(jobNames.length, 1, `expected one job, found ${jobNames.map((l) => l.body).join(', ')}`);
});

test('AC-7 SR-7: no uses:, so no third-party actions', () => {
  const w = linuxWorkflow();
  assert.doesNotMatch(noComments(w.text), /^\s*(-\s*)?uses:/m);
});

test('AC-7 SR-7: no ${{ }} inside any run: script; values reach scripts through env', () => {
  const w = linuxWorkflow();
  const scripts = runScripts(lines(w.text));
  assert.ok(scripts.length > 0, 'no run: scripts found');
  for (const s of scripts) assert.ok(!s.text.includes('${{'), `run: script at line ${s.line} holds \${{ }}`);
});

test('AC-7: it runs on ubuntu-24.04, prints git --version, then go vet ./... and go test -count=1 ./... in code-qc/', () => {
  const w = linuxWorkflow();
  const text = noComments(w.text);
  assert.match(text, /runs-on:\s*ubuntu-24\.04\s*$/m);
  const all = runScripts(lines(text)).map((s) => s.text).join('\n');
  const gv = all.indexOf('git --version');
  const vet = all.search(/go vet \.\/\.\.\./);
  const tst = all.search(/go test (-[^\n]*\s)?-count=1(\s[^\n]*)? \.\/\.\.\.|go test -count=1 \.\/\.\.\./);
  assert.ok(gv >= 0, 'git --version is not printed');
  assert.ok(vet >= 0, 'go vet ./... does not run');
  assert.ok(tst >= 0, 'go test -count=1 ./... does not run');
  assert.ok(gv < vet && gv < tst, 'git --version is not printed before the tests');
  const st = steps(lines(text));
  const testSteps = st.filter((s) => /go vet \.\/\.\.\.|go test /.test(s.text));
  for (const s of testSteps) {
    const inCodeQc = /working-directory:\s*\S*code-qc\s*$/m.test(s.text) || /cd \S*code-qc/.test(s.text);
    assert.ok(inCodeQc, `a test step does not run in code-qc/:\n${s.text}`);
  }
});

test('AC-7 SR-7: Go comes from the official tarball over https, checked with sha256sum -c against the release workflow\'s pinned version and hash', () => {
  const w = linuxWorkflow();
  const rel = c.headFile(RELEASE);
  const val = (text, key) => (text.match(new RegExp(`^\\s*${key}:\\s*["']?([^"'\\s]+)`, 'm')) ?? [])[1];
  assert.ok(val(w.text, 'GO_VERSION'), 'GO_VERSION is not set');
  assert.equal(val(w.text, 'GO_VERSION'), val(rel, 'GO_VERSION'), 'GO_VERSION differs from the release workflow');
  assert.equal(val(w.text, 'GO_SHA256'), val(rel, 'GO_SHA256'), 'GO_SHA256 differs from the release workflow');
  const all = runScripts(lines(noComments(w.text))).map((s) => s.text).join('\n');
  assert.match(all, /curl [^\n]*--proto '=https'[^\n]*https:\/\/dl\.google\.com\/go\/\$\{?GO_VERSION\}?\.linux-amd64\.tar\.gz/);
  assert.match(all, /sha256sum -c/);
  assert.match(all, /GO_SHA256/);
});

test('AC-7 SR-7: GOTOOLCHAIN is local and go env GOVERSION is checked equal to GO_VERSION', () => {
  const w = linuxWorkflow();
  const text = noComments(w.text);
  assert.match(text, /^\s*GOTOOLCHAIN:\s*["']?local["']?\s*$/m);
  const all = runScripts(lines(text)).map((s) => s.text).join('\n');
  assert.match(all, /go env GOVERSION/);
  assert.match(all, /"\$\(go env GOVERSION\)"\s*=\s*"\$\{?GO_VERSION\}?"|"\$\{?GO_VERSION\}?"\s*=\s*"\$\(go env GOVERSION\)"/, 'the GOVERSION check is not an equality test with GO_VERSION');
});

test('AC-7 SR-7: the commit is checked out with git as the Windows workflow does; the token is used only there, only through GIT_CONFIG_COUNT', () => {
  const w = linuxWorkflow();
  const text = noComments(w.text);
  const st = steps(lines(text));
  const withToken = st.filter((s) => /github\.token|secrets\.GITHUB_TOKEN/.test(s.text));
  assert.equal(withToken.length, 1, `the token appears in ${withToken.length} steps`);
  const co = withToken[0].text;
  assert.match(co, /SHA:\s*\$\{\{\s*github\.sha\s*\}\}/, 'the step does not fetch github.sha');
  assert.match(co, /git init/);
  assert.match(co, /fetch[^\n]*--depth 1[^\n]*"\$SHA"|fetch[^\n]*"\$SHA"/);
  assert.match(co, /GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=http\.extraHeader/);
  assert.match(co, /checkout[^\n]*FETCH_HEAD/);
  const script = runScripts(lines(co)).map((s) => s.text).join('\n');
  assert.doesNotMatch(script, /git (-C \S+ )?config /, 'the token step writes git config');
  assert.doesNotMatch(script, /remote (add|set-url) [^\n]*(TOKEN|x-access-token|@github)/, 'the token is put in a remote URL');
  assert.doesNotMatch(text, /GITHUB_ENV/, 'the workflow writes GITHUB_ENV');
  assert.doesNotMatch(text, /persist-credentials/);
});

test('AC-7: docs/releasing.md describes the Linux workflow', () => {
  const w = linuxWorkflow();
  const doc = c.headFile('docs/releasing.md') ?? '';
  const base = w.file.split('/').pop();
  assert.ok(doc.includes(base), `docs/releasing.md does not name ${base}`);
  assert.match(doc, /ubuntu-24\.04|Linux/);
});
