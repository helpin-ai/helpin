/**
 * Lightweight markdown renderer for the chat widget.
 * Zero dependencies. Security model:
 *   1. HTML-escape all text content at the leaf level (prevents XSS via HTML tags)
 *   2. sanitizeUrl() allowlists schemes for links (prevents javascript: injection)
 *   3. All <a> tags get target="_blank" rel="noopener noreferrer"
 */

// ── HTML escaping ──

// The reply composer saves typed angle brackets as &lt; and &gt;. Decode the
// few entities it writes so they show as characters, then escape once.
function decodeComposerEntities(str: string): string {
  return str.replace(/&(lt|gt|amp|quot|#39);/g, (_match, name: string) => (
    { lt: '<', gt: '>', amp: '&', quot: '"', '#39': "'" } as Record<string, string>
  )[name]);
}

function escapeHtml(str: string): string {
  return str
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

// ── URL sanitization ──

const SAFE_URL_RE = /^(https?:|mailto:|tel:|\/|#)/i;

export function sanitizeUrl(url: string): string {
  const trimmed = url.trim();
  if (!trimmed) return '';
  if (trimmed.startsWith('/') || trimmed.startsWith('#')) return trimmed;
  if (SAFE_URL_RE.test(trimmed)) return trimmed;
  return '';
}

// ── Placeholder helpers ──

type PlaceholderMap = Map<string, string>;

let placeholderCounter = 0;

function makePlaceholder(prefix: string): string {
  return `\x00${prefix}_${++placeholderCounter}\x00`;
}

// ── Inline transforms (operates on raw text, escapes at leaf level) ──

const BR_PLACEHOLDER = '\x00BR\x00';
const AUTO_LINK_RE = /(^|[\s(>])((https?:\/\/)[^\s<]+)(?=$|[\s).,!?:;])/gi;

function trimAutoLinkedUrl(url: string): string {
  let trimmed = url;
  while (trimmed) {
    const last = trimmed[trimmed.length - 1];
    if (/[.,!?;:]/.test(last)) {
      trimmed = trimmed.slice(0, -1);
      continue;
    }
    if (last === ')' && (trimmed.match(/\(/g)?.length ?? 0) < (trimmed.match(/\)/g)?.length ?? 0)) {
      trimmed = trimmed.slice(0, -1);
      continue;
    }
    break;
  }
  return trimmed;
}

function insecureLinkIndicator(url: string): string {
  if (!url.toLowerCase().startsWith('http://')) return '';
  return '<span class="helpin-insecure-link-indicator" role="img" aria-label="Not secure" title="Not secure — this link does not use HTTPS."><svg viewBox="0 0 16 16" aria-hidden="true"><circle cx="8" cy="8" r="6.25"></circle><path d="M8 4.5v4M8 11.5h.01"></path></svg></span>';
}

function applyInlineTransforms(raw: string, inlineCodeMap: PlaceholderMap): string {
  // 1. Inline code → placeholders (content is escaped, not processed further)
  let result = raw.replace(/`([^`\n]+?)`/g, (_match, code) => {
    const ph = makePlaceholder('IC');
    inlineCodeMap.set(ph, `<code>${escapeHtml(code)}</code>`);
    return ph;
  });

  // Composer Markdown uses <URL> autolinks. Protect their contents from
  // Markdown formatting and escape both the destination and visible text.
  result = result.replace(/<((?:https?:\/\/|mailto:)[^\s<>]+)>/gi, (_match, url: string) => {
    const safeUrl = escapeHtml(sanitizeUrl(url));
    const ph = makePlaceholder('IC');
    inlineCodeMap.set(ph, `<a href="${safeUrl}" target="_blank" rel="noopener noreferrer">${escapeHtml(url)}</a>${insecureLinkIndicator(safeUrl)}`);
    return ph;
  });

  // Backslash escapes (\*, \[, \~) show the character without formatting it.
  result = result.replace(/\\([!-/:-@[-`{-~])/g, (_match, char: string) => {
    const ph = makePlaceholder('IC');
    inlineCodeMap.set(ph, escapeHtml(char));
    return ph;
  });

  // 2. Escape HTML in remaining text (between placeholders and <br> markers)
  const parts = result.split(/(\x00(?:IC_\d+|BR)\x00)/);
  result = parts.map(part => {
    if (part.startsWith('\x00') && part.endsWith('\x00')) return part;
    return escapeHtml(decodeComposerEntities(part));
  }).join('');

  // 3. Bold+italic nesting: **text *inner*** → <strong>text <em>inner</em></strong>
  result = result.replace(/\*\*([^*]*)\*([^*]+)\*\*\*/g, '<strong>$1<em>$2</em></strong>');

  // 4. Bold: **text**
  result = result.replace(/\*\*(.+?)\*\*/g, '<strong>$1</strong>');

  // 5. Italic: *text* (must run after bold)
  result = result.replace(/(?<!\*)\*(?!\*)(.+?)(?<!\*)\*(?!\*)/g, '<em>$1</em>');

  // 5b. Strikethrough: ~~text~~
  result = result.replace(/~~(?=\S)(.+?)~~/g, '<del>$1</del>');

  // 6a. Images: ![alt](url)
  result = result.replace(/!\[([^\]]*)\]\(([^)]+)\)/g, (_match, alt, url) => {
    const safeUrl = sanitizeUrl(url);
    if (!safeUrl) return escapeHtml(alt);
    return `<img src="${safeUrl}" alt="${escapeHtml(alt)}" class="helpin-inline-image" loading="lazy" />`;
  });

  // 6b. Links: [text](url)
  result = result.replace(/\[([^\]]+)\]\(([^)]+)\)/g, (_match, text, url) => {
    const safeUrl = sanitizeUrl(url);
    return `<a href="${safeUrl}" target="_blank" rel="noopener noreferrer">${text}</a>${insecureLinkIndicator(safeUrl)}`;
  });

  // 6c. Bare URLs: https://example.com
  result = result.replace(AUTO_LINK_RE, (match, prefix, rawUrl) => {
    const trimmedUrl = trimAutoLinkedUrl(rawUrl);
    const suffix = rawUrl.slice(trimmedUrl.length);
    const safeUrl = sanitizeUrl(trimmedUrl);
    if (!safeUrl) return match;
    return `${prefix}<a href="${safeUrl}" target="_blank" rel="noopener noreferrer">${trimmedUrl}</a>${insecureLinkIndicator(safeUrl)}${suffix}`;
  });

  // 7. Restore <br> placeholders
  result = result.split(BR_PLACEHOLDER).join('<br>');

  return result;
}

// ── Block-level processing (operates on raw lines) ──

function isHorizontalRule(line: string): boolean {
  const trimmed = line.trim();
  return /^[-*_]{3,}$/.test(trimmed);
}

function parseTableCells(line: string): string[] {
  const trimmed = line.trim();
  if (!trimmed.includes('|')) return [];

  let parts = trimmed.split(/(?<!\\)\|/);
  if (parts.length < 2) return [];
  if (parts[0]?.trim() === '') parts = parts.slice(1);
  if (parts[parts.length - 1]?.trim() === '') parts = parts.slice(0, -1);

  return parts.map(part => part.trim().replace(/\\\|/g, '|'));
}

function isTableSeparatorLine(line: string, expectedColumns: number): boolean {
  const cells = parseTableCells(line);
  if (cells.length !== expectedColumns || cells.length === 0) return false;
  return cells.every(cell => /^:?-{3,}:?$/.test(cell));
}

const LIST_ITEM_RE = /^(\s*)([-*+]|\d+[.)])\s+(.*)$/;

function leadingSpaces(line: string): number {
  return line.length - line.trimStart().length;
}

// Lists nest by indentation, as the composer writes them ("- a\n  - b").
function renderList(lines: string[], start: number, inlineCodeMap: PlaceholderMap): { html: string; next: number } {
  const first = lines[start].match(LIST_ITEM_RE)!;
  const baseIndent = first[1].length;
  const ordered = /\d/.test(first[2]);
  const items: { text: string; children: string }[] = [];
  let i = start;
  while (i < lines.length) {
    const match = lines[i].match(LIST_ITEM_RE);
    if (!match) {
      // An indented line under an item continues that item's text.
      if (items.length > 0 && lines[i].trim() !== '' && leadingSpaces(lines[i]) > baseIndent && !isHorizontalRule(lines[i])) {
        items[items.length - 1].text += BR_PLACEHOLDER + lines[i].trim();
        i++;
        continue;
      }
      break;
    }
    const indent = match[1].length;
    if (indent < baseIndent) break;
    if (indent > baseIndent && items.length > 0) {
      const nested = renderList(lines, i, inlineCodeMap);
      items[items.length - 1].children += nested.html;
      i = nested.next;
      continue;
    }
    if (/\d/.test(match[2]) !== ordered) break;
    items.push({ text: match[3], children: '' });
    i++;
  }
  const body = items
    .map(item => `<li>${applyInlineTransforms(item.text, inlineCodeMap)}${item.children}</li>`)
    .join('');
  const startNumber = ordered ? parseInt(first[2], 10) : 1;
  const tag = ordered ? 'ol' : 'ul';
  const startAttr = ordered && startNumber !== 1 ? ` start="${startNumber}"` : '';
  return { html: `<${tag}${startAttr}>${body}</${tag}>`, next: i };
}

function processBlocks(lines: string[], inlineCodeMap: PlaceholderMap): string {
  const output: string[] = [];
  let i = 0;

  while (i < lines.length) {
    const line = lines[i];

    // Horizontal rule
    if (isHorizontalRule(line)) {
      output.push('<hr>');
      i++;
      continue;
    }

    // Headings: # through ###
    const headingMatch = line.match(/^(#{1,3})\s+(.+)$/);
    if (headingMatch) {
      const level = headingMatch[1].length + 2; // # → h3, ## → h4, ### → h5
      const content = applyInlineTransforms(headingMatch[2], inlineCodeMap);
      output.push(`<h${level}>${content}</h${level}>`);
      i++;
      continue;
    }

    // GitHub-style tables
    const headerCells = parseTableCells(line);
    if (
      headerCells.length > 0 &&
      i+1 < lines.length &&
      isTableSeparatorLine(lines[i+1], headerCells.length)
    ) {
      const headerHtml = headerCells
        .map(cell => `<th>${applyInlineTransforms(cell, inlineCodeMap)}</th>`)
        .join('');

      i += 2;
      const bodyRows: string[] = [];
      while (i < lines.length) {
        const rowCells = parseTableCells(lines[i]);
        if (rowCells.length !== headerCells.length) break;
        const rowHtml = rowCells
          .map(cell => `<td>${applyInlineTransforms(cell, inlineCodeMap)}</td>`)
          .join('');
        bodyRows.push(`<tr>${rowHtml}</tr>`);
        i++;
      }

      const bodyHtml = bodyRows.length > 0 ? `<tbody>${bodyRows.join('')}</tbody>` : '';
      output.push(`<div class="helpin-table-wrap"><table><thead><tr>${headerHtml}</tr></thead>${bodyHtml}</table></div>`);
      continue;
    }

    // Lists: "- ", "* ", "+ " or "1. " (a space is required, so --- stays a rule)
    if (LIST_ITEM_RE.test(line)) {
      const list = renderList(lines, i, inlineCodeMap);
      output.push(list.html);
      i = list.next;
      continue;
    }

    // Blockquote: >
    if (/^>\s?/.test(line)) {
      const quoteLines: string[] = [];
      while (i < lines.length && /^>\s?/.test(lines[i])) {
        quoteLines.push(lines[i].replace(/^>\s?/, ''));
        i++;
      }
      const content = applyInlineTransforms(quoteLines.join(BR_PLACEHOLDER), inlineCodeMap);
      output.push(`<blockquote>${content}</blockquote>`);
      continue;
    }

    // Empty line — paragraph break
    if (line.trim() === '') {
      i++;
      continue;
    }

    // Paragraph: consecutive non-empty, non-special lines
    const paraLines: string[] = [];
    while (
      i < lines.length &&
      lines[i].trim() !== '' &&
      !isHorizontalRule(lines[i]) &&
      !/^#{1,3}\s+/.test(lines[i]) &&
      !LIST_ITEM_RE.test(lines[i]) &&
      !/^>\s?/.test(lines[i])
    ) {
      paraLines.push(lines[i]);
      i++;
    }
    if (paraLines.length > 0) {
      const content = applyInlineTransforms(paraLines.join(BR_PLACEHOLDER), inlineCodeMap);
      output.push(`<p>${content}</p>`);
    }
  }

  return output.join('');
}

// ── Main entry point ──

export function renderMarkdown(text: string): string {
  if (!text) return '';

  placeholderCounter = 0;

  // Phase 1: Extract fenced code blocks before any processing
  const codeBlockMap: PlaceholderMap = new Map();
  let processed = text.replace(/```(\w*)\n([\s\S]*?)```/g, (_match, lang, code) => {
    const ph = makePlaceholder('CB');
    const langAttr = lang ? ` class="language-${lang}"` : '';
    codeBlockMap.set(ph, `<pre><code${langAttr}>${escapeHtml(code.replace(/\n$/, ''))}</code></pre>`);
    return ph;
  });

  processed = processed.replace(/\\+(\r?\n)/g, '$1');

  // Phase 2: Split into lines, process blocks (block detection on raw text, escaping at leaf level)
  const lines = processed.split('\n');
  const inlineCodeMap: PlaceholderMap = new Map();
  let result = processBlocks(lines, inlineCodeMap);

  // Phase 3: Restore placeholders
  for (const [ph, html] of inlineCodeMap) {
    result = result.replace(ph, html);
  }
  for (const [ph, html] of codeBlockMap) {
    result = result.replace(ph, html);
  }

  return result;
}
