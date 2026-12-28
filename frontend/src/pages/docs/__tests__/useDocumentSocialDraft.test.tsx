// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { expect, it, vi } from 'vitest'
import type { DocsDocument } from '@/lib/docsTypes'
import { useDocumentSocialDraft } from '../useDocumentSocialDraft'

it('retains local edits across unrelated refreshes and isolates social images by document', () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  const root = createRoot(document.createElement('div'))
  let current!: ReturnType<typeof useDocumentSocialDraft>
  function Harness({ doc }: { doc: DocsDocument }) {
    current = useDocumentSocialDraft(doc)
    return null
  }
  const render = (doc: Partial<DocsDocument>) => act(() => root.render(<Harness doc={doc as DocsDocument} />))
  const article = { id: 'a', hc_og_title: 'Guide' }
  try {
    render(article)
    expect(current.dirty).toBe(false)
    act(() => current.update({ og_title: 'Overview', og_image_alt: 'Diagram' }))
    render({ ...article, title: 'Updated document title' })
    expect(current.draft).toMatchObject({ og_title: 'Overview', og_image_alt: 'Diagram' })
    expect(current.dirty).toBe(true)

    render({ ...article, hc_og_title: 'Overview', hc_og_image_alt: 'Diagram' })
    expect(current.dirty).toBe(false)
    const finishUpload = current.update
    act(() => current.update({ og_description: 'Local edit' }))
    render({ id: 'b', hc_og_title: 'Overview', hc_og_image_alt: 'Diagram' })
    act(() => finishUpload({ og_image_url: '/image-for-a' }))
    expect(current.draft).toEqual({ og_title: 'Overview', og_description: '', og_image_url: '', og_image_alt: 'Diagram' })
    expect(current.dirty).toBe(false)
  } finally {
    act(() => root.unmount())
    vi.unstubAllGlobals()
  }
})
