// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { expect, it, vi } from 'vitest'
import { docsCommentService } from '@/lib/services/docsCommentService'
import { docsService } from '@/lib/services/docsService'
import { queryKeys } from '@/lib/queryKeys'
import { useDocsDocumentComments, useDocsReferences } from '../useDocs'

vi.mock('@/lib/services/docsCommentService', () => ({
  docsCommentService: { list: vi.fn(async (_ws: string, _type: string, id: string) => ({
    data: [{ comment: { id } }], error: null,
  })) },
}))
vi.mock('@/lib/services/docsService', () => ({
  docsService: { listReferences: vi.fn(async (_ws: string, id: string) => ({
    data: { items: [{ id }] }, error: null,
  })) },
}))

it('loads comments per document, fetches references only on open and retains edits across document updates', async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  const client = new QueryClient({ defaultOptions: { queries: { staleTime: 30_000 } } })
  const container = document.createElement('div')
  const root = createRoot(container)
  function Panels({ id, open }: { id: string; open: boolean }) {
    const { data: comments } = useDocsDocumentComments('ws', id)
    const { data: references } = useDocsReferences('ws', id, open)
    return <span>{comments?.[0]?.comment.id}/{references?.[0]?.id}</span>
  }
  async function render(id: string, open = false) {
    await act(async () => root.render(
      <QueryClientProvider client={client}><Panels id={id} open={open} /></QueryClientProvider>,
    ))
    // Read the latest snapshots after the query promises have resolved.
    act(() => root.render(
      <QueryClientProvider client={client}><Panels id={id} open={open} /></QueryClientProvider>,
    ))
  }
  try {
    await render('')
    expect(docsCommentService.list).not.toHaveBeenCalled()
    await render('a')
    expect(container.textContent).toBe('a/')
    expect(docsService.listReferences).not.toHaveBeenCalled()

    await render('a', true)
    expect(container.textContent).toBe('a/a')
    await render('a')
    await act(async () => {
      client.setQueryData(queryKeys.docs.comments('ws', 'a'), [{ comment: { id: 'edited' } }])
      await client.invalidateQueries({ queryKey: queryKeys.docs.document('ws', 'a') })
    })
    await render('a', true)
    expect(container.textContent).toBe('edited/a')
    expect(docsService.listReferences).toHaveBeenCalledTimes(2)
    expect(docsCommentService.list).toHaveBeenCalledTimes(1)

    await render('b')
    expect(container.textContent).toBe('b/')
    expect(docsService.listReferences).toHaveBeenCalledTimes(2)
  } finally {
    act(() => root.unmount())
    client.clear()
    vi.unstubAllGlobals()
  }
})
