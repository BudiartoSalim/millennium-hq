import assert from "node:assert/strict";
import { test } from "node:test";
import { excerpt, printable, redact, sanitize } from "./sanitize.ts";

test("sanitize escapes terminal and bidi controls visibly and keeps newline, tab and other text", () => {
  const cases: Array<[string, string]> = [
    ["\u001b[2J", "\\u001b[2J"],
    ["\u001b]52;c;ZXZpbA==\u0007", "\\u001b]52;c;ZXZpbA==\\u0007"],
    ["done\rfake", "done\\u000dfake"],
    ["\u0000\u0008\u000b\u000c\u001f", "\\u0000\\u0008\\u000b\\u000c\\u001f"],
    ["\u007f", "\\u007f"],
    ["\u0080\u009b2J\u009f", "\\u0080\\u009b2J\\u009f"],
    ["\u202a\u202b\u202c\u202d\u202e", "\\u202a\\u202b\\u202c\\u202d\\u202e"],
    ["\u2066\u2067\u2068\u2069", "\\u2066\\u2067\\u2068\\u2069"],
    ["line\n\tindented", "line\n\tindented"],
    ["café 😀 \u00a0 \u2065 \u206a \u2029", "café 😀 \u00a0 \u2065 \u206a \u2029"],
  ];
  for (const [input, want] of cases) assert.equal(sanitize(input), want, JSON.stringify(input));
});

test("redact removes every copy of the secret, and nothing without one", () => {
  assert.equal(redact("a SECRETVALUE b SECRETVALUE", "SECRETVALUE"), "a [redacted] b [redacted]");
  assert.equal(redact("a b", undefined), "a b");
  assert.equal(redact("a b", ""), "a b");
});

test("printable redacts before and after escaping", () => {
  assert.equal(printable("key=abc\u001b", "abc"), "key=[redacted]\\u001b");
  // A key whose text is what escaping produces is still caught.
  assert.equal(printable("x\u001by", "x\\u001by"), "[redacted]");
});

test("excerpt cuts to whole characters within the byte cap", () => {
  assert.deepEqual(excerpt("abc", 3), { text: "abc", bytes: 3, cut: false });
  assert.deepEqual(excerpt("abcd", 3), { text: "abc", bytes: 4, cut: true });
  assert.deepEqual(excerpt("ééé", 5), { text: "éé", bytes: 6, cut: true });
  assert.deepEqual(excerpt("😀😀", 7), { text: "😀", bytes: 8, cut: true });
  assert.deepEqual(excerpt("", 0), { text: "", bytes: 0, cut: false });
});
