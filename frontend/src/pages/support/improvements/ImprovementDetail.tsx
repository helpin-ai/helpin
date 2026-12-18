import { useState } from 'react'
import { GapAskAgentDock } from '@/components/support/coverage/GapAskAgentDock'
import { coverageSuggestionPreview } from '@/components/support/coverage/coverageUi'
import {
  QuietPrimaryAction,
  QuietTextAction,
} from '@/components/design-system/quiet'
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
  SheetDescription,
} from '@/components/ui/sheet'
import { useDocsDocument } from '@/hooks/queries/useDocs'
import { toast } from 'sonner'
import { ImprovementType } from './ImprovementFilters'
import { Stamp } from './ImprovementTime'
import {
  AlertCircleIcon,
  UserCheck01Icon,
  SparklesIcon,
  Clock01Icon,
  Link01Icon,
  ViewOffIcon,
  CheckmarkCircle02Icon,
  BotIcon,
  Bookmark01Icon,
} from '@/lib/icons'
import { ImprovementDecision } from './ImprovementDecision'
import { ImprovementWork } from './ImprovementWork'
import { improvementAgentAction, improvementHasDraft } from './improvementAgent'
import type {
  SupportCoverageGapDetail,
  SupportCoverageGapListItem,
  SupportGapSuggestion,
} from '@/lib/supportCoverageTypes'
import type { WorkspaceAccess } from '@/lib/types'
import { truncateText } from '@/lib/utils'
import { ImprovementDraft } from './ImprovementDraft'
import { ImprovementEvidence, RecordLink } from './ImprovementEvidence'
import { followUpdate, nextStep } from './improvementCopy'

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
            <Stamp at={suggestion.applied_at} />
          </span>
        )}
      </h3>
      {suggestion.suggestion_type === 'replace_block' && excerpt ? (
        <p>
          Corrected a paragraph in {link} to read <q>{excerpt}</q>.
        </p>
      ) : suggestion.suggestion_type === 'update_article' && excerpt ? (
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

function Flight() {
  return (
    <svg className="flight" viewBox="0 0 174 92" fill="none" aria-hidden="true">
      <g stroke="currentColor" strokeLinecap="round" strokeLinejoin="round">
        <path
          d="M5 77 C21 74 42 79 53 62 C64 42 37 40 39 56 C41 74 77 78 110 47"
          strokeWidth="1.45"
          strokeDasharray="3.1 4.8"
          opacity=".77"
        />
        <path
          d="M85 35.5 L154 10 L133.5 68 L114.5 49 L103 58 L101 42 Z"
          fill="var(--plane-top)"
          strokeWidth="1.65"
        />
        <path
          d="M101 42 L154 10 L109 47 L103 58 Z"
          fill="var(--plane-fold)"
          strokeWidth="1.5"
        />
        <path
          d="M103 58 L109 47 L115 49 Z"
          fill="currentColor"
          strokeWidth="1.35"
        />
        <path
          d="M109 47 L154 10 L133.5 68 Z"
          fill="var(--plane-wing)"
          strokeWidth="1.6"
        />
        <path d="M114 47 L148 17" stroke="var(--plane-top)" strokeWidth="1.4" />
        <path
          d="M74 24 Q74 17 81 17 Q74 17 74 10 Q74 17 67 17 Q74 17 74 24 Z M159 60 Q159 55 164 55 Q159 55 159 50 Q159 55 154 55 Q159 55 159 60 Z"
          strokeWidth="1.25"
          fill="var(--plane-top)"
          opacity=".8"
        />
        <path
          d="M83 47 L92 44 M91 51 L97 48.5"
          strokeWidth="1.4"
          opacity=".68"
        />
      </g>
    </svg>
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
  onUnfollow,
  onDecision,
  onChanged,
}: {
  gap: SupportCoverageGapDetail
  item: SupportCoverageGapListItem
  following: boolean
  wsId: string
  slug: string
  access: WorkspaceAccess
  moving: boolean
  onUnfollow: () => void
  onDecision: () => void
  onChanged: () => Promise<void>
}) {
  const [agentOpen, setAgentOpen] = useState(false)
  const [agentDraft, setAgentDraft] = useState<string>()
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
  const work = (gap.related_work ?? []).filter((item) =>
    item.kind === 'document' ? canReadDocs : canReadTasks,
  )
  const workDocs = new Set(
    work.filter((item) => item.kind === 'document').map((item) => item.id),
  )
  const otherGuides = (gap.related_articles ?? []).filter(
    (article) =>
      article.document_id !== saved?.result_document_id &&
      !workDocs.has(article.document_id),
  )
  const proposal = gap.suggestions?.some(
    (s) => s.status === 'draft' && s.is_active !== false && !s.superseded_at,
  )
  const canEditDocs =
    canEdit && canReadDocs && access.permissions.includes('docs.edit')
  const canAsk =
    open &&
    canEdit &&
    access.can_use_ask_agents &&
    gap.agent_chat !== 'read_only'
  const action = canAsk
    ? improvementAgentAction(gap, canEditDocs, canReadTasks)
    : undefined
  function askAgent() {
    setAgentDraft(gap.agent_chat ? undefined : action?.prompt)
    setAgentOpen(true)
  }
  const closed = gap.closed_at ?? gap.status_changed_at
  const chat = action ? (
    <QuietPrimaryAction className="ask" onClick={askAgent}>
      <BotIcon className="size-4" />
      {gap.agent_chat === 'continue' ? 'Continue with Ask Agent' : action.label}
    </QuietPrimaryAction>
  ) : access.can_use_ask_agents && gap.agent_chat ? (
    <QuietTextAction onClick={askAgent}>View agent chat</QuietTextAction>
  ) : null
  const decisions = canEdit && (
    <div className="decisions">
      {' '}
      <ImprovementDecision
        key={gap.id + gap.status}
        gap={gap}
        wsId={wsId}
        onDecision={onDecision}
        onChanged={onChanged}
      />
      {following && (
        <QuietTextAction onClick={onUnfollow} disabled={moving}>
          <Bookmark01Icon className="size-4" />
          Stop following
        </QuietTextAction>
      )}
    </div>
  )
  const ignored = gap.status === 'rejected'
  const expected =
    gap.failure_mode === 'customer_requested_human' ||
    gap.v1_gap_type === 'no_fix'
  const task = work.find((w) => w.kind === 'task')
  const hasProposal = work.some((w) => w.proposal_ids?.length)
  const instruction = proposal
    ? 'Review the proposed wording and choose where to save it.'
    : hasProposal
      ? 'Review the proposed changes against the original question before accepting them.'
      : improvementHasDraft(gap)
        ? 'Check the saved wording in the document before publishing it.'
        : task
          ? 'Check the linked task for progress and add any new details from these conversations.'
          : work.some((w) => w.kind === 'document' && w.status === 'published')
            ? 'Check the published answer against the original question before marking this improvement resolved.'
            : nextStep(gap)
  async function copy() {
    const url = new URL(
      '/w/' + encodeURIComponent(slug) + '/support/improvements',
      window.location.origin,
    )
    if (!open) url.searchParams.set('view', ignored ? 'ignored' : 'resolved')
    url.searchParams.set('item', gap.id)
    try {
      await navigator.clipboard.writeText(url.href)
      toast.success('Link copied')
    } catch {
      toast.error('Couldn’t copy the link.')
    }
  }
  return (
    <article className="reading issue">
      <header className="issue-header">
        <div className="headline">
          <h2>{gap.title}</h2>
          <button
            type="button"
            className="copy"
            aria-label="Copy improvement link"
            title="Copy improvement link"
            onClick={() => void copy()}
          >
            <Link01Icon />
          </button>
        </div>
        <div className="context">
          <ImprovementType item={item} />
          {open && gap.last_seen_at && (
            <span className="seen">
              <Clock01Icon />
              <span>
                Last seen <Stamp at={gap.last_seen_at} />
              </span>
            </span>
          )}
        </div>
        {explanation?.customer_need &&
          explanation.customer_need !== gap.title && (
            <p className="need">{explanation.customer_need}</p>
          )}
      </header>
      {following && (
        <div className="mb-5 border-l-2 border-primary/60 pl-3">
          <h3 className="font-medium text-sm">{followUpdate(item, !!saved)}</h3>
          {item.followed_at && (
            <p className="mt-1 text-xs text-muted-foreground">
              Followed <Stamp at={item.followed_at} />
            </p>
          )}
        </div>
      )}

      {(explanation?.ai_failure || explanation?.human_resolution) && (
        <div className="findings">
          {explanation.ai_failure && (
            <div className={'finding ' + (expected ? 'expected' : 'problem')}>
              <div className="glyph">
                {expected ? <BotIcon /> : <AlertCircleIcon />}
              </div>
              <div>
                <h3>{expected ? 'How the AI responded' : 'What went wrong'}</h3>
                <p>{explanation.ai_failure}</p>
              </div>
            </div>
          )}
          {explanation.human_resolution && (
            <div className="finding helped">
              <div className="glyph">
                <UserCheck01Icon />
              </div>
              <div>
                <h3>How a teammate helped</h3>
                <p>{explanation.human_resolution}</p>
              </div>
            </div>
          )}
        </div>
      )}
      {open ? (
        <section className="next" aria-labelledby="improvement-step">
          <Flight />
          <h3 id="improvement-step">
            <SparklesIcon />
            Next step
          </h3>
          <p className="instruction">{instruction}</p>
          <div className="stepactions">
            {chat}
            {decisions}
          </div>
        </section>
      ) : (
        <section className={'outcome ' + gap.status}>
          <div className="closedby">
            {ignored ? <ViewOffIcon /> : <CheckmarkCircle02Icon />}
            <span>
              {ignored ? 'Ignored' : 'Resolved'}
              {gap.status_changed_by_name &&
                ' by ' +
                  (gap.status_changed_by === access.membership.user_id
                    ? 'you'
                    : gap.status_changed_by_name)}
              {closed && (
                <>
                  {' '}
                  · <Stamp at={closed} />
                </>
              )}
            </span>
          </div>
          {ignored && gap.rejection_reason && <p>{gap.rejection_reason}</p>}
          {ignored && (
            <p>
              Confirmed repeats stay here. Different problems and uncertain
              matches go to Needs action.
            </p>
          )}
          <div className="actions mt-3">
            {decisions}
            {chat}
          </div>
        </section>
      )}
      {canReadDocs && (proposal || !access.can_use_ask_agents) && (
        <ImprovementDraft
          gap={gap}
          wsId={wsId}
          slug={slug}
          canEdit={canEditDocs}
          onChanged={onChanged}
        />
      )}

      <ImprovementWork
        items={work}
        slug={slug}
        suggestions={gap.suggestions ?? []}
      />
      {canReadDocs && saved && !workDocs.has(saved.result_document_id!) && (
        <SavedDraft suggestion={saved} slug={slug} wsId={wsId} />
      )}
      {canReadDocs && otherGuides.length > 0 && (
        <p className="mb-5 text-sm leading-6">
          <span className="mr-3 font-semibold">
            {otherGuides.length === 1 ? 'Related article' : 'Related articles'}
          </span>
          {otherGuides.map((a, i) => (
            <span key={a.document_id}>
              {i ? ', ' : ''}
              <RecordLink href={`/w/${slug}/docs/documents/${a.document_id}`}>
                {a.article_title || 'Untitled document'}
              </RecordLink>
            </span>
          ))}
        </p>
      )}

      <ImprovementEvidence
        work={gap.related_work}
        onChanged={onChanged}
        agentAvailable={!!canAsk}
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

      <Sheet
        open={agentOpen}
        onOpenChange={(value) => {
          setAgentOpen(value)
          if (!value) void onChanged()
        }}
      >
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
          {agentOpen && access.can_use_ask_agents && (
            <GapAskAgentDock
              fillPanel
              initialDraft={action && agentDraft}
              onInitialDraftConsumed={() => setAgentDraft(undefined)}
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
