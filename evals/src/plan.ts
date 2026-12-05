// Package plans in the tech-lead skill's block format (step 4):
//
//   Package P1: <name>
//   Spec slice: ...
//   Paths it may change: services/api/internal/domain/**
//   ...
//
// Models decorate it with markdown (headings, bold labels, list markers), so
// the parser looks through the decoration but not past the structure: a
// block starts at a "Package P<n>" line and a field at its label.

/** Plan is one package block: its id and the value of each field found. */
export interface PackageBlock {
  id: string;
  fields: Map<string, string>;
}

const header = /^package\s+(p[0-9]+)\b/i;

/** undecorate drops the markdown in front of a line: headings, quotes, list markers, bold. */
function undecorate(line: string): string {
  return line.replace(/^[\s#>*+-]+/, "").trimEnd();
}

/**
 * labelled reads "Label: value" for one of the field names, with the label
 * possibly in bold or code ("**Label:** value", "`Label`: value").
 */
function labelled(line: string, fieldNames: readonly string[]): { label: string; value: string } | undefined {
  const colon = line.indexOf(":");
  if (colon === -1) return undefined;
  const head = line.slice(0, colon).replace(/[*_`]/g, "").trim().toLowerCase();
  const label = fieldNames.find((name) => name.toLowerCase() === head);
  return label === undefined ? undefined : { label, value: line.slice(colon + 1).replace(/^\s*\*\*/, "") };
}

/** parsePlan splits a reply into package blocks and reads the named fields of each. */
export function parsePlan(content: string, fieldNames: readonly string[]): PackageBlock[] {
  const blocks: PackageBlock[] = [];
  let field: string | undefined;
  for (const raw of content.split(/\r?\n/)) {
    const line = undecorate(raw);
    const start = header.exec(line);
    if (start !== null) {
      blocks.push({ id: (start[1] ?? "").toUpperCase(), fields: new Map() });
      field = undefined;
      continue;
    }
    const block = blocks.at(-1);
    const found = labelled(line, fieldNames);
    field = found?.label ?? field;
    if (block === undefined || field === undefined) continue;
    const value = found === undefined ? line : found.value;
    block.fields.set(field, `${block.fields.get(field) ?? ""} ${value}`.trim());
  }
  return blocks;
}

/**
 * pathPatterns reads the paths of a "Paths it may change" value: the
 * backticked spans when there are any, otherwise the words that look like
 * paths (a '/', a wildcard or a file extension).
 */
export function pathPatterns(value: string): string[] {
  const quoted = [...value.matchAll(/`([^`]+)`/g)].map((match) => match[1] ?? "");
  const words = quoted.length > 0 ? quoted : value.split(/[\s,;]+/);
  return words
    .map((word) => word.trim().replace(/^\.\//, "").replace(/[.,;:)]+$/, "").replace(/^\(/, ""))
    .filter((word) => /[/*]|\.[A-Za-z0-9]+$/.test(word));
}

/**
 * overlaps is conservative: two patterns overlap when the literal part of
 * one, up to its first wildcard, lies within the other's. So `a/**` and
 * `a/b/c.go` overlap, `a/x.go` and `a/y.go` do not, and `a/*.go` and
 * `a/b/**` are taken to overlap although no file matches both.
 */
export function overlaps(a: string, b: string): boolean {
  const left = stem(a);
  const right = stem(b);
  return within(left, right) || within(right, left);
}

function stem(pattern: string): string {
  const wildcard = pattern.search(/[*?[{]/);
  if (wildcard === -1) return pattern.replace(/\/+$/, "");
  const literal = pattern.slice(0, wildcard);
  return literal.slice(0, Math.max(literal.lastIndexOf("/"), 0));
}

function within(path: string, dir: string): boolean {
  return dir === "" || path === dir || path.startsWith(dir + "/");
}
