// The reply composer writes <u>…</u> for underline and <br> for a line break
// inside a table cell. Markdown keeps raw HTML off, so turn exactly these
// tags into underline and break nodes. Other HTML is left untouched.
type MdNode = {
  type: string;
  value?: string;
  children?: MdNode[];
  data?: { hName?: string };
};

const BREAK_RE = /^<br\s*\/?>$/i;

function convertChildren(children: MdNode[]): MdNode[] {
  const result: MdNode[] = [];
  for (let index = 0; index < children.length; index++) {
    const node = children[index];
    if (node.type === 'html' && BREAK_RE.test(node.value ?? '')) {
      result.push({ type: 'break' });
      continue;
    }
    if (node.type === 'html' && node.value?.toLowerCase() === '<u>') {
      const close = children.findIndex((candidate, at) => at > index && candidate.type === 'html' && candidate.value?.toLowerCase() === '</u>');
      if (close > index) {
        result.push({ type: 'composerUnderline', data: { hName: 'u' }, children: convertChildren(children.slice(index + 1, close)) });
        index = close;
        continue;
      }
    }
    if (node.children) node.children = convertChildren(node.children);
    result.push(node);
  }
  return result;
}

/** remark plugin: render the composer's <u> and <br> tags. */
export function remarkComposerHtml() {
  return (tree: MdNode) => {
    if (tree.children) tree.children = convertChildren(tree.children);
  };
}
