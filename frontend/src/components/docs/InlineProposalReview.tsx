import { useEffect, useMemo, useState } from 'react'
import { createPortal } from 'react-dom'
import type { Editor as TiptapEditor } from '@tiptap/react'
import { Button } from '@/components/ui/button'
import type { DocsChangeProposal } from '@/lib/docsTypes'
import type { DocsProposalAnchor } from './ProposalAnchorExtension'
import { isBlockScopedProposal } from './proposalPreview'

// Keep the editable article clean. Decisions live in one review surface.
export function InlineProposalReview({
  editor,
  proposals,
  waitingForSave,
  onReview,
}: {
  editor: TiptapEditor | null
  proposals: DocsChangeProposal[]
  waitingForSave: boolean
  onReview: (id: string) => void
}) {
  const [containers] = useState(() => new Map<string, HTMLElement>())
  const anchored = useMemo(
    () =>
      proposals
        .filter((p) => isBlockScopedProposal(p.scope) && p.status === 'pending' && p.block_id?.trim())
        .map((proposal) => {
          const dom = containers.get(proposal.id) ?? document.createElement('div')
          containers.set(proposal.id, dom)
          dom.contentEditable = 'false'
          dom.className = 'docs-proposal-widget'
          const anchor: DocsProposalAnchor = { id: proposal.id, blockId: proposal.block_id!.trim(), dom }
          return { proposal, anchor }
        }),
    [containers, proposals],
  )
  useEffect(() => {
    if (!editor || editor.isDestroyed) return
    if (typeof editor.commands.setProposalAnchors !== 'function') return
    const live = new Set(anchored.map((a) => a.proposal.id))
    for (const id of containers.keys()) if (!live.has(id)) containers.delete(id)
    editor.commands.setProposalAnchors(anchored.map((item) => item.anchor))
  }, [editor, anchored, containers])

  if (!editor || editor.isDestroyed) return null
  return anchored.map(({ proposal, anchor }) =>
    createPortal(
      <Button
        variant="outline"
        size="sm"
        className="my-1 max-w-full text-xs"
        disabled={waitingForSave}
        aria-label={'Review proposal ' + proposal.summary}
        onClick={() => onReview(proposal.id)}
      >
        <span className="shrink-0">{waitingForSave ? 'Saving…' : 'Review change'}</span>
        <span className="truncate text-muted-foreground">{proposal.summary}</span>
      </Button>,
      anchor.dom,
      proposal.id,
    ),
  )
}
