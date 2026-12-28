// @vitest-environment jsdom
import { TooltipProvider } from '@/components/ui/tooltip'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Editor } from '@tiptap/react'

import { InlineProposalReview } from '../InlineProposalReview'
import type { DocsProposalAnchor } from '../ProposalAnchorExtension'
import { DocsPendingProposalsBanner } from '../proposals/DocsPendingProposalsBanner'
import { ProposalReviewView } from '../proposals/ProposalReviewView'
import type { DocsChangeProposal, DocsBlock } from '@/lib/docsTypes'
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
  onAcceptPublish?: (ids: string[], slug?: string) => void,
  initialSlug?: string,
  onDecision = vi.fn(),
  options: Partial<React.ComponentProps<typeof ProposalReviewView>> = {},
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
          {...options}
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
  it('keeps long runs of unchanged rows visible without a filter or fold controls', () => {
    const rows = Array.from({ length: 12 }, (_, i) => [String(i), 'Original ' + i])
    const view = renderView(
      proposal({ base_content: table(rows), content: table([...rows, ['new', 'Added']]) }),
    )
    expect(view.querySelectorAll('tbody tr')).toHaveLength(13)
    expect(view.textContent).not.toMatch(/Changes only|unchanged rows/i)
  })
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
    expect(view.textContent).toContain('1 cell edited')
    expect(view.textContent).toContain('1 row added')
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
      { index: 1, proposalId: item.id },
    )
    act(() => view.querySelector<HTMLButtonElement>('[aria-label^="Reject row b"]')!.click())
    expect(decide).toHaveBeenCalledWith(
      { action: 'reject', kind: 'add', before: [1], after: [1] },
      { index: 0, proposalId: item.id },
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
      { index: 1, proposalId: item.id },
    )
  })
})

describe('Article review', () => {
  const paragraph = (text: string) => ({ type: 'paragraph', content: [{ type: 'text', text }] })
  const block = (id: string, content: ReturnType<typeof paragraph> | ReturnType<typeof table>) =>
    ({ id, revision: 1, content, type: content.type }) as DocsBlock
  const before = proposal({
    id: 'first',
    block_id: 'a',
    revision: 1,
    summary: 'Fix the title',
    base_content: paragraph('Old'),
    content: paragraph('Updated'),
  })
  const after = proposal({
    id: 'second',
    block_id: 'b',
    revision: 1,
    summary: 'Correct the table',
    base_content: table([['x', 'Original']]),
    content: table([
      ['x', 'Revised'],
      ['y', 'New row'],
    ]),
  })
  const blocks = [
    block('a', paragraph('Old')),
    block('middle', paragraph('Keep this context')),
    block('b', table([['x', 'Original']])),
  ]
  const pendingProposals = [after, before]
  function button(view: HTMLElement, label: string) {
    return [...view.querySelectorAll('button')].find((el) => el.textContent === label)!
  }
  it('keeps context in article order and maps jump, individual and bulk decisions to the correct IDs', () => {
    const onDecision = vi.fn(),
      onApply = vi.fn(),
      onDiscard = vi.fn()
    const view = renderView(before, undefined, undefined, onDecision, {
      blocks,
      pendingProposals,
      onApply,
      onDiscard,
    })
    expect(
      [...view.querySelectorAll('[data-review-entry]')].map((el) => el.getAttribute('data-review-entry')),
    ).toEqual(['first', 'second'])
    expect(view.querySelector('section')?.textContent).toContain('Keep this context')
    expect(view.querySelectorAll('[data-review-change]')).toHaveLength(3)
    act(() => view.querySelectorAll<HTMLButtonElement>('nav button')[1]!.click())
    expect(view.textContent).toContain('Change 2 of 3')
    expect(document.activeElement?.tagName).toBe('TR')
    act(() => view.querySelector<HTMLButtonElement>('[aria-label="Accept row x"]')!.click())
    expect(onDecision).toHaveBeenCalledWith(
      { kind: 'replace', action: 'accept', before: [1], after: [1] },
      { index: 0, proposalId: 'second' },
    )
    act(() => view.querySelector<HTMLButtonElement>('[aria-label="Reject paragraph 1"]')!.click())
    expect(onDiscard).toHaveBeenCalledWith(['first'])
    act(() => button(view, 'Accept all').click())
    expect(onApply).toHaveBeenCalledWith(['first', 'second'])
    act(() => button(view, 'Reject all').click())
    expect(onDiscard).toHaveBeenLastCalledWith(['first', 'second'])
  })
  it('labels an inserted section with its own heading and keeps the original insertion target', () => {
    const heading = (text: string) => ({ ...paragraph(text), type: 'heading', attrs: { level: 2 } })
    const insert = proposal({
      id: 'insert',
      block_id: 'middle',
      scope: 'insert_after',
      summary: 'Explain how to export the data',
      content: { type: 'doc', content: [heading('Export data'), paragraph('Choose Export.')] },
    })
    const view = renderView(before, undefined, undefined, vi.fn(), {
      blocks: [block('start', heading('Import data')), ...blocks],
      pendingProposals: [insert, before],
    })
    const sections = view.querySelectorAll<HTMLButtonElement>('nav button')
    expect(sections[0]!.textContent).toContain('Import data')
    expect(sections[1]!.textContent).toContain('Export data')
    expect(sections[1]!.textContent).not.toContain('Import data')
    expect(sections[1]!.textContent).not.toContain('Edit ·')
    act(() => sections[1]!.click())
    expect(document.activeElement?.textContent).toContain('Export data')
    expect(sections[1]!.textContent).toContain(insert.summary)
    expect(view.textContent).toContain('Change 2 of 3')
  })

  it('credits a shared flow once across agents and separate runs, keeping each timestamp', () => {
    const flow = { id: 'help-sync', name: 'Help sync' }
    const first = { ...before, flow, agent_id: 'a', mcp_client_name: 'Example client' }
    const second = { ...after, flow, agent_id: 'b', created_at: '2026-12-11T00:05:00Z' }
    const view = renderView(first, undefined, undefined, vi.fn(), {
      blocks,
      pendingProposals: [first, second],
      authorNames: new Map([
        ['a', 'First assistant'],
        ['b', 'Second assistant'],
      ]),
    })
    const sidebar = view.querySelector('aside')!
    expect(sidebar.querySelectorAll('a')).toHaveLength(1)
    const link = sidebar.querySelector('a')!
    expect(link.href).toContain('show_rule=help-sync')
    expect(link.textContent).toBe('Flow Help sync')
    expect(link.querySelector('.sr-only')).toBeNull()
    expect(sidebar.textContent).not.toMatch(/assistant|Example client/)
    expect([...sidebar.querySelectorAll('time')].map((time) => time.dateTime)).toEqual([
      first.created_at,
      second.created_at,
    ])
  })

  it('keeps flow links visible and discloses supporting sources without changing the selected edit', () => {
    const item = {
      ...after,
      flow: { id: 'sync', name: 'Documentation sync' },
      agent_id: 'flow-agent',
      sources: [
        { type: 'document' as const, label: 'Same article', id: after.document_id },
        { type: 'document' as const, label: 'Related article', id: 'other-doc' },
        { type: 'url' as const, label: 'Reference notes' },
      ],
    }
    const view = renderView(before, undefined, undefined, vi.fn(), {
      blocks,
      pendingProposals: [before, item],
      authorNames: new Map([
        ['agent-1', 'Editor'],
        ['flow-agent', 'Flow assistant'],
      ]),
    })
    const sidebar = view.querySelector('aside')!
    expect(sidebar.querySelector('header')?.textContent).toContain('3 total')
    expect(sidebar.querySelector('footer')?.textContent).not.toContain('remaining')
    expect(sidebar.querySelector('a')?.href).toContain('show_rule=sync')
    expect(sidebar.querySelector('a')?.textContent).toBe('Flow Documentation sync')
    expect(sidebar.textContent).not.toContain('Same article')
    const disclosure = sidebar.querySelector<HTMLButtonElement>('nav button[aria-expanded]')!
    expect(disclosure.textContent).toContain('2 sources')
    const sources = document.getElementById(disclosure.getAttribute('aria-controls')!)!
    expect(sources.hidden).toBe(true)
    act(() => disclosure.click())
    expect(disclosure.getAttribute('aria-expanded')).toBe('true')
    expect(sources.hidden).toBe(false)
    expect(sidebar.textContent).toContain('Editor')
    expect(sidebar.textContent).not.toContain('Flow assistant')
    expect(sources.querySelector('a')?.pathname).toBe('/w/docs-test/docs/documents/other-doc')
    expect(sources.querySelector('a')?.textContent).toBe('Article Related article')
    expect(sources.textContent).toContain('Reference notes')
    expect(sidebar.querySelector('[aria-current]')?.textContent).toContain(before.summary)
    act(() => disclosure.click())
    expect(sources.hidden).toBe(true)
  })

  it('expands only overflowing descriptions and keeps the description on selected rows', () => {
    const height = vi.spyOn(Element.prototype, 'scrollHeight', 'get').mockImplementation(function (
      this: Element,
    ) {
      return this.textContent === after.summary ? 120 : 0
    })
    try {
      const view = renderView(after, undefined, undefined, vi.fn(), { blocks, pendingProposals })
      const details = view.querySelectorAll<HTMLButtonElement>('nav button[aria-expanded]')
      expect(details).toHaveLength(1)
      const description = document.getElementById(details[0]!.getAttribute('aria-controls')!)!
      expect(description.textContent).toBe(after.summary)
      expect(description.classList.contains('line-clamp-3')).toBe(true)
      act(() => details[0]!.click())
      expect(description.classList.contains('line-clamp-3')).toBe(false)
      expect(description.closest('button')?.getAttribute('aria-current')).toBe('location')
      act(() => details[0]!.click())
      expect(description.classList.contains('line-clamp-3')).toBe(true)
    } finally {
      height.mockRestore()
    }
  })

  it('composes clean previews across additions, updates and deletions', () => {
    const insert = proposal({
      id: 'insert',
      block_id: 'middle',
      scope: 'insert_after',
      content: { type: 'doc', content: [paragraph('Extra paragraph')] },
    })
    const deletion = { ...after, scope: 'delete_block' as const, content: {} }
    const view = renderView(before, undefined, undefined, vi.fn(), {
      blocks,
      pendingProposals: [insert, deletion, before],
    })
    act(() => button(view, 'Proposed').click())
    const body = view.querySelector('section')!
    expect(body.textContent).toContain('UpdatedKeep this contextExtra paragraph')
    expect(body.querySelector('table')).toBeNull()
    act(() => button(view, 'Current').click())
    expect(body.textContent).toContain('OldKeep this context')
    expect(body.textContent).not.toContain('Extra paragraph')
    expect(body.querySelector('table')?.textContent).toContain('Original')
  })
  it('indexes headings even when the changes arrived as a single article replacement', () => {
    const heading = (text: string) => ({ ...paragraph(text), type: 'heading' })
    const doc = (a: string, b: string) => ({
      type: 'doc',
      content: [heading('Getting started'), paragraph(a), heading('Setup'), paragraph(b)],
    })
    const view = renderView(
      proposal({
        scope: 'document',
        base_content: doc('One', 'Two'),
        content: doc('Updated one', 'Updated two'),
      }),
    )
    const links = view.querySelectorAll<HTMLButtonElement>('nav button')
    expect(links).toHaveLength(3)
    expect(links[2]!.textContent).toContain('Setup')
    act(() => links[2]!.click())
    expect(view.textContent).toContain('Change 2 of 2')
    expect(document.activeElement?.textContent).toContain('Updated')
  })
  it('blocks competing changes while retaining independent decisions elsewhere', () => {
    const alternate = { ...before, id: 'alt', summary: 'Other version', content: paragraph('Different') }
    const onDiscard = vi.fn()
    const view = renderView(before, undefined, undefined, vi.fn(), {
      blocks,
      pendingProposals: [...pendingProposals, alternate],
      onDiscard,
    })
    expect(button(view, 'Accept all').disabled).toBe(true)
    expect(button(view, 'Proposed').disabled).toBe(true)
    expect(view.querySelector('[aria-label="Accept row x"]')).toBeTruthy()
    expect(view.querySelector('[aria-label="Accept paragraph 1"]')).toBeNull()
    act(() => button(view, 'Reject this version').click())
    expect(onDiscard).toHaveBeenCalledWith(['alt'])
  })
  it('checks every revision including changes away from the initial selection', () => {
    const view = renderView(before, undefined, undefined, vi.fn(), {
      blocks,
      pendingProposals: [before, { ...after, revision: 9 }],
    })
    expect(button(view, 'Accept all').disabled).toBe(true)
    expect(view.querySelector('[role=alert]')?.textContent).toContain('target block changed')
    expect(view.querySelector('[aria-label="Accept row x"]')).toBeNull()
  })
})

describe('Document review banner', () => {
  function banner(proposals: DocsChangeProposal[], saving = false, canViewActivity = false) {
    const view = document.createElement('div')
    document.body.appendChild(view)
    const root = createRoot(view)
    roots.push(root)
    const review = vi.fn()
    act(() =>
      root.render(
        <DocsPendingProposalsBanner
          proposals={proposals}
          authorNames={new Map([['agent-1', 'Docs assistant']])}
          workspaceSlug="docs-test"
          canViewActivity={canViewActivity}
          saving={saving}
          onReview={review}
        />,
      ),
    )
    return { view, review }
  }

  it('links the originating flow in the editor and review without moving the review selection', () => {
    const item = proposal({ flow: { id: 'rule-1', name: 'Sync docs & FAQs' }, agent_run_id: 'run' })
    const { view, review } = banner([item])
    const link = view.querySelector('a')!
    expect(view.querySelector('p')?.textContent).toBe(item.summary)
    expect(view.textContent?.startsWith(item.summary)).toBe(true)
    expect(link.textContent).toBe('Sync docs & FAQs')
    expect(view.textContent).toContain('Proposed by flow Sync docs & FAQs')
    expect(view.querySelector('time')?.dateTime).toBe(item.created_at)
    expect(link.pathname).toBe('/w/docs-test/automation/flows')
    expect(new URL(link.href).searchParams.get('show_rule')).toBe('rule-1')
    expect(link.target).toBe('_blank')
    expect(renderView(item).querySelector('aside a')?.getAttribute('href')).toBe(link.getAttribute('href'))
    expect(view.textContent).not.toContain('Docs assistant')
    expect(review).not.toHaveBeenCalled()
    view.querySelector('button')!.click()
    expect(review).toHaveBeenCalledTimes(1)
  })

  it('does not credit a single flow for unrelated suggestions or allow review during a save', () => {
    const { view, review } = banner(
      [proposal({}), proposal({ id: 'b', flow: { id: 'flow', name: 'Help Center sync' } })],
      true,
    )
    expect(view.querySelector('p')?.textContent).toBe('Suggested edits')
    expect(view.textContent).toContain('Proposed by flow Help Center sync and other sources')
    expect(view.querySelector('time')).toBeNull()
    expect(view.querySelector('button')!.disabled).toBe(true)
    view.querySelector('button')!.click()
    expect(review).not.toHaveBeenCalled()
  })

  it('distinguishes a client from a cited document and avoids attributing all edits to one citation', () => {
    const item = proposal({
      mcp_client_name: 'Desktop',
      sources: [{ type: 'document', label: 'Keyboard shortcuts', id: 'shortcuts' }],
    })
    expect(banner([item]).view.querySelector('a')?.pathname).toBe('/w/docs-test/docs/documents/shortcuts')
    const { view } = banner([item, proposal({ id: 'b', mcp_client_name: 'Desktop' })])
    expect(view.querySelector('a')).toBeNull()
    expect(view.textContent).toContain('Docs assistant via Desktop')
  })

  it('identifies direct agent suggestions in the notice and sidebar', () => {
    const item = proposal({ agent_id: 'agent-1', agent_run_id: 'run' })
    expect(banner([item]).view.textContent).toContain('Proposed by agent Docs assistant')
    expect(banner([item], false, true).view.textContent).toContain('Proposed by agent Docs assistant')
    const view = renderView(item, undefined, undefined, vi.fn(), {
      authorNames: new Map([['agent-1', 'Docs assistant']]),
    })
    expect(view.querySelector('aside')?.textContent).toContain('Agent Docs assistant')
  })

  it('uses a compact fallback for an empty summary and omits the notice when there are no edits', () => {
    const { view } = banner([proposal({ summary: '   ', flow: { id: 'sync', name: 'Docs sync' } })])
    expect(view.querySelector('p')?.textContent).toBe('Suggested edits')
    expect(view.textContent).toContain('Proposed by flow Docs sync')
    expect(banner([]).view.childElementCount).toBe(0)
  })

  it('only links runs for reviewers with access to activity', () => {
    const item = proposal({ agent_run_id: 'run-a' })
    expect(banner([item]).view.querySelector('a')).toBeNull()
    expect(banner([item], false, true).view.querySelector('a')?.getAttribute('href')).toBe(
      '/w/docs-test/automation/activity?run_id=run-a',
    )
  })

  it.each([
    ['coverage_gap', '/w/docs-test/support/improvements?item=item-1'],
    ['conversation', '/w/docs-test/support/item-1'],
    ['agent_run', '/w/docs-test/automation/activity?run_id=item-1'],
  ] as const)('uses the workspace route for %s sources', (type, href) => {
    const item = proposal({ sources: [{ type, label: 'Source', id: 'item-1' }] })
    expect(banner([item], false, true).view.querySelector('a')?.getAttribute('href')).toBe(href)
  })
})
