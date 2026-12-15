// @vitest-environment jsdom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Editor } from '@tiptap/react'

import { InlineProposalReview } from '../InlineProposalReview'
import type { DocsProposalAnchor } from '../ProposalAnchorExtension'
import { ProposalReviewView } from '../proposals/ProposalReviewView'
import type { DocsChangeProposal } from '@/lib/docsTypes'

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

vi.mock('@/components/editor/NwdiagBlock', () => ({ NwdiagBlock: () => null }))
vi.mock('@/components/editor/MermaidBlock', () => ({ MermaidBlock: () => null }))

function proposal(overrides: Partial<DocsChangeProposal>): DocsChangeProposal {
  return {
    id: 'proposal-1',
    workspace_id: 'ws-1',
    document_id: 'doc-1',
    block_id: 'block-1',
    scope: 'block',
    status: 'pending',
    summary: 'Update the article',
    content_markdown: '',
    content: {},
    created_by: 'agent-1',
    created_at: '2026-12-11T00:00:00Z',
    updated_at: '2026-12-11T00:00:00Z',
    ...overrides,
  }
}

function renderView(item: DocsChangeProposal): HTMLElement {
  const container = document.createElement('div')
  document.body.appendChild(container)
  const root = createRoot(container)
  act(() => {
    root.render(
      <ProposalReviewView
        proposal={item}
        authorNames={new Map()}
        pendingProposals={[item]}
        currentText=""
        canEdit
        applying={false}
        discarding={false}
        workspaceSlug="docs-test"
        onBack={vi.fn()}
        onApply={vi.fn()}
        onDiscard={vi.fn()}
        onSelectProposal={vi.fn()}
      />,
    )
  })
  roots.push(root)
  return container
}

/** Reads the rendered diff as { kind, text } rows, using the +/- marker column. */
function diffRows(container: HTMLElement): { kind: string; text: string }[] {
  return Array.from(container.querySelectorAll('.font-mono > div')).map((row) => {
    const [marker, text] = Array.from(row.children).map((cell) => cell.textContent ?? '')
    return { kind: marker === '+' ? 'added' : marker === '-' ? 'deleted' : 'kept', text: text ?? '' }
  })
}

const roots: Root[] = []

afterEach(() => {
  act(() => roots.splice(0).forEach((root) => root.unmount()))
  document.body.innerHTML = ''
})

describe('InlineProposalReview', () => {
  it('blocks acceptance during autosave or another apply while allowing rejection', () => {
    const root = createRoot(document.createElement('div'))
    roots.push(root)
    const container = document.createElement('div')
    const editor = {
      commands: {
        setProposalAnchors: (anchors: DocsProposalAnchor[]) => container.replaceChildren(...anchors.map(a => a.dom)),
      },
    } as unknown as Editor
    const proposals = [proposal({ scope: 'insert_after', content_markdown: 'New step' })]
    const onApply = vi.fn()
    const render = (waitingForSave: boolean, applyingProposalId: string | null = null) => {
      act(() => root.render(
        <InlineProposalReview
          editor={editor}
          proposals={proposals}
          authorNames={new Map()}
          blocks={[]}
          canEdit
          waitingForSave={waitingForSave}
          applyingProposalId={applyingProposalId}
          discardingProposalId={null}
          onApply={onApply}
          onDiscard={vi.fn()}
        />,
      ))
    }

    render(true)
    const accept = container.querySelector<HTMLButtonElement>('[aria-label="Accept proposed change"]')!
    expect(accept.disabled).toBe(true)
    expect(container.querySelector<HTMLButtonElement>('[aria-label="Reject proposed change"]')?.disabled).toBe(false)
    accept.click()
    render(false, 'another-proposal')
    expect(accept.disabled).toBe(true)
    expect(onApply).not.toHaveBeenCalled()
    render(false)
    expect(accept.disabled).toBe(false)
    accept.click()
    expect(onApply).toHaveBeenCalledWith('proposal-1')
  })
})

describe('ProposalReviewView', () => {
  it('shows only the added lines for an insert, keeping the anchor block out of the diff', () => {
    const container = renderView(proposal({
      scope: 'insert_after',
      base_markdown: 'Step 2: Click New post.',
      content_markdown: 'Step 2a: Choose the channels.',
    }))
    expect(diffRows(container)).toEqual([{ kind: 'added', text: 'Step 2a: Choose the channels.' }])
  })

  it('shows only the removed lines for a delete', () => {
    const container = renderView(proposal({
      scope: 'delete_block',
      base_markdown: 'Note: Use the legacy calendar.',
      content_markdown: '',
    }))
    expect(diffRows(container)).toEqual([{ kind: 'deleted', text: 'Note: Use the legacy calendar.' }])
  })

  it('names the kind of change in plain words', () => {
    const container = renderView(proposal({ scope: 'insert_after', content_markdown: 'New step' }))
    expect(container.textContent).toContain('New blocks')
    expect(container.textContent).not.toContain('insert_after')
  })
})
