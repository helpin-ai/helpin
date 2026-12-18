// Mirrors model.StripComposerMarkup on the server: chat surfaces get team
// replies without the composer's <u> tags, and with <br> as a space. Code is
// shown as typed, so tags inside code spans and fenced code blocks stay.
const COMPOSER_MARKUP_RE = /<\/?u>|<br\s*\/?>/g;
const FENCE_RE = /^[ \t]*(`{3,}|~{3,})([^\n]*)$/;

function stripTags(text: string): string {
  return text.replace(COMPOSER_MARKUP_RE, (tag) => (tag.startsWith('<br') ? ' ' : ''));
}

function backtickRun(text: string, at: number): number {
  let length = 0;
  while (text[at + length] === '`') length++;
  return length;
}

// Index after the closing run of exactly `run` backticks in the same
// paragraph, or -1.
function codeSpanEnd(text: string, from: number, run: number): number {
  const blank = text.indexOf('\n\n', from);
  const limit = blank < 0 ? text.length : blank;
  for (let i = from; i < limit;) {
    if (text[i] !== '`') { i++; continue; }
    const length = backtickRun(text, i);
    if (length === run) return i + length;
    i += length;
  }
  return -1;
}

// Index after the closing fence of a fence opening at lineStart, or -1.
function fencedCodeEnd(text: string, lineStart: number): number {
  const lineEnd = text.indexOf('\n', lineStart);
  const line = text.slice(lineStart, lineEnd < 0 ? text.length : lineEnd);
  const open = FENCE_RE.exec(line);
  if (!open || (open[1][0] === '`' && open[2].includes('`'))) return -1;
  const fence = open[1];
  let at = lineEnd < 0 ? text.length : lineEnd + 1;
  while (at < text.length) {
    const end = text.indexOf('\n', at);
    const next = end < 0 ? text.length : end + 1;
    const closing = text.slice(at, end < 0 ? text.length : end).trim();
    if (closing.length >= fence.length && closing.split('').every((char) => char === fence[0])) return next;
    at = next;
  }
  return text.length;
}

/** Removes the composer's underline and line-break tags from Markdown. */
export function stripComposerMarkup(markdown: string): string {
  if (!/<\/?u>|<br/.test(markdown)) return markdown;
  let result = '';
  let start = 0;
  let i = 0;
  let lineStart = true;
  const keepCode = (from: number, to: number) => {
    result += stripTags(markdown.slice(start, from)) + markdown.slice(from, to);
    start = to;
    i = to;
  };
  while (i < markdown.length) {
    if (lineStart) {
      const end = fencedCodeEnd(markdown, i);
      if (end >= 0) { keepCode(i, end); continue; }
    }
    const char = markdown[i];
    if (char === '\\' && markdown[i + 1] === '`') {
      i += 2;
      lineStart = false;
      continue;
    }
    if (char === '`') {
      const run = backtickRun(markdown, i);
      const end = codeSpanEnd(markdown, i + run, run);
      if (end >= 0) keepCode(i, end);
      else i += run;
      lineStart = false;
      continue;
    }
    lineStart = char === '\n';
    i++;
  }
  return result + stripTags(markdown.slice(start));
}

/** A team reply as the chat widget receives it. */
export const customerChatContent = stripComposerMarkup;
