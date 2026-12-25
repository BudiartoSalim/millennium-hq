// docs/specs/small-model-phase-2.md, AC-1 and AC-5: the tech-lead skill as
// users install it.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as l from './lib/lean.mjs';

test('lean AC-1: the tech-lead skill is at most 14,000 characters', () => {
  const length = [...l.skill('tech-lead')].length;
  assert.ok(length <= 14_000, `plugin/skills/tech-lead/SKILL.md has ${length} characters`);
});

// The field names of the skill's package block.
function packageFields() {
  const blocks = l.skill('tech-lead').split(/^\s*```.*$/m).filter((_, i) => i % 2 === 1);
  const block = blocks.find((b) => /^\W*Package P/m.test(b));
  assert.ok(block, 'the skill has no fenced "Package P<n>" block');
  return block.split('\n').map((line) => /^[\s*-]*([A-Z][^:<]*):/.exec(line)?.[1].replaceAll('*', '').trim()).filter(Boolean);
}

test('lean AC-5: a package block has no field for reusable code', () => {
  const fields = packageFields();
  // The harness's package-plan check reads this one, so the block was found.
  assert.ok(fields.includes('Paths it may change'), `fields read: ${fields.join(', ')}`);
  const reuse = fields.filter((f) => /re-?us|existing|already|duplicat|similar|look (in|at|for)|where to look/i.test(f));
  assert.deepEqual(reuse, []);
});
