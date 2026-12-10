// Model output is data. This scans the harness's own source: it can run no
// program, evaluate no code, load no module chosen at run time, and write no
// file. The patterns are assembled from pieces so that this file, which the
// scan covers too, does not match itself.
import assert from "node:assert/strict";
import { test } from "node:test";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const src = fileURLToPath(new URL(".", import.meta.url).href);

function sources(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) return sources(path);
    return entry.name.endsWith(".ts") ? [path] : [];
  });
}

const isTest = (path: string) => path.endsWith(".test.ts") || path.includes("__tests__");
const files = sources(src).map((path) => ({ path, test: isTest(path), text: readFileSync(path, "utf8") }));

const forbiddenModules = ["child" + "_process", "v" + "m", "worker" + "_threads"];
const forbiddenCode: Array<[string, RegExp]> = [
  ["eval", new RegExp("\\bev" + "al\\s*\\(")],
  ["the Function constructor", new RegExp("new\\s+Func" + "tion\\b")],
  ["dynamic import", new RegExp("\\bimp" + "ort\\s*\\(")],
  ["require", new RegExp("\\brequ" + "ire\\s*\\(")],
];

// Only these modules, and only these names from node:fs: reading, never writing.
// node:http and node:https send the requests (transport.ts). openSync opens
// the report a re-score reads (savedfile.ts), with read-only flags only.
const harnessModules = ["node:fs", "node:http", "node:https", "node:path", "node:url"];
const readOnlyFs = ["lstatSync", "readFileSync", "realpathSync", "readdirSync", "openSync", "fstatSync", "readSync", "closeSync", "constants"];
const writeFlags = /\bO_(?:WRONLY|RDWR|CREAT|TRUNC|APPEND|EXCL)\b|openSync\([^)]*,\s*["'`]/;

function imports(text: string): Array<{ names: string; module: string }> {
  const found = [...text.matchAll(/^\s*(?:import|export)\s+(?:type\s+)?([^;()=]*?)\s*from\s*"([^"]+)"/gm)];
  const bare = [...text.matchAll(/^\s*import\s*"([^"]+)"/gm)];
  return [...found.map((m) => ({ names: m[1] ?? "", module: m[2] ?? "" })), ...bare.map((m) => ({ names: "", module: m[1] ?? "" }))];
}

test("the scan sees the harness and its tests", () => {
  const names = files.map((file) => file.path.slice(src.length).replaceAll("\\", "/"));
  for (const name of ["main.ts", "client.ts", "report.ts", "main.test.ts", "__tests__/server.ts"]) assert.ok(names.includes(name), name);
});

test("no source imports a module that runs programs or code", () => {
  for (const file of files) {
    for (const { module } of imports(file.text)) {
      const bare = module.replace(/^node:/, "");
      assert.ok(!forbiddenModules.includes(bare), `${file.path} imports ${module}`);
    }
    for (const [what, pattern] of forbiddenCode) assert.doesNotMatch(file.text, pattern, `${file.path} uses ${what}`);
  }
});

test("the harness imports only node:fs, node:http, node:https, node:path, node:url and its own modules, and reads files only", () => {
  for (const file of files.filter((f) => !f.test)) {
    for (const { names, module } of imports(file.text)) {
      if (module.startsWith("./")) continue;
      assert.ok(harnessModules.includes(module), `${file.path} imports ${module}`);
      if (module !== "node:fs") continue;
      const used = names.replace(/[{}\s]/g, "").split(",").filter((name) => name !== "");
      for (const name of used) assert.ok(readOnlyFs.includes(name), `${file.path} imports ${name} from node:fs`);
    }
  }
});

test("the harness opens files with read-only flags only", () => {
  for (const file of files.filter((f) => !f.test)) assert.doesNotMatch(file.text, writeFlags, file.path);
  const opener = files.find((file) => file.path.endsWith("savedfile.ts"))?.text ?? "";
  assert.match(opener, /const readOnly = constants\.O_RDONLY \| /);
  assert.deepEqual([...opener.matchAll(/openSync\(([^)]*)\)/g)].map((m) => m[1]), ["path, readOnly"]);
  for (const bad of ["constants.O_WRONLY", "O_RDWR", "O_CREAT", 'openSync(path, "w")', "openSync(p, 'a+')"]) assert.match(bad, writeFlags, bad);
});

// Node's fetch has 300 s limits of its own on the headers and the body,
// which --timeout cannot lift (E2E-1): no source, test helpers included,
// sends a request with it.
const fetchCall = new RegExp("\\bfet" + "ch\\s*\\(");

test("no source sends a request with fetch", () => {
  for (const file of files) assert.doesNotMatch(file.text, fetchCall, `${file.path} calls fetch`);
  assert.match("return fet" + "ch(url, init);", fetchCall);
  assert.doesNotMatch("git fetches; recordingTransport(", fetchCall);
});

// An invisible bidi control in the source reorders what a reviewer sees; the
// harness and its tests write them as \u escapes.
const rawBidi = /[\u202a-\u202e\u2066-\u2069]/u;

test("no source holds a raw bidi control", () => {
  for (const file of files) assert.doesNotMatch(file.text, rawBidi, file.path);
});

test("the scan catches what it is meant to", () => {
  const sample = 'import { writeFileSync } from "node:fs";\nimport { spawn } from "node:' + "child" + '_process";\nconst m = await imp' + "ort(name);\n";
  const found = imports(sample);
  assert.deepEqual(found.map((i) => i.module), ["node:fs", "node:" + "child" + "_process"]);
  assert.match(sample, forbiddenCode[2]?.[1] ?? /never/);
  assert.equal(readOnlyFs.includes("writeFileSync"), false);
  for (const code of [0x202a, 0x202e, 0x2066, 0x2069]) assert.match(`x${String.fromCharCode(code)}y`, rawBidi);
  assert.doesNotMatch(`x${String.fromCharCode(0x2029)}${String.fromCharCode(0x2065)}y`, rawBidi);
});
