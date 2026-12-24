import { useState } from 'react'
import { useDocsCollections, useDocsSpaces } from '@/hooks/queries'

/** Apply the first available space once. A refetch can reorder spaces while the form is open. */
export function useDocsFormLocation(wsId: string, defaultSpaceId?: string) {
  const { data: spaces = [], isLoading, isError } = useDocsSpaces(wsId)
  const [spaceId, setSpaceId] = useState(defaultSpaceId || spaces[0]?.id || '')
  if (!spaceId && spaces[0]?.id) setSpaceId(spaces[0].id)

  const collections = useDocsCollections(wsId, spaceId)
  const currentSpace = spaces.find((space) => space.id === spaceId)
  return {
    spaceId,
    setSpaceId,
    currentSpace,
    spaceField: { spaces, value: spaceId, loading: isLoading, failed: isError },
    collectionField: {
      spaceId,
      collections: collections.data ?? [],
      loading: collections.isLoading,
      failed: collections.isError,
    },
  }
}
