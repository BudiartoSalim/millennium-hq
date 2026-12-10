// Reads the report a re-score judges. It is a file anyone may hand over (a
// committed baseline, a report from another machine), so it is read only as
// a regular file: lstat refuses a link, a FIFO, a device or a directory; the
// open never follows a link and never waits on a FIFO; and fstat must show
// the very file lstat saw, so a file swapped in between is refused too.
// The read stops at the size cap whatever the file claims.
import { closeSync, constants, fstatSync, lstatSync, openSync, readSync } from "node:fs";
import { ReportError } from "./saved.ts";

/** maxReportBytes caps the report file: far above the 0.4 MB of 14 cases x 3 runs. */
export const maxReportBytes = 64 * 1024 * 1024;

const chunkBytes = 1 << 20;

/** FileStat is what the read needs to know of a file. */
export interface FileStat {
  isFile(): boolean;
  readonly size: number;
  readonly dev: number;
  readonly ino: number;
}

/** ReportFiles is the file system the read goes through; tests pass one that swaps the file. */
export interface ReportFiles {
  lstat(path: string): FileStat | undefined;
  /** Opens read-only, without following a link or waiting on a FIFO. */
  open(path: string): number;
  fstat(fd: number): FileStat;
  read(fd: number, buffer: Uint8Array): number;
  close(fd: number): void;
}

// O_NOFOLLOW and O_NONBLOCK do not exist on Windows, where lstat and the
// fstat comparison still refuse anything but the regular file seen first.
const readOnly = constants.O_RDONLY | (constants.O_NOFOLLOW ?? 0) | (constants.O_NONBLOCK ?? 0);

/** nodeFiles is the real file system. */
export const nodeFiles: ReportFiles = {
  lstat: (path) => lstatSync(path, { throwIfNoEntry: false }),
  open: (path) => openSync(path, readOnly),
  fstat: (fd) => fstatSync(fd),
  read: (fd, buffer) => readSync(fd, buffer, 0, buffer.length, null),
  close: (fd) => closeSync(fd),
};

/** readReportFile reads the report at path as UTF-8, a regular file of at most maxReportBytes. */
export function readReportFile(path: string, files: ReportFiles = nodeFiles): string {
  const seen = files.lstat(path);
  if (seen === undefined) throw new ReportError("no such file");
  checkRegular(seen);
  let fd: number;
  try {
    fd = files.open(path);
  } catch (error) {
    throw new ReportError(`cannot be opened: ${error instanceof Error ? error.message : String(error)}`);
  }
  try {
    const opened = files.fstat(fd);
    checkRegular(opened);
    if (opened.dev !== seen.dev || opened.ino !== seen.ino) throw new ReportError("changed while it was being opened; run the re-score again");
    return readBounded(files, fd);
  } finally {
    files.close(fd);
  }
}

function checkRegular(stat: FileStat): void {
  if (!stat.isFile()) throw new ReportError("not a regular file (links, FIFOs, devices and directories are refused)");
  if (stat.size > maxReportBytes) throw new ReportError(`larger than ${String(maxReportBytes)} bytes`);
}

// readBounded reads in chunks and stops past the cap: a file that grew after
// fstat is refused, never read to its end.
function readBounded(files: ReportFiles, fd: number): string {
  const decoder = new TextDecoder("utf-8", { fatal: true });
  const buffer = new Uint8Array(chunkBytes);
  const parts: string[] = [];
  let total = 0;
  for (let read = files.read(fd, buffer); read > 0; read = files.read(fd, buffer)) {
    total += read;
    if (total > maxReportBytes) throw new ReportError(`larger than ${String(maxReportBytes)} bytes`);
    parts.push(decode(() => decoder.decode(buffer.subarray(0, read), { stream: true })));
  }
  parts.push(decode(() => decoder.decode()));
  return parts.join("");
}

function decode(step: () => string): string {
  try {
    return step();
  } catch {
    throw new ReportError("not valid UTF-8");
  }
}
