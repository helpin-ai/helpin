import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { toast } from 'sonner'
import { UpgradeRequiredDialog } from '@edition'
import {
  getUpgradeRequiredReason,
  type UpgradeRequiredReason,
} from '@edition/errors'
import { GapProposalReview } from '@/components/support/coverage/GapProposalReview'
import { QuietPrimaryAction } from '@/components/design-system/quiet'
import { useDocsCollections, useDocsSpaces } from '@/hooks/queries/useDocs'
import { supportCoverageService as coverage } from '@/lib/services/supportCoverageService'
import { supportImprovementsService } from '@/lib/services/supportImprovementsService'
import { unwrap } from '@/lib/queryUtils'
import type {
  CoverageSuggestionReview,
  SupportCoverageGapDetail,
} from '@/lib/supportCoverageTypes'

export function ImprovementDraft({
  gap,
  wsId,
  slug,
  canEdit,
  onChanged,
}: {
  gap: SupportCoverageGapDetail
  wsId: string
  slug: string
  canEdit: boolean
  onChanged: () => Promise<void>
}) {
  const proposal = gap.suggestions?.find(
    (s) => s.status === 'draft' && s.is_active !== false && !s.superseded_at,
  )
  const articles = gap.related_articles ?? []
  const [destination, setDestination] = useState(articles[0]?.document_id ?? '')
  const [space, setSpace] = useState('')
  const [collection, setCollection] = useState('')
  const [upgrade, setUpgrade] = useState<UpgradeRequiredReason | null>(null)
  const [generating, setGenerating] = useState(false)
  const spaces = useDocsSpaces(canEdit && (proposal || generating) ? wsId : '')
  const spaceId =
    space ||
    proposal?.target_space_id ||
    (spaces.data?.length === 1 ? spaces.data[0].id : '') ||
    ''
  const collections = useDocsCollections(canEdit ? wsId : '', spaceId)
  const changeSpace = (id: string) => {
    setSpace(id)
    setCollection('')
  }
  const failed = (err: unknown) => {
    const message = err instanceof Error ? err.message : String(err)
    const restriction = getUpgradeRequiredReason(message)
    if (restriction) setUpgrade(restriction)
    else toast.error(message || 'Couldn’t save this change. Try again.')
  }
  const prepare = useMutation({
    mutationFn: async () =>
      unwrap(
        destination
          ? await coverage.createArticleUpdate(wsId, gap.id, {
              target_document_id: destination,
            })
          : await coverage.createArticleDraft(wsId, gap.id, {
              target_space_id: spaceId,
            }),
      ),
    onSuccess: onChanged,
    onError: failed,
  })
  const save = useMutation({
    mutationFn: async ({
      id,
      review,
    }: {
      id: string
      review?: CoverageSuggestionReview
    }) => {
      await supportImprovementsService.saveDraft(wsId, id, review)
      toast.success('Draft saved. Track the item in Following.')
      await onChanged()
      const refreshed = await supportImprovementsService.detail(wsId, gap.id)
      return (
        refreshed.suggestions?.find((s) => s.id === id)?.result_document_id ??
        null
      )
    },
    onError: failed,
  })
  const discard = useMutation({
    mutationFn: async (id: string) =>
      unwrap(await coverage.discardSuggestion(wsId, id)),
    onSuccess: onChanged,
    onError: failed,
  })
  if (
    !proposal &&
    (!canEdit ||
      gap.gap_kind !== 'content' ||
      gap.status !== 'open' ||
      ((gap.result_document_id ||
        gap.suggestions?.some(
          (s) => s.status === 'applied' && s.result_document_id,
        )) &&
        !gap.recurrence_reopened))
  )
    return null
  return (
    <>
      {proposal ? (
        <GapProposalReview
          key={proposal.id}
          gap={gap}
          suggestion={proposal}
          wsSlug={slug}
          spaces={spaces.data ?? []}
          collections={collections.data ?? []}
          targetSpaceId={spaceId}
          targetCollectionId={collection}
          canEdit={canEdit && gap.status === 'open'}
          applying={save.isPending || discard.isPending}
          onSpaceChange={changeSpace}
          onCollectionChange={setCollection}
          onApply={(id, review) =>
            save.mutateAsync({ id, review }).catch(() => null)
          }
          onDiscard={(id) => discard.mutate(id)}
        />
      ) : (
        <div className="mb-5">
          {!generating ? (
            <QuietPrimaryAction onClick={() => setGenerating(true)}>
              Prepare a document draft
            </QuietPrimaryAction>
          ) : (
            <form
              className="flex flex-wrap items-end gap-3"
              onSubmit={(e) => {
                e.preventDefault()
                prepare.mutate()
              }}
            >
              {articles.length > 0 && (
                <label className="grid gap-1 text-xs text-muted-foreground">
                  Document
                  <select
                    className="max-w-72 rounded-md border bg-background p-2 text-sm text-foreground"
                    value={destination}
                    onChange={(e) => setDestination(e.target.value)}
                  >
                    {articles.map((a) => (
                      <option key={a.document_id} value={a.document_id}>
                        {a.article_title || 'Related document'}
                      </option>
                    ))}
                    <option value="">Create a new document</option>
                  </select>
                </label>
              )}
              {!destination && (
                <label className="grid gap-1 text-xs text-muted-foreground">
                  Space for the new document
                  <select
                    className="max-w-72 rounded-md border bg-background p-2 text-sm text-foreground"
                    value={spaceId}
                    onChange={(e) => changeSpace(e.target.value)}
                  >
                    <option value="">Choose a space</option>
                    {spaces.data?.map((s) => (
                      <option key={s.id} value={s.id}>
                        {s.name}
                      </option>
                    ))}
                  </select>
                </label>
              )}
              <QuietPrimaryAction
                type="submit"
                disabled={prepare.isPending || (!destination && !spaceId)}
              >
                {prepare.isPending ? 'Preparing draft…' : 'Generate draft'}
              </QuietPrimaryAction>
              {!destination && spaces.isSuccess && !spaces.data?.length && (
                <p className="text-xs">
                  Create a Docs space to save a new document.
                </p>
              )}
            </form>
          )}
        </div>
      )}
      {spaces.isError && (
        <button
          className="text-sm underline"
          onClick={() => void spaces.refetch()}
        >
          Couldn’t load document spaces. Retry
        </button>
      )}
      <UpgradeRequiredDialog
        open={upgrade !== null}
        onOpenChange={(open) => {
          if (!open) setUpgrade(null)
        }}
        reason={upgrade}
      />
    </>
  )
}
