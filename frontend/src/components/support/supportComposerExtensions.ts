import { Extension } from '@tiptap/core';
import StarterKit from '@tiptap/starter-kit';
import { Table, TableCell, TableHeader, TableRow } from '@tiptap/extension-table';
import { TableMap } from '@tiptap/pm/tables';
import Text from '@tiptap/extension-text';
import Underline from '@tiptap/extension-underline';
import { Markdown, type MarkdownNodeSpec } from 'tiptap-markdown';

const SupportMarkdownText = Text.extend({
  addStorage() {
    return {
      markdown: {
        serialize(state, node) {
          // tiptap-markdown escapes text inside <autolinks>, where backslashes
          // become literal URL characters. Honor the link serializer's mode.
          const { inAutolink } = state as typeof state & { inAutolink?: boolean };
          const text = (node.text ?? '').replace(/</g, '&lt;').replace(/>/g, '&gt;');
          state.text(text, !inAutolink);
        },
      } satisfies MarkdownNodeSpec,
    };
  },
});

type MarkdownIt = {
  inline: {
    ruler: { before(name: string, rule: string, fn: (state: InlineState, silent: boolean) => boolean): void };
  };
};
type InlineState = { src: string; pos: number; push(type: string, tag: string, nesting: number): { content: string } };

// The only HTML the composer writes: <u> for underline and <br> for a line
// break inside a table cell. Typed angle brackets are saved as &lt; and &gt;,
// so these tags always come from formatting. Raw HTML stays off otherwise.
const COMPOSER_HTML_RE = /^<(?:\/?u|br\s*\/?)>/i;
const composerHtmlParsers = new WeakSet<MarkdownIt>();

function parseComposerHtml(markdownit: MarkdownIt) {
  if (composerHtmlParsers.has(markdownit)) return;
  composerHtmlParsers.add(markdownit);
  markdownit.inline.ruler.before('autolink', 'support_composer_html', (state, silent) => {
    if (state.src.charCodeAt(state.pos) !== 0x3c) return false;
    const match = COMPOSER_HTML_RE.exec(state.src.slice(state.pos));
    if (!match) return false;
    if (!silent) state.push('html_inline', '', 0).content = match[0];
    state.pos += match[0].length;
    return true;
  });
}

const SupportUnderline = Underline.extend({
  addStorage() {
    return {
      markdown: {
        serialize: { open: '<u>', close: '</u>', mixable: true, expelEnclosingWhitespace: true },
        parse: { setup: parseComposerHtml },
      },
    };
  },
});

const alignedSeparator: Record<string, string> = { left: ':---', center: ':---:', right: '---:' };

const SupportMarkdownTable = Table.extend({
  addStorage() {
    return {
      markdown: {
        serialize(state, table) {
          // The default serializer emits "[table]" for headerless or multi-block cells.
          // Use the first row for GFM headers and keep each cell on a single line.
          const { serializer } = (this.editor.storage as unknown as {
            markdown: { serializer: { serialize(node: typeof table): string } };
          }).markdown;
          const grid = TableMap.get(table);
          const seen = new Set<number>();
          for (let row = 0; row < grid.height; row++) {
            const cells: string[] = [];
            const separators: string[] = [];
            for (let col = 0; col < grid.width; col++) {
              const pos = grid.map[row * grid.width + col];
              const cell = table.nodeAt(pos);
              const markdown = cell && !seen.has(pos) ? serializer.serialize(cell) : '';
              seen.add(pos);
              // GFM cells are one line, so paragraphs and line breaks become <br>.
              cells.push(markdown.trim().replace(/\\?\n+/g, '<br>').replace(/\|/g, '\\|'));
              if (row === 0) separators.push(alignedSeparator[cell?.attrs.align] ?? '---');
            }
            state.write(`| ${cells.join(' | ')} |`);
            state.ensureNewLine();
            if (row === 0) {
              state.write(`| ${separators.join(' | ')} |`);
              state.ensureNewLine();
            }
          }
          state.closeBlock(table);
        },
      } satisfies MarkdownNodeSpec,
    };
  },
});

export function normalizeSupportLinkInput(raw: string): string {
  const value = raw.trim();
  if (value.startsWith('//')) return `https:${value}`;
  if (!value || /^(?:[a-z][a-z0-9+.-]*:|[/?#]|\.\.?\/)/i.test(value)) return value;
  return `https://${value}`;
}

type LinkMatch = { schema: string; url: string };
type Linkifier = { normalize: (match: LinkMatch) => void };

// Markdown paste/draft parsing uses linkify-it, separately from TipTap's links.
const HttpsMarkdownLinks = Extension.create({
  name: 'supportHttpsMarkdownLinks',
  addStorage() {
    const configured = new WeakSet<Linkifier>();
    return {
      markdown: {
        parse: {
          setup({ linkify }: { linkify: Linkifier }) {
            if (configured.has(linkify)) return;
            configured.add(linkify);
            const normalize = linkify.normalize;
            linkify.normalize = (match: LinkMatch) => {
              normalize.call(linkify, match);
              if (!match.schema) match.url = match.url.replace(/^http:\/\//i, 'https://');
            };
          },
        },
      },
    };
  },
});

export function createSupportComposerExtensions() {
  return [
    StarterKit.configure({
      text: false,
      heading: false,
      codeBlock: false,
      underline: false,
      link: {
        openOnClick: false,
        autolink: true,
        linkOnPaste: true,
        defaultProtocol: 'https',
        HTMLAttributes: { target: '_blank', rel: 'noopener noreferrer nofollow' },
      },
    }),
    SupportMarkdownText,
    SupportUnderline,
    SupportMarkdownTable,
    TableRow,
    TableHeader,
    TableCell,
    HttpsMarkdownLinks,
    Markdown.configure({
      html: false,
      linkify: true,
      transformPastedText: true,
      transformCopiedText: true,
    }),
  ];
}
