// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { expect, it, vi } from 'vitest'
import { queryKeys } from '@/lib/queryKeys'
import { docsService } from '@/lib/services/docsService'
import {
  useArchiveDocsDocument,
  useCreateDocsDocument,
  useDeleteDocsDocument,
  useDocsSpaces,
  useMoveDocsDocument,
  useRestoreDocsDocument,
  useUnarchiveDocsDocument,
} from '../useDocs'

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true })

vi.mock('@/lib/services/docsService', () => {
  const success = async () => ({ data: { id: 'doc' }, error: null })
  return { docsService: {
    listSpaces: vi.fn(async () => ({ data: [], error: null })),
    createDocument: success, moveDocument: success, deleteDocument: success,
    restoreDocument: success, archiveDocument: success, unarchiveDocument: success,
  } }
})

it('marks counts stale after changes without fetching spaces while the picker is closed', async () => {
  const client = new QueryClient({ defaultOptions: { queries: { staleTime: 30_000 } } })
  const spaces = queryKeys.docs.spaces('ws')
  const collections = queryKeys.docs.collections('ws', 'space')
  client.setQueryData(spaces, [])
  client.setQueryData(collections, [])
  let changes: Array<() => Promise<unknown>> = []
  function Harness() {
    useDocsSpaces('ws')
    const create = useCreateDocsDocument('ws')
    const move = useMoveDocsDocument('ws')
    const archive = useArchiveDocsDocument('ws')
    const unarchive = useUnarchiveDocsDocument('ws')
    const remove = useDeleteDocsDocument('ws')
    const restore = useRestoreDocsDocument('ws')
    changes = [
      () => create.mutateAsync({ space_id: 'space', title: 'Guide' }),
      () => move.mutateAsync({ id: 'doc', space_id: 'other' }),
      () => archive.mutateAsync('doc'),
      () => unarchive.mutateAsync('doc'),
      () => remove.mutateAsync('doc'),
      () => restore.mutateAsync('doc'),
    ]
    return null
  }
  const root = createRoot(document.createElement('div'))
  act(() => root.render(<QueryClientProvider client={client}><Harness /></QueryClientProvider>))
  try {
    expect(changes).toHaveLength(6)
    for (const change of changes) {
      await act(async () => {
        client.setQueryData(spaces, [])
        await change()
      })
      expect(client.getQueryState(spaces)?.isInvalidated).toBe(true)
      expect(client.getQueryState(collections)?.isInvalidated).toBe(false)
    }
    expect(docsService.listSpaces).not.toHaveBeenCalled()
  } finally {
    act(() => root.unmount())
    client.clear()
  }
})
