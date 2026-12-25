// The commands a reply gives to run: the lines of its fenced code blocks.
// This checks replies, it is not a shell parser; docs/evals.md says what it
// does not read.

/** listedCommand returns the first command in the reply's fences that starts with a listed one. */
export function listedCommand(reply: string, listed: readonly string[]): string | undefined {
  const wanted = listed.map(parse);
  return fencedLines(reply)
    .flatMap(commandsOf)
    .find((command) => {
      const given = parse(command);
      return wanted.some((want) => startsWith(given, want));
    });
}

function fencedLines(reply: string): string[] {
  const lines: string[] = [];
  let fence: string | undefined;
  // A report saves a line's carriage return as the text "\u000d".
  for (const raw of reply.split(/(?:\\u000d|\r)?\n/)) {
    const line = raw.trim();
    if (fence === undefined) fence = openingFence(line);
    else if (closes(line, fence)) fence = undefined;
    else lines.push(line);
  }
  return lines;
}

const listMarker = /^(?:[-*+]|[0-9]{1,9}[.)])\s+/;

// A fence may open on a list item's own line. Backticks after the opening
// ones make the line inline code.
function openingFence(line: string): string | undefined {
  const text = line.replace(listMarker, "");
  const opening = /^(?:`{3,}|~{3,})/.exec(text)?.[0];
  return opening === undefined || text.includes("`", opening.length) ? undefined : opening;
}

function closes(line: string, fence: string): boolean {
  return line.length >= fence.length && line === fence.charAt(0).repeat(line.length);
}

function commandsOf(line: string): string[] {
  return line
    .replace(listMarker, "")
    .replace(/^\$\s+/, "")
    .replace(/(?:^|\s)#[^]*/, "")
    .split(/&&|[|;]/)
    .map((command) => command.trim());
}

interface Command {
  plain: string[];
  options: string[];
}

function parse(command: string): Command {
  const words = withoutGitOptions(command.split(/\s+/));
  return { plain: words.filter((word) => !word.startsWith("-")), options: words.filter((word) => word.startsWith("-")) };
}

const gitOptionsWithValue = ["-C", "-c", "--git-dir", "--work-tree"];

// withoutGitOptions drops git's own options, those before the subcommand.
function withoutGitOptions(words: string[]): string[] {
  if (words[0] !== "git") return words;
  let next = 1;
  while (words[next]?.startsWith("-")) next += gitOptionsWithValue.includes(words[next] ?? "") ? 2 : 1;
  return ["git", ...words.slice(next)];
}

// startsWith: the plain words come first and in order; options may stand anywhere.
function startsWith(given: Command, want: Command): boolean {
  return want.plain.every((word, i) => given.plain[i] === word) && want.options.every((option) => given.options.includes(option));
}
