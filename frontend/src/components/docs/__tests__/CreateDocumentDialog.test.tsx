// @vitest-environment jsdom
import { billingEnabled } from '@edition/config'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { button, choose, click, fill, setupDocsForm, submit } from './docsFormTestUtils'

const testState = vi.hoisted(() => ({
  spaces: [
    { id: 'space-1', name: 'General', icon: '', type: 'internal' },
    { id: 'space-2', name: 'Support', icon: '', type: 'internal' },
  ],
  collections: [
    { id: 'a', name: 'Root', space_id: 'space-1', parent_collection_id: null, position: 0 },
    { id: 'b', name: 'Child', space_id: 'space-1', parent_collection_id: 'a', position: 1 },
  ],
  mutateAsync: vi.fn(),
}))

vi.mock('@/hooks/queries', () => ({
  useCreateDocsDocument: () => ({
    mutateAsync: testState.mutateAsync,
    isPending: false,
  }),
  useDocsSpaces: () => ({
    data: testState.spaces,
  }),
  useDocsCollections: (_ws: string, spaceId: string) => ({
    data: testState.collections.filter((item) => item.space_id === spaceId),
  }),
}))

vi.mock('@edition', () => ({
  UpgradeRequiredDialog: ({
    open,
    onUpgrade,
  }: {
    open: boolean
    onUpgrade?: () => void
  }) => open ? <button type="button" onClick={onUpgrade}>Mock upgrade</button> : null,
}))

vi.mock('sonner', () => ({
  toast: {
    success: vi.fn(),
    error: vi.fn(),
  },
}))

import { CreateDocumentDialog } from '../CreateDocumentDialog'

describe('CreateDocumentDialog', () => {
  const render = setupDocsForm()

  beforeEach(() => {
    testState.mutateAsync.mockResolvedValue({ id: 'doc-1' })
  })

  it('resets to the provided default space when reopened from a selected space context', async () => {
    const props = { wsId: 'ws-1', onOpenChange: vi.fn(), onCreated: vi.fn() }
    await render(<CreateDocumentDialog {...props} open />)
    expect(button('#doc-collection').textContent).toBe('Root')
    fill('#doc-title', 'Discard this')
    await render(<CreateDocumentDialog {...props} open={false} />)
    await render(<CreateDocumentDialog {...props} open defaultSpaceId="space-2" />)
    expect(submit().disabled).toBe(true)
    fill('#doc-title', 'Runbook')
    await click(submit())
    expect(testState.mutateAsync).toHaveBeenCalledWith({
      title: 'Runbook', space_id: 'space-2', collection_id: undefined,
    })
    expect(props.onCreated).toHaveBeenCalledWith('doc-1')
  })

  it('shows a nested location, then clears that collection when changing spaces', async () => {
    await render(<CreateDocumentDialog wsId="ws-1" open defaultSpaceId="space-1" defaultCollectionId="b" onOpenChange={vi.fn()} />)
    expect(button('#doc-collection').title).toBe('Root / Child')
    fill('#doc-title', 'Runbook')
    await choose('#docs-space', 'Support')
    expect(button('#doc-collection').textContent).toBe('Uncategorized')
    await click(submit())
    expect(testState.mutateAsync).toHaveBeenCalledWith({ title: 'Runbook', space_id: 'space-2', collection_id: undefined })
  })

  it('keeps the original destination on a reorder while the document is being drafted', async () => {
    const props = { wsId: 'ws-1', onOpenChange: vi.fn() }
    await render(<CreateDocumentDialog {...props} open />)
    fill('#doc-title', 'Work in progress')
    testState.spaces.reverse()
    testState.collections.reverse()
    try {
      await render(<CreateDocumentDialog {...props} open />)
      expect(button('#docs-space').textContent).toBe('General')
      expect(button('#doc-collection').textContent).toBe('Root')
      await click(submit())
      expect(testState.mutateAsync).toHaveBeenCalledWith({
        title: 'Work in progress', space_id: 'space-1', collection_id: 'a',
      })
    } finally {
      testState.spaces.reverse()
      testState.collections.reverse()
    }
  })

  it('preserves explicit Uncategorized and the title as collections refresh', async () => {
    const props = { wsId: 'ws-1', onOpenChange: vi.fn() }
    await render(<CreateDocumentDialog {...props} open />)
    fill('#doc-title', 'Draft')
    await choose('#doc-collection', 'Uncategorized')
    await render(<CreateDocumentDialog {...props} open />)
    await click(submit())
    expect(testState.mutateAsync).toHaveBeenCalledWith({ title: 'Draft', space_id: 'space-1', collection_id: undefined })
  })

  it.skipIf(!billingEnabled)('closes the document dialog before routing to upgrade billing', async () => {
    const onOpenChange = vi.fn()
    testState.mutateAsync.mockRejectedValueOnce(new Error('Starter includes up to 500 documents'))
    await render(<CreateDocumentDialog wsId="ws-1" open onOpenChange={onOpenChange} />)
    fill('#doc-title', 'Limit check')
    await click(submit())
    expect(document.querySelector<HTMLInputElement>('#doc-title')?.value).toBe('Limit check')
    const upgradeButton = Array.from(document.querySelectorAll('button')).find((item) => item.textContent === 'Mock upgrade')
    expect(upgradeButton).toBeTruthy()
    await click(upgradeButton!)
    expect(onOpenChange).toHaveBeenCalledWith(false)
  })
})
