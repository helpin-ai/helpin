import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { toast } from 'sonner'
import { GapAskAgentDock } from '@/components/support/coverage/GapAskAgentDock'
import { coverageSuggestionPreview } from '@/components/support/coverage/coverageUi'
import {
  QuietPrimaryAction,
  QuietTextAction,
} from '@/components/design-system/quiet'
import { useConfirm } from '@/components/ui/confirm-dialog'
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
  SheetDescription,
} from '@/components/ui/sheet'
import { useDocsDocument } from '@/hooks/queries/useDocs'
import { BotIcon, Bookmark01Icon } from '@/lib/icons'
import {
  supportImprovementsService,
  type FollowDecision,
} from '@/lib/services/supportImprovementsService'
import type {
  SupportCoverageGapDetail,
  SupportCoverageGapListItem,
  SupportGapSuggestion,
} from '@/lib/supportCoverageTypes'
import type { WorkspaceAccess } from '@/lib/types'
import { truncateText, cn } from '@/lib/utils'
import { ImprovementDraft } from './ImprovementDraft'
import { ImprovementEvidence, RecordLink } from './ImprovementEvidence'
import { followUpdate, nextStep, recordDate } from './improvementCopy'

function SavedDraft({
  suggestion,
  wsId,
  slug,
}: {
  suggestion: SupportGapSuggestion
  wsId: string
  slug: string
}) {
  const id = suggestion.result_document_id!
  const doc = useDocsDocument(wsId, id)
  const title =
    doc.data?.title ||
    suggestion.target_document_title ||
    (suggestion.suggestion_type === 'create_article' ? suggestion.title : '') ||
    'the document'
  const excerpt = suggestion.content
    ? truncateText(coverageSuggestionPreview(suggestion).trim(), 220)
    : ''
  const link = (
    <RecordLink href={`/w/${slug}/docs/documents/${id}`}>{title}</RecordLink>
  )
  return (
    <section className="mb-5 rounded-lg border bg-muted/20 px-4 py-3 text-sm leading-6">
      <h3 className="mb-1 font-semibold">
        Document change
        {suggestion.applied_at && (
          <span className="ml-2 font-normal text-xs text-muted-foreground">
            {recordDate(suggestion.applied_at)}
          </span>
        )}
      </h3>
      {suggestion.suggestion_type === 'update_article' && excerpt ? (
        <p>
          Added <q>{excerpt}</q> to the draft of {link}.
        </p>
      ) : (
        <p>
          Saved a draft of {link}.
          {excerpt && (
            <>
              {' '}
              It includes <q>{excerpt}</q>.
            </>
          )}
        </p>
      )}
    </section>
  )
}

export function ImprovementDetail({
  gap,
  item,
  following,
  wsId,
  slug,
  access,
  moving,
  onMove,
  onResolved,
  onChanged,
}: {
  gap: SupportCoverageGapDetail
  item: SupportCoverageGapListItem
  following: boolean
  wsId: string
  slug: string
  access: WorkspaceAccess
  moving: boolean
  onMove: (decision?: FollowDecision) => void
  onResolved?: () => void
  onChanged: () => Promise<void>
}) {
  const [agentOpen, setAgentOpen] = useState(false)
  const confirm = useConfirm()
  const canEdit = access.permissions.includes('support.edit')
  const canReadDocs =
    access.modules.includes('docs') && access.permissions.includes('docs.read')
  const canReadTasks =
    access.modules.includes('pm') && access.permissions.includes('pm.read')
  const open = gap.status === 'open'
  const explanation = gap.analysis_explanation
  const saved = gap.suggestions?.find(
    (s) => s.status === 'applied' && s.result_document_id,
  )
  const otherGuides = (gap.related_articles ?? []).filter(
    (article) => article.document_id !== saved?.result_document_id,
  )
  const proposal = gap.suggestions?.some(
    (s) => s.status === 'draft' && s.is_active !== false && !s.superseded_at,
  )
  const closeItem = useMutation({
    mutationFn: () => supportImprovementsService.resolve(wsId, gap.id),
    onSuccess: async () => {
      if (!following) onResolved?.()
      await onChanged()
      toast.success('Marked resolved')
    },
    onError: () => toast.error('Couldn’t mark this item resolved. Try again.'),
  })
  async function resolve() {
    if (
      await confirm({
        title: 'Mark this issue resolved?',
        description:
          'You can track future conversations in Following. This also marks the item resolved in Coverage Gaps.',
        confirmText: 'Mark resolved',
      })
    )
      closeItem.mutate()
  }
  const action = (
    <QuietPrimaryAction onClick={() => setAgentOpen(true)}>
      <BotIcon className="size-4" />
      Ask Agent
    </QuietPrimaryAction>
  )
  return (
    <article
      className={cn(
        'mx-auto w-full px-4 py-6 sm:px-7 lg:px-9',
        following ? 'max-w-7xl' : 'max-w-4xl',
      )}
    >
      <div className="mb-4 flex flex-wrap items-start justify-between gap-3">
        <h2 className="min-w-0 flex-1 text-xl font-semibold leading-snug tracking-tight text-balance">
          {gap.title}
        </h2>
        {access.can_use_ask_agents && action}
      </div>
      <div
        className={cn(
          following &&
            'grid items-start gap-x-10 xl:grid-cols-[minmax(0,1.1fr)_minmax(0,1fr)]',
        )}
      >
        <div className="min-w-0">
          {following && (
            <div className="mb-5 border-l-2 border-primary/60 pl-3">
              <h3 className="font-medium text-sm">
                {followUpdate(item, !!saved)}
              </h3>
              {item.followed_at && (
                <p className="mt-1 text-xs text-muted-foreground">
                  Following since {recordDate(item.followed_at)}
                </p>
              )}
            </div>
          )}
          {explanation?.customer_need &&
            explanation.customer_need !== gap.title && (
              <p className="mb-4 text-[15px] leading-7">
                {explanation.customer_need}
              </p>
            )}
          {explanation?.ai_failure && (
            <div className="mb-4">
              <h3 className="mb-1 text-sm font-semibold">
                Where the answer fell short
              </h3>
              <p className="text-sm leading-6">{explanation.ai_failure}</p>
            </div>
          )}
          {explanation?.human_resolution && (
            <div className="mb-4">
              <h3 className="mb-1 text-sm font-semibold">
                How a teammate helped
              </h3>
              <p className="text-sm leading-6">
                {explanation.human_resolution}
              </p>
            </div>
          )}
          {canReadDocs && saved && (
            <SavedDraft suggestion={saved} slug={slug} wsId={wsId} />
          )}
          {canReadDocs && otherGuides.length > 0 && (
            <p className="mb-5 text-sm leading-6">
              Read{' '}
              {otherGuides.map((a, i) => (
                <span key={a.document_id}>
                  {i ? ', ' : ''}
                  <RecordLink
                    href={`/w/${slug}/docs/documents/${a.document_id}`}
                  >
                    {a.article_title || 'Untitled document'}
                  </RecordLink>
                </span>
              ))}
              .
            </p>
          )}
          {open && (
            <section className="mb-4 border-t pt-4">
              <h3 className="mb-1 text-sm font-semibold">Next step</h3>
              <p className="text-sm leading-6">
                {proposal
                  ? 'Review the proposed wording and choose where to save it.'
                  : saved && !gap.recurrence_reopened
                    ? 'Check the saved wording in the document and test the original question before marking this issue resolved.'
                    : nextStep(gap)}
              </p>
            </section>
          )}
          {canReadDocs && (
            <ImprovementDraft
              gap={gap}
              wsId={wsId}
              slug={slug}
              canEdit={canEdit && access.permissions.includes('docs.edit')}
              onChanged={onChanged}
            />
          )}
          {canEdit && (
            <div className="mb-5 flex flex-wrap gap-x-3 gap-y-1">
              {!following && canReadDocs && !!gap.related_articles?.length && (
                <QuietTextAction
                  disabled={moving}
                  onClick={() => onMove('kept_answer')}
                >
                  Keep current answer
                </QuietTextAction>
              )}
              <QuietTextAction onClick={() => onMove()} disabled={moving}>
                <Bookmark01Icon className="size-4" />
                {following ? 'Stop following' : 'Follow for later'}
              </QuietTextAction>
              {open && (
                <QuietTextAction
                  onClick={() => void resolve()}
                  disabled={closeItem.isPending}
                >
                  Mark resolved
                </QuietTextAction>
              )}
            </div>
          )}
        </div>
        <ImprovementEvidence
          gapId={gap.id}
          onChanged={onChanged}
          evidence={gap.evidence ?? []}
          wsId={wsId}
          slug={slug}
          canReadDocs={canReadDocs}
          canReadTasks={canReadTasks}
          canCreateTasks={
            open &&
            canEdit &&
            canReadTasks &&
            access.permissions.includes('pm.edit')
          }
        />
      </div>
      <Sheet open={agentOpen} onOpenChange={setAgentOpen}>
        <SheetContent
          side="right"
          className="gap-0 p-0 data-[side=right]:w-full data-[side=right]:sm:max-w-[29rem]"
          overlayClassName="bg-black/15"
        >
          <SheetHeader className="border-b px-5 py-4 pr-16">
            <SheetTitle>Ask Agent</SheetTitle>
            <SheetDescription className="line-clamp-2">
              {gap.title}
            </SheetDescription>
          </SheetHeader>
          {agentOpen && (
            <GapAskAgentDock
              fillPanel
              gap={gap}
              canEdit={canEdit}
              onChanged={() => void onChanged()}
            />
          )}
        </SheetContent>
      </Sheet>
    </article>
  )
}
