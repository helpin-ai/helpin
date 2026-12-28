import { useEffect, useState } from 'react'
import { parseHelpinReference } from '@/lib/helpinReferences'
import { automationService } from '@/lib/services/automationService'
import type { ProposalBlockNode } from '../proposalPreview'
/**
 * Resolves an image src that may be a private `helpin://artifacts/<id>`
 * reference into a fetchable URL, mirroring what the image nodeview does.
 */
function useResolvedImageSrc(
  src: string | undefined,
  artifactId: string | undefined,
  workspaceId: string | undefined,
) {
  const reference = parseHelpinReference(src)
  const resolvedArtifactId = artifactId || (reference?.type === 'artifacts' ? reference.id : null)
  const [result, setResult] = useState<{ key: string; url?: string }>()
  const key = workspaceId + '/' + resolvedArtifactId
  useEffect(() => {
    if (!workspaceId || !resolvedArtifactId) return
    let cancelled = false
    void automationService
      .getArtifactContentURL(workspaceId, resolvedArtifactId)
      .then((response) => {
        if (!cancelled) setResult({ key, url: response.error ? undefined : response.data?.url })
      })
      .catch(() => {
        if (!cancelled) setResult({ key })
      })
    return () => {
      cancelled = true
    }
  }, [workspaceId, resolvedArtifactId, key])
  if (!resolvedArtifactId) return { src, failed: !src }
  const current = result?.key === key ? result : undefined
  return { src: current?.url, failed: !workspaceId || (!!current && !current.url) }
}

export function ImagePane({ node, workspaceId }: { node: ProposalBlockNode | null; workspaceId?: string }) {
  const attrs = node?.attrs ?? {}
  const { src, failed } = useResolvedImageSrc(
    typeof attrs.src === 'string' ? attrs.src : undefined,
    typeof attrs.artifactId === 'string' ? attrs.artifactId : undefined,
    workspaceId,
  )
  if (!node) return <p className="text-xs text-muted-foreground">No content</p>
  if (failed || !src) {
    return (
      <p className="text-xs text-muted-foreground">{failed ? 'Preview unavailable' : 'Loading preview…'}</p>
    )
  }
  return (
    <img
      src={src}
      alt={typeof attrs.alt === 'string' ? attrs.alt : ''}
      className="max-h-64 w-full rounded border border-border object-contain"
    />
  )
}
