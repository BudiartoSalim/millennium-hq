// Helpers for the lean-*.test.mjs tests (docs/specs/small-model-phase-2.md).
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import * as c from './common.mjs';

export function committed(rel) {
  const text = c.headFile(rel);
  assert.ok(text, `${rel} is not committed`);
  return text;
}

export function skill(name) {
  return committed(`plugin/skills/${name}/SKILL.md`);
}

export function frontmatter(text) {
  const m = /^---\n([\s\S]*?)\n---\n/.exec(text);
  assert.ok(m, 'no frontmatter');
  return m[1];
}

// Asserts that a text matches every pattern, without printing the whole text.
export function says(text, what, ...patterns) {
  assert.deepEqual(patterns.filter((p) => !p.test(text)).map(String), [], `${what} does not match`);
}

// The text under a markdown heading, up to the next one of its level or above.
export function section(text, title) {
  const lines = text.split('\n');
  const level = (l) => /^(#{1,6})\s/.exec(l)?.[1].length ?? 0;
  const start = lines.findIndex((l) => level(l) > 0 && l.replace(/^#+\s+/, '').trim().toLowerCase() === title.toLowerCase());
  if (start < 0) return undefined;
  const length = lines.slice(start + 1).findIndex((l) => level(l) > 0 && level(l) <= level(lines[start]));
  return lines.slice(start + 1, length < 0 ? undefined : start + 1 + length).join('\n');
}

// Has the harness judge each reply through --rescore: the replies go into a
// saved report by way of a run against a fake local endpoint.
export async function rescored(caseName, replies) {
  const live = await c.runCaseWithReplies(caseName, replies);
  assert.ok(live.report, `the run wrote no report (exit ${live.status}):\n${live.stderr}`);
  const file = path.join(c.mkTemp('acc-lean-'), 'report.json');
  fs.writeFileSync(file, JSON.stringify(live.report));
  const r = await c.harness(['--rescore', file, '--format', 'json']);
  assert.equal(r.status, 0, `--rescore failed:\n${r.stderr}`);
  return JSON.parse(r.stdout);
}
