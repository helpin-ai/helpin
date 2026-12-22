// @vitest-environment jsdom
import { TooltipProvider } from '@/components/ui/tooltip'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Editor } from '@tiptap/react'

import { InlineProposalReview } from '../InlineProposalReview'
import type { DocsProposalAnchor } from '../ProposalAnchorExtension'
import { ProposalReviewView } from '../proposals/ProposalReviewView'
import type { DocsChangeProposal } from '@/lib/docsTypes'
;(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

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

function renderView(
  item: DocsChangeProposal,
  onAcceptPublish?: (slug?: string) => void,
  initialSlug?: string,
  onDecision = vi.fn(),
): HTMLElement {
  const container = document.createElement('div')
  document.body.appendChild(container)
  const root = createRoot(container)
  act(() => {
    root.render(
      <TooltipProvider>
        <ProposalReviewView
          onDecision={onDecision}
          onAcceptPublish={onAcceptPublish}
          initialSlug={initialSlug}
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
        />
      </TooltipProvider>,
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
  it('opens the exact proposal after autosave and keeps decisions in review', () => {
    const root = createRoot(document.createElement('div'))
    roots.push(root)
    const container = document.createElement('div')
    const editor = {
      commands: {
        setProposalAnchors: (anchors: DocsProposalAnchor[]) =>
          container.replaceChildren(...anchors.map((a) => a.dom)),
      },
    } as unknown as Editor
    const proposals = [proposal({}), proposal({ id: 'other' })]
    const onReview = vi.fn()
    const render = (waitingForSave: boolean) =>
      act(() =>
        root.render(
          <InlineProposalReview
            editor={editor}
            proposals={proposals}
            waitingForSave={waitingForSave}
            onReview={onReview}
          />,
        ),
      )
    render(true)
    const button = container.querySelectorAll('button')[1]!
    button.click()
    expect(onReview).not.toHaveBeenCalled()
    render(false)
    button.click()
    expect(onReview).toHaveBeenCalledWith('other')
  })
})

describe('ProposalReviewView', () => {
  it('shows only the added lines for an insert, keeping the anchor block out of the diff', () => {
    const container = renderView(
      proposal({
        scope: 'insert_after',
        base_markdown: 'Step 2: Click New post.',
        content_markdown: 'Step 2a: Choose the channels.',
      }),
    )
    expect(diffRows(container)).toEqual([{ kind: 'added', text: 'Step 2a: Choose the channels.' }])
  })

  it('shows only the removed lines for a delete', () => {
    const container = renderView(
      proposal({
        scope: 'delete_block',
        base_markdown: 'Note: Use the legacy calendar.',
        content_markdown: '',
      }),
    )
    expect(diffRows(container)).toEqual([{ kind: 'deleted', text: 'Note: Use the legacy calendar.' }])
  })

  it('names the kind of change in plain words', () => {
    const container = renderView(proposal({ scope: 'insert_after', content_markdown: 'New step' }))
    expect(container.textContent).toContain('New blocks')
    expect(container.textContent).not.toContain('insert_after')
  })
})

function table(rows: string[][]) {
  return {
    type: 'table',
    content: [['ID', 'Value'], ...rows].map((row, i) => ({
      type: 'tableRow',
      content: row.map((text) => ({
        type: i ? 'tableCell' : 'tableHeader',
        content: [{ type: 'paragraph', content: [{ type: 'text', text }] }],
      })),
    })),
  }
}
describe('Structured proposal review', () => {
  it('isolates one changed cell and one added row, preserving neighboring rows', () => {
    const view = renderView(
      proposal({
        base_content: table([
          ['a', 'First'],
          ['b', 'Second'],
        ]),
        content: table([
          ['a', 'First'],
          ['c', 'Third'],
          ['b', 'New value'],
        ]),
      }),
    )
    expect(view.textContent).toContain('1 cell edited · 1 row added')
    expect(view.querySelectorAll('tr[data-kind=added]')).toHaveLength(1)
    expect(view.querySelectorAll('td[data-edit]')).toHaveLength(1)
    expect(view.querySelector('del')?.textContent).toBe('Second')
    expect(view.querySelector('ins')?.textContent).toBe('New value')
    const click = (label: string) =>
      act(() =>
        Array.from(view.querySelectorAll('button'))
          .find((b) => b.textContent === label)!
          .click(),
      )
    click('Side by side')
    expect(view.querySelector('td[colspan="2"]')?.textContent).toBe('—')
    click('Proposed')
    expect(view.querySelector('table')?.textContent).not.toContain('Second')
    click('Current')
    expect(view.querySelector('table')?.textContent).not.toContain('Third')
  })
  it('falls back to separate rendered tables for ambiguous identities', () => {
    const view = renderView(
      proposal({
        base_content: table([
          ['a', 'One'],
          ['a', 'Two'],
        ]),
        content: table([['a', 'One']]),
      }),
    )
    expect(view.querySelectorAll('table')).toHaveLength(2)
    expect(view.textContent).toContain('cannot be matched')
  })
  it('shows changed link targets, even when the words match', () => {
    const link = (href: string) => ({
      type: 'paragraph',
      content: [{ type: 'text', text: 'Learn more', marks: [{ type: 'link', attrs: { href } }] }],
    })
    const view = renderView(proposal({ base_content: link('/old'), content: link('/new') }))
    expect(view.querySelector('del')?.textContent).toContain('/old')
    expect(view.querySelector('ins')?.textContent).toContain('/new')
  })
  it('labels real pull requests and renders untrusted URLs as plain labels', () => {
    const view = renderView(
      proposal({
        sources: [
          { type: 'url', label: 'Code', url: 'https://github.com/example/project/pull/42' },
          { type: 'url', label: 'Other', url: 'javascript:void(0)' },
        ],
      }),
    )
    expect(view.querySelectorAll('a')).toHaveLength(1)
    expect(view.querySelector('a')?.textContent).toContain('View PR #42')
  })
  it('blocks legacy whole-document replacements without a verifiable base', () => {
    const view = renderView(proposal({ scope: 'document', base_markdown: 'Old', content_markdown: 'New' }))
    expect(view.querySelector('[role=alert]')?.textContent).toContain('no verified original')
    expect([...view.querySelectorAll('button')].find((b) => b.textContent === 'Accept all')?.disabled).toBe(
      true,
    )
  })
})

describe('Proposal decisions', () => {
  const item = proposal({ scope: 'insert_after', content_markdown: 'New section' })
  it('shows only Accept for editors without publish access and hides the draft explanation', () => {
    const view = renderView(item)
    expect(view.textContent).not.toContain('Accept all & publish')
    expect(view.textContent).not.toContain('draft')
    expect([...view.querySelectorAll('button')].find((b) => b.textContent === 'Accept all')?.disabled).toBe(
      false,
    )
  })

  it('keeps publication behind the split button, without a confirmation dialog', () => {
    const view = renderView(item, vi.fn())
    expect(view.querySelector('[aria-label="More acceptance options"]')).toBeTruthy()
    expect(view.textContent).not.toContain('Accept all & publish')
    act(() => [...view.querySelectorAll('button')].find((b) => b.textContent === 'Accept all')!.click())
    expect(document.querySelector('[role=alertdialog]')).toBeNull()
  })
  it('targets row positions after an insertion and keeps rejection independent', () => {
    const decide = vi.fn()
    const view = renderView(
      proposal({
        base_content: table([['a', 'Original']]),
        content: table([
          ['b', 'New'],
          ['a', 'Edited'],
        ]),
      }),
      undefined,
      undefined,
      decide,
    )
    act(() => view.querySelector<HTMLButtonElement>('[aria-label^="Accept row a"]')!.click())
    expect(decide).toHaveBeenCalledWith(
      { action: 'accept', kind: 'replace', before: [1], after: [2] },
      { index: 1, compact: false },
    )
    act(() => view.querySelector<HTMLButtonElement>('[aria-label^="Reject row b"]')!.click())
    expect(decide).toHaveBeenCalledWith(
      { action: 'reject', kind: 'add', before: [1], after: [1] },
      { index: 0, compact: false },
    )
  })
  it('shows a phrase replacement with one arrow across a shared space', () => {
    const paragraph = (text: string) => ({ type: 'paragraph', content: [{ type: 'text', text }] })
    const view = renderView(
      proposal({
        base_content: paragraph('Press z to snooze.'),
        content: paragraph('Press z for snooze options.'),
      }),
    )
    expect(view.querySelector('del')?.textContent).toBe('to snooze.')
    expect(view.querySelector('ins')?.textContent).toBe('for snooze options.')
  })

  it('can reject an individual paragraph within a multi-block insertion', () => {
    const decide = vi.fn()
    const view = renderView(
      proposal({
        scope: 'insert_after',
        content: {
          type: 'doc',
          content: ['One', 'Two'].map((text) => ({ type: 'paragraph', content: [{ type: 'text', text }] })),
        },
      }),
      undefined,
      undefined,
      decide,
    )
    act(() => view.querySelector<HTMLButtonElement>('[aria-label="Reject paragraph 2"]')!.click())
    expect(decide).toHaveBeenCalledWith(
      { action: 'reject', kind: 'add', before: [0], after: [1] },
      { index: 1, compact: false },
    )
  })
})
