import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { MentionText } from '@/components/pm/MentionText'
import type { AssignableMember, WorkspaceTeam } from '@/lib/types'

export interface MarkdownMentionContentProps {
  body: string
  members?: AssignableMember[]
  teams?: Pick<WorkspaceTeam, 'id' | 'name' | 'handle'>[]
  className?: string
  variant?: 'default' | 'pm'
}

interface MarkdownNode {
  type: string
  tagName?: string
  value?: string
  properties?: Record<string, unknown>
  children?: MarkdownNode[]
}

// Let the Markdown parser handle structure and links; resolve mentions only in
// prose, so code stays literal and autolinks cannot become nested anchors.
function rehypeMentions() {
  return function visit(node: MarkdownNode) {
    if (['a', 'code', 'pre'].includes(node.tagName ?? '')) return
    node.children = node.children?.map(child => {
      if (child.type === 'text' && child.value?.includes('@')) {
        return { type: 'element', tagName: 'span', properties: {}, children: [child] }
      }
      visit(child)
      return child
    })
  }
}

export function MarkdownMentionContent({ body, members = [], teams = [], className, variant = 'default', skipHtml }: MarkdownMentionContentProps & { skipHtml?: boolean }) {
  return (
    <div className={`tiptap prose prose-sm dark:prose-invert max-w-none break-words [&_p]:whitespace-pre-line [&_li]:whitespace-pre-line [&_img]:rounded-md [&_img]:max-w-full [&_.task-list-item]:list-none ${variant === 'pm' ? 'pm-rich-text' : 'text-[13px]'} ${className ?? ''}`}>
      <ReactMarkdown
        skipHtml={skipHtml}
        remarkPlugins={[remarkGfm]}
        rehypePlugins={[rehypeMentions]}
        components={{
          span: ({ children }) => <MentionText text={String(children)} members={members} teams={teams} />,
          a: ({ children, href }) => <a href={href} target="_blank" rel="noopener noreferrer">{children}</a>,
          table: ({ children }) => <div className="overflow-x-auto"><table>{children}</table></div>,
        }}
      >
        {body}
      </ReactMarkdown>
    </div>
  )
}
