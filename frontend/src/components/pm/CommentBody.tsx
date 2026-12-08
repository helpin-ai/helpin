import { useMemo } from 'react'
import DOMPurify from 'dompurify'
import { RichTextMentionContent } from '@/components/pm/RichTextMentionContent'
import { MarkdownMentionContent, type MarkdownMentionContentProps } from './MarkdownMentionContent'

/** Comments may contain rich-editor HTML or Markdown from agents/integrations. */
export function CommentBody({ body, members = [], teams = [], className, variant = 'default' }: MarkdownMentionContentProps) {
  const isHtml = /^\s*<(?:p|div|h[1-6]|ul|ol|li|blockquote|pre|table|img)\b/i.test(body)
  const safeHtml = useMemo(() => isHtml ? DOMPurify.sanitize(body) : '', [body, isHtml])

  if (isHtml) {
    return (
      <RichTextMentionContent
        html={safeHtml}
        members={members}
        teams={teams}
        variant={variant}
        className={`prose prose-sm dark:prose-invert max-w-none ${variant === 'pm' ? '' : 'text-[13px]'} [&_img]:rounded-md [&_img]:max-w-full ${className ?? ''}`}
      />
    )
  }

  return <MarkdownMentionContent body={body} members={members} teams={teams} className={className} variant={variant} />
}
