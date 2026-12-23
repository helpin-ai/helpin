// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import type { DocsCollection } from '@/lib/docsTypes'
import { button, choose, click, fill, setupDocsForm, submit } from './docsFormTestUtils'
import { CreateCollectionDialog } from '../CreateCollectionDialog'

const create = vi.fn()
const update = vi.fn()
const root: DocsCollection = {
  id: 'guides', space_id: 'a', workspace_id: 'ws', parent_collection_id: null,
  depth: 0, name: 'Guides', slug: 'guides', position: 0, sort_key: 'a', icon: 'folder',
  created_by: 'user', created_at: '2026-01-01', updated_at: '2026-01-01',
}
const child = { ...root, id: 'setup', name: 'Setup', depth: 1, parent_collection_id: 'guides' }
const other = { ...root, id: 'news', name: 'News', sort_key: 'b' }
vi.mock('@/hooks/queries', () => ({
  useCreateDocsCollection: (_ws: string, spaceId: string) => ({
    mutateAsync: (data: unknown) => create(spaceId, data), isPending: false,
  }),
  useUpdateDocsCollection: () => ({ mutateAsync: update, isPending: false }),
  useDocsHelpcenterLocales: () => ({}),
  useDocsCollections: () => ({ data: [root, child, other] }),
  useDocsSpaces: () => ({ data: [{ id: 'a', name: 'First' }, { id: 'b', name: 'Second' }] }),
}))
vi.mock('@/hooks/useAutomaticIcon', () => ({
  useAutomaticIcon: ({ onChange }: { onChange: () => void }) => ({ chooseIcon: onChange, stop: vi.fn() }),
}))
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

describe('CreateCollectionDialog', () => {
  const render = setupDocsForm()
  const props = { wsId: 'ws', open: true, onOpenChange: vi.fn() }

  it('keeps the selected parent and draft when spaces refresh, then clears the parent on space change', async () => {
    await render(<CreateCollectionDialog {...props} spaceId="a" defaultParentCollectionId="guides" />)
    fill('#collection-name', 'Notes')
    await render(<CreateCollectionDialog {...props} spaceId="a" defaultParentCollectionId="guides" />)
    expect(button('#parent-collection').textContent).toBe('Guides')
    await choose('#docs-space', 'Second')
    expect(button('#parent-collection').textContent).toBe('Top level')
    await click(submit())
    expect(create).toHaveBeenCalledWith('b', expect.objectContaining({ name: 'Notes', parent_collection_id: undefined }))
  })

  it('allows only top-level parents and preserves the selected parent when saving', async () => {
    await render(<CreateCollectionDialog {...props} />)
    fill('#collection-name', 'Notes')
    await click(button('#parent-collection'))
    expect(document.querySelector('[aria-label="Setup"]')?.getAttribute('aria-disabled')).toBe('true')
    await choose('#parent-collection', 'Guides')
    await click(submit())
    expect(create).toHaveBeenCalledWith('a', expect.objectContaining({ parent_collection_id: 'guides' }))
  })

  it('excludes the edited collection and its children and prevents moving a whole subtree too deep', async () => {
    await render(<CreateCollectionDialog {...props} collection={root} />)
    expect(document.querySelector('#docs-space')).toBeNull()
    await click(button('#parent-collection'))
    expect(document.querySelector('[role="option"][aria-label="Guides"]')).toBeNull()
    expect(document.querySelector('[role="option"][aria-label="Setup"]')).toBeNull()
    expect(document.querySelector('[role="option"][aria-label="News"]')?.getAttribute('aria-disabled')).toBe('true')
    await click(submit())
    expect(update.mock.calls[0][0]).not.toHaveProperty('parent_collection_id')
  })

  it('supports removing an icon and moving an existing child back to the top level', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: true, json: async () => ({ icons: [] }) }))
    await render(<CreateCollectionDialog {...props} collection={child} />)
    await click(button('[aria-label="Change icon"]'))
    const remove = Array.from(document.querySelectorAll('button')).find((item) => item.textContent === 'Remove icon')
    await click(remove!)
    await choose('#parent-collection', 'Top level')
    await click(submit())
    expect(update).toHaveBeenCalledWith(expect.objectContaining({ id: 'setup', icon: '', parent_collection_id: '' }))
  })
})
