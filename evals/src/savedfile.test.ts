import assert from "node:assert/strict";
import { test } from "node:test";
import { mkdirSync, symlinkSync, truncateSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { tempDir, writeTree } from "./__tests__/fixtures.ts";
import { ReportError } from "./saved.ts";
import { maxReportBytes, nodeFiles, readReportFile, type FileStat, type ReportFiles } from "./savedfile.ts";

const refused = (message: string) => (error: unknown) => error instanceof ReportError && error.message === message;

test("readReportFile reads a regular file as UTF-8, across chunks", () => {
  const dir = writeTree(tempDir(), { "small.json": '{"a": "café"}', "big.json": "é".repeat(700_000) });
  assert.equal(readReportFile(join(dir, "small.json")), '{"a": "café"}');
  // 1.4 MB of two-byte characters: chunks of 1 MiB split one of them.
  assert.equal(readReportFile(join(dir, "big.json")), "é".repeat(700_000));
});

// SR-1: only a regular file, never through a link, and never one past the cap.
test("readReportFile refuses a link, a directory, a device, a missing file and one past 64 MiB", () => {
  const dir = writeTree(tempDir(), { "report.json": "{}" });
  symlinkSync(join(dir, "report.json"), join(dir, "link.json"));
  mkdirSync(join(dir, "folder.json"));
  writeFileSync(join(dir, "sparse.json"), "");
  truncateSync(join(dir, "sparse.json"), maxReportBytes + 1);
  const notRegular = "not a regular file (links, FIFOs, devices and directories are refused)";
  const cases: Array<[string, string]> = [
    [join(dir, "link.json"), notRegular],
    [join(dir, "folder.json"), notRegular],
    ["/dev/null", notRegular],
    [join(dir, "missing.json"), "no such file"],
    [join(dir, "sparse.json"), `larger than ${String(maxReportBytes)} bytes`],
  ];
  for (const [path, message] of cases) assert.throws(() => readReportFile(path), refused(message), path);
});

test("readReportFile refuses bytes that are not UTF-8", () => {
  const dir = writeTree(tempDir(), { "latin1.json": new Uint8Array([0x7b, 0xe9, 0x7d]) });
  assert.throws(() => readReportFile(join(dir, "latin1.json")), refused("not valid UTF-8"));
});

// fakeFiles is a file system whose lstat and fstat can disagree, as when the
// file is swapped between them, and whose reads can run on past the cap.
function fakeFiles(seen: FileStat, opened: FileStat, chunks: number[] = []): ReportFiles & { closed: number[] } {
  const closed: number[] = [];
  return {
    closed,
    lstat: () => seen,
    open: () => 7,
    fstat: () => opened,
    read: (_fd, buffer) => {
      const size = chunks.shift() ?? 0;
      buffer.fill(0x20, 0, size);
      return size;
    },
    close: (fd) => closed.push(fd),
  };
}

const file = (ino: number, size = 2): FileStat => ({ isFile: () => true, size, dev: 1, ino });
const fifo: FileStat = { isFile: () => false, size: 0, dev: 1, ino: 2 };

test("readReportFile refuses a file swapped after lstat, and always closes what it opened", () => {
  const swapped = fakeFiles(file(1), file(2));
  assert.throws(() => readReportFile("r.json", swapped), refused("changed while it was being opened; run the re-score again"));
  assert.deepEqual(swapped.closed, [7]);
  const fifoNow = fakeFiles(file(1), fifo);
  assert.throws(() => readReportFile("r.json", fifoNow), refused("not a regular file (links, FIFOs, devices and directories are refused)"));
  assert.deepEqual(fifoNow.closed, [7]);
  const grown = fakeFiles(file(1), file(1, maxReportBytes + 1));
  assert.throws(() => readReportFile("r.json", grown), refused(`larger than ${String(maxReportBytes)} bytes`));
  assert.deepEqual(grown.closed, [7]);
});

test("readReportFile stops reading at the cap when the file grows after fstat", () => {
  const megabyte = 1 << 20;
  const chunks = Array.from({ length: 100 }, () => megabyte);
  const endless = fakeFiles(file(1), file(1), chunks);
  assert.throws(() => readReportFile("r.json", endless), refused(`larger than ${String(maxReportBytes)} bytes`));
  // 64 chunks of 1 MiB are the cap exactly; the 65th is past it, and the last read.
  assert.equal(chunks.length, 35);
  assert.deepEqual(endless.closed, [7]);
  assert.equal(readReportFile("r.json", fakeFiles(file(1), file(1), [3, 2])), "     ");
});

test("readReportFile says why a file could not be opened", () => {
  const files: ReportFiles = { ...nodeFiles, lstat: () => file(1), open: () => { throw new Error("ELOOP: too many symbolic links"); } };
  assert.throws(() => readReportFile("r.json", files), refused("cannot be opened: ELOOP: too many symbolic links"));
});
