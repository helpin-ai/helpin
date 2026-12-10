/** Shape helpers for rendering a change proposal against its current block. */

export type ProposalPreviewKind = 'text' | 'nwdiag' | 'mermaid' | 'image'

export interface ProposalBlockNode {
  type?: string
  attrs?: Record<string, unknown>
  content?: ProposalBlockNode[]
  text?: string
}

/**
 * Block-scoped proposals (replace, insert after, delete) target one block and
 * are reviewed inline at that block. Only document proposals use the full page.
 */
export function isBlockScopedProposal(scope: string): boolean {
  return scope === 'block' || scope === 'insert_after' || scope === 'delete_block'
}

const MARKDOWN_IMAGE_LINE = /^\s*!\[([^\]]*)\]\(\s*<?([^\s>)]+)>?(?:\s+"[^"]*")?\s*\)\s*$/

/**
 * Returns an image node when a markdown diff line is exactly one image, so a
 * text diff can show the picture instead of its markdown.
 */
export function markdownImageLineNode(line: string): ProposalBlockNode | null {
  const match = MARKDOWN_IMAGE_LINE.exec(line)
  if (!match) return null
  return { type: 'image', attrs: { alt: match[1], src: match[2] } }
}

export function asProposalBlockNode(value: unknown): ProposalBlockNode | null {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return null
  return value as ProposalBlockNode
}

export function proposalNodeText(node: ProposalBlockNode | null): string {
  if (!node) return ''
  if (typeof node.text === 'string') return node.text
  return (node.content ?? []).map(proposalNodeText).join('')
}

/**
 * Diagrams and images are compared side by side; everything else gets a
 * textual diff. The proposed node wins when the two disagree, since that is
 * what the block becomes if accepted.
 */
export function proposalPreviewKind(
  current: ProposalBlockNode | null,
  proposed: ProposalBlockNode | null,
): ProposalPreviewKind {
  const type = proposed?.type ?? current?.type
  if (type === 'resizableImage' || type === 'image') return 'image'
  if (type === 'codeBlock') {
    const language = String(proposed?.attrs?.language ?? current?.attrs?.language ?? '').toLowerCase()
    if (language === 'nwdiag') return 'nwdiag'
    if (language === 'mermaid') return 'mermaid'
  }
  return 'text'
}
