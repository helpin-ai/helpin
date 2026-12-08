import { useMemo, type ComponentProps } from 'react'
import { fromMarkdown } from 'mdast-util-from-markdown'
import { MarkdownMentionContent } from './MarkdownMentionContent'
import { RichTextMentionContent } from './RichTextMentionContent'

function containsHtml(node: ReturnType<typeof fromMarkdown>['children'][number]): boolean {
  if (node.type === 'html') return /<\/?[a-z]/i.test(node.value.replace(/<!--[\s\S]*?-->/g, ''))
  return 'children' in node && node.children.some(containsHtml)
}

function isHtmlDescription(source: string) {
  if (!source.includes('<')) return false
  // Fast path for editor output. For mixed fragments, distinguish actual tags
  // from tag examples inside Markdown code spans and fenced blocks.
  if (/^<[a-z][\w-]*(?=[\s/>])/i.test(source.trimStart())) return true
  return fromMarkdown(source).children.some(containsHtml)
}

type TaskDescriptionProps = Omit<ComponentProps<typeof RichTextMentionContent>, 'html'> & { content: string }

export function TaskDescriptionContent({ content, ...props }: TaskDescriptionProps) {
  const isHtml = useMemo(() => isHtmlDescription(content), [content])
  if (isHtml) return <RichTextMentionContent html={content} {...props} />

  return <MarkdownMentionContent body={content} skipHtml {...props} />
}
