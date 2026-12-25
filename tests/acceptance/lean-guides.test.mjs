// docs/specs/small-model-phase-2.md, AC-7 and AC-8: the section that tells an
// engineer where to look, in both built-in guides (as the engine prints them)
// and in the page for authors of conventions.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as c from './lib/common.mjs';
import * as l from './lib/lean.mjs';

const TITLE = 'Where to look before you write';

const LAYERS = {
  'clean-architecture': ['domain', 'application', 'infrastructure', 'interface', 'use case', 'port', 'adapter'],
  'react-feature-based': ['shared', 'feature'],
};

for (const [name, layers] of Object.entries(LAYERS)) {
  test(`lean AC-7: convention show ${name} has the section, and it names the convention's layers`, () => {
    const r = c.run(c.engine(), ['convention', 'show', name], { cwd: c.makeRepo(c.SHELL_CONFIG) });
    assert.equal(r.status, 0, r.stderr);
    const text = l.section(r.stdout + r.stderr, TITLE);
    assert.ok(text?.trim(), `the guide has no section "${TITLE}"`);
    const named = layers.filter((word) => text.toLowerCase().includes(word));
    assert.ok(named.length >= 2, `the section names no layers to look in:\n${text}`);
  });
}

test('lean AC-8: writing-a-convention.md tells authors to write the section', () => {
  assert.ok(l.committed('docs/conventions/writing-a-convention.md').toLowerCase().includes(TITLE.toLowerCase()), `"${TITLE}" is not mentioned`);
});
