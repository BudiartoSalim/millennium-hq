// Bounded, checked reads of the files a case names. Cases come from the
// repository, which agents and pull requests write, and what they name is
// sent to the endpoint: a path that reached outside the case directory would
// send that file to whoever runs the endpoint.
import { lstatSync, readFileSync, realpathSync } from "node:fs";
import { join, sep } from "node:path";

/** CaseError is a malformed case: the harness exits 2 before any request. */
export class CaseError extends Error {}

/** A file a case names may be at most this large. */
export const maxFileBytes = 128 * 1024;
/** All the files of one case, case.json included, may be at most this large. */
export const maxCaseBytes = 256 * 1024;

/** Budget counts the bytes one case has read so far. */
export interface Budget {
  used: number;
}

// Relative, '/'-separated, and no segment starting with '.': this rules out
// '..', '.', hidden files, absolute paths, drive letters and backslashes.
const relativePath = /^[A-Za-z0-9_-][A-Za-z0-9._-]*(\/[A-Za-z0-9_-][A-Za-z0-9._-]*)*$/;

const utf8 = new TextDecoder("utf-8", { fatal: true });

/** CheckedFile is a case file that passed every check and may be read. */
export interface CheckedFile {
  name: string;
  path: string;
}

/**
 * checkCaseFile checks a file the case at caseDir names: a plain relative
 * path, a regular file and not a symlink, inside the case directory, and
 * within the file cap and what is left of the case's budget.
 */
export function checkCaseFile(caseDir: string, name: string, budget: Budget): CheckedFile {
  if (!relativePath.test(name)) {
    throw new CaseError(`${name}: a case file must be a relative path of letters, digits, '.', '_' and '-', with no segment starting with '.'`);
  }
  const path = join(caseDir, ...name.split("/"));
  const stat = lstatSync(path, { throwIfNoEntry: false });
  if (stat === undefined) throw new CaseError(`${name}: no such file in the case directory`);
  if (stat.isSymbolicLink() || !stat.isFile()) throw new CaseError(`${name}: not a regular file (symlinks are refused)`);
  if (!realpathSync(path).startsWith(realpathSync(caseDir) + sep)) throw new CaseError(`${name}: resolves outside the case directory`);
  checkSize(name, stat.size);
  budget.used += stat.size;
  if (budget.used > maxCaseBytes) throw new CaseError(`${name}: the case's files together exceed ${String(maxCaseBytes)} bytes`);
  return { name, path };
}

/** readCheckedFile reads a checked file as UTF-8, holding it to the file cap again. */
export function readCheckedFile(file: CheckedFile): string {
  const bytes = readFileSync(file.path);
  // The file may have grown since it was checked.
  checkSize(file.name, bytes.length);
  try {
    return utf8.decode(bytes);
  } catch {
    throw new CaseError(`${file.name}: not valid UTF-8`);
  }
}

function checkSize(name: string, size: number): void {
  if (size > maxFileBytes) throw new CaseError(`${name}: larger than ${String(maxFileBytes)} bytes`);
}
