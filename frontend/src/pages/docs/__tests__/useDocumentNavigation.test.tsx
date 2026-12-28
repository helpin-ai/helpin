// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterContextProvider,
} from '@tanstack/react-router'
import { expect, it } from 'vitest'
import { useDocumentNavigation } from '../useDocumentNavigation'
;(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

const article = '/w/team/docs/documents/article'
const parent = '/w/team/docs/spaces/space?collection=guides'

async function navigation(initialEntries: string[], doc?: { space_id: string; collection_id?: string }) {
  const history = createMemoryHistory({ initialEntries })
  const root = createRootRoute()
  const routes = ['/w/$slug/docs', '/w/$slug/docs/documents/$docId', '/w/$slug/docs/spaces/$spaceId'].map(
    (path) => createRoute({ getParentRoute: () => root, path }),
  )
  const router = createRouter({ routeTree: root.addChildren(routes), history })
  await router.load()
  let actions!: ReturnType<typeof useDocumentNavigation>
  function BindActions() {
    actions = useDocumentNavigation('team', 'article', doc)
    return null
  }
  const view = createRoot(document.createElement('div'))
  act(() =>
    view.render(
      <RouterContextProvider router={router}>
        <BindActions />
      </RouterContextProvider>,
    ),
  )
  act(() => view.unmount())
  return { history, ...actions }
}

it.each([null, 'second'])(
  'leaves the article in one step after switching review views, ending on %s',
  async (last) => {
    const previous = '/w/team/docs/spaces/space?collection=other'
    const { history, setProposalSearchId, leaveDocument } = await navigation(
      [previous, article + '?from_gap=gap'],
      { space_id: 'space', collection_id: 'guides' },
    )
    await setProposalSearchId('first')
    await setProposalSearchId('one')
    await setProposalSearchId(null)
    await setProposalSearchId(last)
    expect(history.length).toBe(2)
    const search = new URLSearchParams(history.location.search)
    expect(search.get('proposal')).toBe(last)
    expect(search.get('from_gap')).toBe('gap')
    await leaveDocument()
    expect(history.location.href).toBe(previous)
    history.forward()
    expect(history.location.pathname).toBe(article)
    expect(new URLSearchParams(history.location.search).get('proposal')).toBe(last)
  },
)

it.each([
  [{ space_id: 'space', collection_id: 'guides' }, parent],
  [{ space_id: 'space' }, '/w/team/docs/spaces/space'],
  [undefined, '/w/team/docs'],
] as const)('uses the parent destination for a direct review link with document %o', async (doc, target) => {
  const { history, setProposalSearchId, leaveDocument } = await navigation([article + '?proposal=one'], doc)
  await setProposalSearchId(null)
  await leaveDocument()
  expect(history.location.href).toBe(target)
  expect(history.length).toBe(1)
})
