import { useCallback } from 'react'
import { useRouter } from '@tanstack/react-router'
import type { DocsDocument } from '@/lib/docsTypes'

export function useDocumentNavigation(
  slug: string,
  docId: string,
  doc?: Pick<DocsDocument, 'space_id' | 'collection_id'>,
) {
  const router = useRouter()
  // Review is a shareable view of this article. Back should leave the article
  // regardless of how often the reviewer switched views or resolved edits.
  const setProposalSearchId = useCallback(
    (next: string | null) => {
      if (!slug || !docId) return
      return router.navigate({
        to: '/w/$slug/docs/documents/$docId',
        params: { slug, docId },
        search: (prev) => ({ ...prev, proposal: next ?? undefined }),
        replace: true,
      })
    },
    [router, slug, docId],
  )

  function leaveDocument() {
    if (router.history.canGoBack()) return router.history.back()
    if (!slug) return
    if (!doc?.space_id) return router.navigate({ to: '/w/$slug/docs', params: { slug }, replace: true })
    return router.navigate({
      to: '/w/$slug/docs/spaces/$spaceId',
      params: { slug, spaceId: doc.space_id },
      search: { collection: doc.collection_id || undefined },
      replace: true,
    })
  }

  return { setProposalSearchId, leaveDocument }
}
