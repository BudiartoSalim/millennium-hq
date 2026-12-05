import assert from "node:assert/strict";
import { test } from "node:test";
import { mkdirSync, symlinkSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { tempDir, writeTree } from "./__tests__/fixtures.ts";
import { CaseError, checkCaseFile, maxCaseBytes, maxFileBytes, readCheckedFile } from "./files.ts";

function caseDir(): { root: string; dir: string } {
  const root = tempDir();
  const dir = join(root, "case");
  writeTree(dir, { "task.md": "the task", "sub/spec.md": "the spec", ".hidden": "h", "big.md": "x".repeat(maxFileBytes + 1) });
  writeTree(root, { "outside.md": "secret outside" });
  return { root, dir };
}

test("checkCaseFile accepts plain relative paths inside the case and readCheckedFile reads them", () => {
  const { dir } = caseDir();
  const budget = { used: 0 };
  assert.equal(readCheckedFile(checkCaseFile(dir, "task.md", budget)), "the task");
  assert.equal(readCheckedFile(checkCaseFile(dir, "sub/spec.md", budget)), "the spec");
  assert.equal(budget.used, "the task".length + "the spec".length);
});

test("checkCaseFile refuses names that are not plain relative paths", () => {
  const { dir } = caseDir();
  const names = ["../outside.md", "sub/../task.md", "./task.md", "/etc/passwd", "C:/x.md", "sub\\spec.md", ".hidden", "sub//spec.md", "", "a b.md"];
  for (const name of names) {
    assert.throws(() => checkCaseFile(dir, name, { used: 0 }), /must be a relative path/, name);
    assert.throws(() => checkCaseFile(dir, name, { used: 0 }), (error: unknown) => error instanceof CaseError, name);
  }
});

test("checkCaseFile refuses symlinks, directories and missing files", () => {
  const { root, dir } = caseDir();
  symlinkSync(join(root, "outside.md"), join(dir, "out.md"));
  symlinkSync(join(dir, "task.md"), join(dir, "in.md"));
  assert.throws(() => checkCaseFile(dir, "out.md", { used: 0 }), /not a regular file \(symlinks are refused\)/);
  assert.throws(() => checkCaseFile(dir, "in.md", { used: 0 }), /not a regular file/);
  assert.throws(() => checkCaseFile(dir, "sub", { used: 0 }), /not a regular file/);
  assert.throws(() => checkCaseFile(dir, "nothing.md", { used: 0 }), /no such file/);
});

test("checkCaseFile refuses a file reached through a symlinked directory outside the case", () => {
  const { root, dir } = caseDir();
  mkdirSync(join(root, "elsewhere"), { recursive: true });
  writeFileSync(join(root, "elsewhere", "spec.md"), "outside");
  symlinkSync(join(root, "elsewhere"), join(dir, "linked"));
  assert.throws(() => checkCaseFile(dir, "linked/spec.md", { used: 0 }), /resolves outside the case directory/);
});

test("checkCaseFile holds each file and the whole case to their caps", () => {
  const { dir } = caseDir();
  assert.throws(() => checkCaseFile(dir, "big.md", { used: 0 }), new RegExp(`larger than ${String(maxFileBytes)} bytes`));
  assert.throws(() => checkCaseFile(dir, "task.md", { used: maxCaseBytes - 1 }), /files together exceed/);
  const exact = { used: maxCaseBytes - "the task".length };
  checkCaseFile(dir, "task.md", exact);
  assert.equal(exact.used, maxCaseBytes);
});

test("readCheckedFile refuses a file that grew past the cap after its check, and invalid UTF-8", () => {
  const { dir } = caseDir();
  const checked = checkCaseFile(dir, "task.md", { used: 0 });
  writeFileSync(join(dir, "task.md"), "y".repeat(maxFileBytes + 1));
  assert.throws(() => readCheckedFile(checked), /larger than/);
  writeFileSync(join(dir, "task.md"), new Uint8Array([0x61, 0xff, 0x62]));
  assert.throws(() => readCheckedFile(checked), /not valid UTF-8/);
});
