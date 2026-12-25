// docs/specs/small-model-phase-2.md, AC-21 to AC-23, as far as the installed
// files show them. What the skill makes a model write needs a model.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as c from './lib/common.mjs';
import * as l from './lib/lean.mjs';

const FILE = 'docs/millennium-feedback.md';

test('lean AC-21: the feedback skill is installed, and names docs/millennium-feedback.md', () => {
  const text = l.skill('feedback');
  assert.match(l.frontmatter(text), /^name: feedback$/m);
  assert.match(l.frontmatter(text), /^description: \S/m);
  assert.ok(text.includes(FILE), `the skill does not name ${FILE}`);
});

test('lean AC-21: the skill asks for the cost, the version and a suggestion', () => {
  const text = l.skill('feedback');
  l.says(text, 'the feedback skill', /quality/i, /tokens/i, /version/i, /suggest/i);
});

test('lean AC-21: the user documentation describes the skill', () => {
  const pages = c.headList('docs').filter((f) => f.endsWith('.md'));
  assert.ok(pages.some((f) => l.committed(f).includes(FILE)), `no page of docs/ names ${FILE}`);
});

test('lean AC-22: the skill holds no address and no command that sends', () => {
  const text = l.skill('feedback');
  assert.doesNotMatch(text, /https?:\/\//);
  const code = [...text.matchAll(/```[\s\S]*?```|`[^`\n]+`/g)].map((m) => m[0]).join('\n');
  assert.doesNotMatch(code, /\b(curl|wget|gh|git push|WebFetch)\b/);
});

test('lean AC-22: the skill names source code, secrets and personal data, which entries must not hold', () => {
  const text = l.skill('feedback');
  l.says(text, 'the feedback skill', /code/i, /secret/i, /personal/i);
});

test('lean AC-23: the tech lead uses the skill, and no other agent preloads it', () => {
  l.says(l.skill('tech-lead'), 'the tech-lead skill', /\bfeedback\b/);
  const others = c.headList('plugin/agents').filter((f) => f.endsWith('.md') && !f.endsWith('/tech-lead.md'));
  assert.ok(others.length > 0, 'fixture: no agents found');
  const preload = others.filter((f) => /^\s*- (millennium:)?feedback$/m.test(l.frontmatter(l.committed(f))));
  assert.deepEqual(preload, []);
});
