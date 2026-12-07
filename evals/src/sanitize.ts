// What the harness prints comes from places it does not trust: model replies,
// error bodies and status texts from the endpoint, and case files. Printed
// to a terminal, control characters act (clear the screen, write the
// clipboard through OSC 52, overwrite a line with \r) and bidi controls
// reorder what is shown; read by an agent, they hide text. Everything
// printed goes through printable().

// C0 controls except tab (\u0009) and newline (\u000a), DEL, C1 controls, and
// the bidi embedding, override and isolate controls.
const unsafe = /[\u0000-\u0008\u000b-\u001f\u007f-\u009f\u202a-\u202e\u2066-\u2069]/gu;

/** sanitize escapes every unsafe character visibly, as \uXXXX. */
export function sanitize(text: string): string {
  return text.replace(unsafe, (char) => "\\u" + char.charCodeAt(0).toString(16).padStart(4, "0"));
}

/** redact replaces every occurrence of the secret; no secret leaves the text as it is. */
export function redact(text: string, secret: string | undefined): string {
  if (secret === undefined || secret === "") return text;
  return text.split(secret).join("[redacted]");
}

/**
 * printable makes untrusted text safe to print. Redacting again after the
 * escapes keeps a key out even if it was split by characters they rewrote.
 */
export function printable(text: string, secret: string | undefined): string {
  return redact(sanitize(redact(text, secret)), secret);
}

/** Excerpt is the start of a text, cut to a number of UTF-8 bytes on a character boundary. */
export interface Excerpt {
  text: string;
  /** The UTF-8 size of the whole text. */
  bytes: number;
  cut: boolean;
}

const encoder = new TextEncoder();

/** excerpt keeps at most maxBytes of text, never splitting a character. */
export function excerpt(text: string, maxBytes: number): Excerpt {
  const bytes = encoder.encode(text).length;
  if (bytes <= maxBytes) return { text, bytes, cut: false };
  let kept = "";
  let used = 0;
  for (const char of text) {
    const size = encoder.encode(char).length;
    if (used + size > maxBytes) break;
    kept += char;
    used += size;
  }
  return { text: kept, bytes, cut: true };
}
