import { useCallback, useState } from 'react'
import type { DocsDocument, UpdateDocsHelpcenterArticleMetadataRequest } from '@/lib/docsTypes'

type SocialFields = Required<UpdateDocsHelpcenterArticleMetadataRequest>

function sameFields(a: SocialFields, b: SocialFields) {
  return a.og_title === b.og_title && a.og_description === b.og_description
    && a.og_image_url === b.og_image_url && a.og_image_alt === b.og_image_alt
}

export function useDocumentSocialDraft(doc: DocsDocument | undefined) {
  const id = doc?.id
  const saved: SocialFields = {
    og_title: doc?.hc_og_title ?? '',
    og_description: doc?.hc_og_description ?? '',
    og_image_url: doc?.hc_og_image_url ?? '',
    og_image_alt: doc?.hc_og_image_alt ?? '',
  }
  const [state, setState] = useState({ id, saved, draft: saved })

  // Reset before rendering a different article or new saved metadata. An
  // unrelated document refresh must leave any unsaved social edits intact.
  if (state.id !== id || !sameFields(state.saved, saved)) {
    setState({ id, saved, draft: saved })
  }

  const update = useCallback((patch: UpdateDocsHelpcenterArticleMetadataRequest) => {
    // An image upload can finish after the editor has switched documents.
    setState((current) => current.id === id
      ? { ...current, draft: { ...current.draft, ...patch } }
      : current)
  }, [id, setState])

  return { draft: state.draft, update, dirty: !sameFields(state.draft, state.saved) }
}
