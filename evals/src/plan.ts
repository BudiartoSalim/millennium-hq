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

// FieldLine is one line of a field: as written, and its undecorated text. The
// rest of a label's own line has an empty raw, which belongs to no list.
interface FieldLine {
  raw: string;
  text: string;
}

/**
 * labelled reads "Label: value" for one of the field names, with the label
 * possibly in bold or code ("**Label:** value", "`Label`: value").
 */
function labelled(line: string, fieldNames: readonly string[]): (FieldLine & { label: string }) | undefined {
  const colon = line.indexOf(":");
  if (colon === -1) return undefined;
  const head = line.slice(0, colon).replace(/[*_`]/g, "").trim().toLowerCase();
  const label = fieldNames.find((name) => name.toLowerCase() === head);
  return label === undefined ? undefined : { label, raw: "", text: line.slice(colon + 1).replace(/^\s*\*\*/, "") };
}

// A field's value runs on over the lines after its label, but not past the
// end of its block: a heading or a thematic break, or a new paragraph that
// is not a list item or indented (a "Parallel plan" paragraph, a closing
// sentence). Prose after the last block is never read as its paths. A label
// or a "Package P<n>" line after the break starts collecting again.
const heading = /^ {0,3}#{1,6}(?:[ \t]|$)/;
const thematicBreak = /^ {0,3}([-*_])(?:[ \t]*\1){2,}[ \t]*$/;
const continuation = /^(?:[ \t]+\S|[ \t]*(?:[-*+]|[0-9]{1,9}[.)])[ \t])/;

function endsField(raw: string, afterBlank: boolean): boolean {
  if (heading.test(raw) || thematicBreak.test(raw)) return true;
  return afterBlank && !continuation.test(raw);
}

// A line that is only "Not yours:" or "Off-limits:", perhaps with a note
// ("Not yours (P2 owns them):"), rules out the list under it. The list's first
// item sets its indentation: it goes on over the items beside that one and
// whatever is indented deeper. Before that item, indent is undefined.
interface RuledOutList {
  indent: number | undefined;
}

const ruledOutHeading = /^(?:not yours|off-limits)(?:\s*\([^()]*\))?:$/i;

const listItem = /^[ \t]*(?:[-*+]|[0-9]{1,9}[.)])[ \t]/;

// ruledOutList returns the list the line opens or belongs to, if any.
function ruledOutList(raw: string, open: RuledOutList | undefined): RuledOutList | undefined {
  if (ruledOutHeading.test(undecorate(raw).replace(/[*_]/g, "").trim())) return { indent: undefined };
  if (open === undefined) return undefined;
  const indent = raw.search(/\S/);
  const isItem = listItem.test(raw);
  if (open.indent === undefined) return isItem ? { indent } : undefined;
  return indent > open.indent || (isItem && indent === open.indent) ? open : undefined;
}

// withoutRuledOutLists reads each line of a ruled-out list as ";", which
// holds no path and ends the heading before it. The heading is read without
// its note, which may name a path.
function withoutRuledOutLists(lines: readonly FieldLine[]): FieldLine[] {
  let list: RuledOutList | undefined;
  return lines.map((line) => {
    list = ruledOutList(line.raw, list);
    if (list === undefined) return line;
    return { raw: line.raw, text: list.indent === undefined ? "Not yours:" : ";" };
  });
}

/**
 * parsePlan splits a reply into package blocks and reads the named fields of
 * each. A field's lines are collected and joined once at the end: joining as
 * they come would copy the value again for every line, quadratic in a field
 * that runs on over a whole reply. The lists under a "Not yours:" or
 * "Off-limits:" line are left out of the paths field.
 */
export function parsePlan(content: string, fieldNames: readonly string[], pathsField?: string): PackageBlock[] {
  const blocks: Array<{ id: string; lines: Map<string, FieldLine[]> }> = [];
  let field: string | undefined;
  let afterBlank = false;
  for (const raw of content.split(/\r?\n/)) {
    if (raw.trim() === "") {
      afterBlank = true;
      continue;
    }
    const line = undecorate(raw);
    const start = header.exec(line);
    if (start !== null) {
      blocks.push({ id: (start[1] ?? "").toUpperCase(), lines: new Map() });
      field = undefined;
    } else {
      const found = labelled(line, fieldNames);
      if (found !== undefined) field = found.label;
      else if (endsField(raw, afterBlank)) field = undefined;
      collect(blocks.at(-1)?.lines, field, found ?? { raw, text: line });
    }
    afterBlank = false;
  }
  const read = (name: string, lines: FieldLine[]) => joinLines(name === pathsField ? withoutRuledOutLists(lines) : lines);
  return blocks.map(({ id, lines }) => ({ id, fields: new Map([...lines].map(([name, values]) => [name, read(name, values)])) }));
}

function collect(lines: Map<string, FieldLine[]> | undefined, field: string | undefined, line: FieldLine): void {
  if (lines === undefined || field === undefined) return;
  const values = lines.get(field) ?? [];
  values.push(line);
  lines.set(field, values);
}

// joinLines joins a field's lines with single spaces, skipping empty ones.
function joinLines(lines: readonly FieldLine[]): string {
  return lines
    .map((line) => line.text)
    .filter((text) => text !== "")
    .join(" ")
    .trim();
}

// abbreviation: single letters each followed by a dot, before any closing
// punctuation the word carries ("e.g.", "i.e.:", "U.S.)").
const abbreviation = /^(?:[A-Za-z]\.)+[,;:)]*$/;

// A list of paths a plan rules out: "Not a.go, b.go or c.go". One path
// follows the next only over a comma, "and" or "or", so a path claimed after
// the list still counts.
const word = "(?!(?:and|or|nor|not|the|is|are)\\b)(?:`[^`]+`|[^\\s,;`()]+)";
const note = "(?:\\s*\\([^()]*\\))?";
const joiner = "(?:\\s*,\\s*(?:(?:and|or|nor)\\s+)?|\\s+(?:and|or|nor)\\s+)(?:not\\s+)?(?:the\\s+)?";
const list = `${word}${note}(?:${joiner}${word}${note})*`;
const pathAhead = "(?=`|[^\\s,;`()]*(?:[/*]|\\.[A-Za-z0-9]))";

// In "a.go, not b.go, c.go" the last path may well be claimed, so "not" rules
// out a whole list only where it opens a sentence or a parenthesis, or
// follows "particular" or a verb. "P2 may not change a.go" is no exclusion.
const openers = [
  "\\b(?:[Oo]ff-limits|[Nn]ot yours):\\**\\s*",
  `(?:\\bNot|\\(not|\\bparticular,? not)\\s+${pathAhead}`,
  "(?<!\\bP[0-9]+ )\\b(?:[Mm]ay|[Mm]ust|[Dd]o|[Dd]oes) (?:not|NOT) (?:change|touch|edit|modify):?\\s+",
];
const exclusions = [
  `(?:${openers.join("|")})${list}`,
  `\\bnot\\s+${pathAhead}${word}(?:\\s+n?or\\s+${word})*`,
  `(?<=^|[.;]\\s|\\()${list}\\s+are\\s+not yours`,
  `(?<![^\\s,;()])${word}\\s*(?:is|:|\\(|[-\u2013\u2014])\\s*not yours`,
].map((pattern) => new RegExp(pattern, "g"));

function withoutExclusions(value: string): string {
  return exclusions.reduce((rest, exclusion) => rest.replace(exclusion, " "), value);
}

/**
 * pathPatterns reads the paths of a "Paths it may change" value, in order:
 * each backticked span, and each word outside them, that looks like a path
 * (a '/', a wildcard or a file extension). Models mix the two formats on one
 * line ("a/**, b.go, `c/d.sql`"), and a path dropped here is an overlap the
 * check misses, so neither format hides the other. A word made only of
 * single letters each followed by a dot ("e.g.", "i.e.") is an abbreviation:
 * with its final dot gone it would end in an "extension", and two packages
 * that both wrote "(e.g. ...)" would overlap at "e.g". A path the value
 * names only to rule it out ("not `routes.go`") is not one of its paths.
 */
export function pathPatterns(value: string): string[] {
  return [...withoutExclusions(value).matchAll(/`([^`]+)`|[^\s,;`]+/g)]
    .map((match) => (match[1] ?? match[0]).trim().replace(/^\.\//, "").replace(/^\(/, ""))
    .filter((word) => !abbreviation.test(word))
    .map((word) => word.replace(/[.,;:)]+$/, ""))
    .filter((word) => /[/*]|\.[A-Za-z0-9]+$/.test(word));
}

/**
 * overlaps is conservative: two patterns overlap when the literal prefix of
 * one (its text up to the first wildcard, or all of it when it has none)
 * starts with the other's. So `a/**` and `a/b/c.go` overlap, `a/x.go` and
 * `a/y.go` do not, `a/export*.go` and `a/reminders*.go` do not, and
 * `a/*.go` and `a/b/**` are taken to overlap although no file matches both.
 * A brace counts as a wildcard too: cutting there only shortens a prefix,
 * which can find more overlaps but never fewer.
 */
export function overlaps(a: string, b: string): boolean {
  const left = literalPrefix(a);
  const right = literalPrefix(b);
  return left.startsWith(right) || right.startsWith(left);
}

function literalPrefix(pattern: string): string {
  const wildcard = pattern.search(/[*?[{]/);
  return wildcard === -1 ? pattern : pattern.slice(0, wildcard);
}
