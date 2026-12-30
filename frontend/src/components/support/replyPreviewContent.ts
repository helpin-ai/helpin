import { fromMarkdown } from 'mdast-util-from-markdown';

function stripTags(text: string): string {
  return text.replace(/<\/?u>|<br>|<br ?\/>/g, (tag) => (tag.startsWith('<br') ? ' ' : ''));
}

/** Match model.StripComposerMarkup, preserving literal tags in Markdown code. */
export function stripComposerMarkup(markdown: string): string {
  if (!/<\/?u>|<br/.test(markdown)) return markdown;
  if (!/[`~\t]| {4}/.test(markdown)) return stripTags(markdown);

  // Use source offsets so stripping tags never reformats the rest of the draft.
  let start = 0;
  let result = '';
  function visit(node: ReturnType<typeof fromMarkdown>['children'][number]) {
    if (node.type === 'code' || node.type === 'inlineCode') {
      const from = node.position?.start.offset;
      const to = node.position?.end.offset;
      if (from !== undefined && to !== undefined) {
        result += stripTags(markdown.slice(start, from)) + markdown.slice(from, to);
        start = to;
      }
    } else if ('children' in node) {
      node.children.forEach(visit);
    }
  }
  fromMarkdown(markdown).children.forEach(visit);
  return result + stripTags(markdown.slice(start));
}
