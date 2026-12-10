import { useRef, useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { supportImprovementsService } from '@/lib/services/supportImprovementsService'
import { QuietTextAction } from '@/components/design-system/quiet'
import { groupEvidenceByConversation } from '@/components/support/coverage/evidenceGrouping'
import { SupportCreateTaskModal } from '@/components/support/SupportCreateTaskModal'
import { useTask } from '@/hooks/queries/useTasks'
import type { AssociationObjectSummary } from '@/lib/pmTypes'
import { useConversationAssociations } from '@/hooks/queries/useAssociations'
import type { SupportGapEvidence } from '@/lib/supportCoverageTypes'

export function RecordLink({
  href,
  children,
}: {
  href: string
  children: ReactNode
}) {
  return (
    <a
      className="font-medium text-foreground underline decoration-muted-foreground/50 underline-offset-4 hover:decoration-current"
      href={href}
      target="_blank"
      rel="noopener noreferrer"
    >
      {children}
      <span aria-hidden="true" className="ml-0.5 text-xs">
        ↗
      </span>
      <span className="sr-only"> (opens in a new tab)</span>
    </a>
  )
}

export function recordDate(date: string) {
  return new Date(date).toLocaleDateString(undefined, {
    month: 'short',
    day: 'numeric',
    year: 'numeric',
  })
}

function LinkedTask({
  task,
  wsId,
  slug,
}: {
  task: AssociationObjectSummary
  wsId: string
  slug: string
}) {
  const details = useTask(wsId, task.object_id)
  const owners = details.data?.owners
    ?.map((owner) => owner.full_name || owner.email)
    .filter(Boolean)
    .join(', ')
  const team = details.data?.task.team_name
  return (
    <p className="mb-1">
      Task{' '}
      <RecordLink href={`/w/${slug}/pm/tasks/${task.object_id}`}>
        {task.title}
      </RecordLink>
      {owners ? ` · Owned by ${owners}` : team ? ` · Team: ${team}` : ''}
      {task.status && ` · ${task.status}`}
    </p>
  )
}

function ConversationTasks({
  id,
  wsId,
  slug,
  canCreate,
  gapId,
  onChanged,
}: {
  id: string
  wsId: string
  slug: string
  canCreate: boolean
  gapId: string
  onChanged: () => Promise<void>
}) {
  const [creating, setCreating] = useState(false)
  const followRequest = useRef<Promise<void> | null>(null)
  function trackTask() {
    followRequest.current = supportImprovementsService
      .follow(wsId, gapId, true)
      .catch(() => {
        toast.error(
          'The task is linked. Choose Follow for later to track this item.',
        )
      })
  }
  const tasks = useConversationAssociations(wsId, id)
  return (
    <div className="mt-2 text-xs">
      {tasks.isError && (
        <p>
          Couldn’t load linked tasks.{' '}
          <QuietTextAction onClick={() => void tasks.refetch()}>
            Retry
          </QuietTextAction>
        </p>
      )}
      {tasks.data?.tasks?.map((task) => (
        <LinkedTask key={task.object_id} task={task} wsId={wsId} slug={slug} />
      ))}
      {canCreate && (
        <QuietTextAction
          className="h-auto px-0 py-1 text-xs"
          onClick={() => setCreating(true)}
        >
          Create an investigation task
        </QuietTextAction>
      )}
      {creating && (
        <SupportCreateTaskModal
          workspaceId={wsId}
          workspaceSlug={slug}
          conversationId={id}
          onTaskLinked={trackTask}
          onOpenChange={(open) => {
            setCreating(open)
            if (!open && followRequest.current)
              void followRequest.current.then(onChanged)
            if (!open) void tasks.refetch()
          }}
        />
      )}
    </div>
  )
}

export function ImprovementEvidence({
  evidence,
  wsId,
  slug,
  canReadDocs,
  canReadTasks,
  canCreateTasks,
  gapId,
  onChanged,
}: {
  evidence: SupportGapEvidence[]
  wsId: string
  slug: string
  canReadDocs: boolean
  canReadTasks: boolean
  canCreateTasks: boolean
  gapId: string
  onChanged: () => Promise<void>
}) {
  const [expanded, setExpanded] = useState(false)
  const groups = groupEvidenceByConversation(evidence)
  if (!groups.length) return null
  return (
    <section className="border-t py-5">
      <h3 className="mb-3 text-sm font-semibold">Customer evidence</h3>
      <ul className="space-y-4">
        {(expanded ? groups : groups.slice(0, 2)).map((group) => {
          if (group.kind === 'standalone') {
            const e = group.item
            return (
              <li key={e.id} className="text-sm leading-6">
                {e.document_id && canReadDocs ? (
                  <RecordLink
                    href={`/w/${slug}/docs/documents/${e.document_id}`}
                  >
                    Document from {recordDate(e.created_at)}
                  </RecordLink>
                ) : (
                  <span className="font-medium">
                    {recordDate(e.created_at)}
                  </span>
                )}
                {e.excerpt && (
                  <p className="whitespace-pre-line text-muted-foreground">
                    {e.excerpt}
                  </p>
                )}
              </li>
            )
          }
          const items = group.items
          const msg = items.find(
            (e) =>
              e.message_id &&
              ['visitor', 'customer'].includes(e.sender_role) &&
              e.excerpt,
          )
          const summary = items.find((e) => e.metadata?.customer_need)?.metadata
            ?.customer_need
          const who = items.find((e) => e.customer_name)?.customer_name
          return (
            <li key={group.conversationId} className="text-sm leading-6">
              <p>
                In{' '}
                <RecordLink href={`/w/${slug}/support/${group.conversationId}`}>
                  {who ? `${who}’s conversation` : 'the conversation'} on{' '}
                  {recordDate(items[0].created_at)}
                </RecordLink>
                {msg
                  ? ', the customer asked'
                  : summary
                    ? ', the customer needed help with'
                    : ''}
                {msg || summary ? ' ' : '.'}
                {msg ? <q>{msg.excerpt}</q> : summary}
              </p>
              {!msg && !summary && items[0].excerpt && (
                <p className="text-muted-foreground">{items[0].excerpt}</p>
              )}
              {canReadTasks && (
                <ConversationTasks
                  id={group.conversationId}
                  wsId={wsId}
                  slug={slug}
                  canCreate={canCreateTasks}
                  gapId={gapId}
                  onChanged={onChanged}
                />
              )}
            </li>
          )
        })}
      </ul>
      {groups.length > 2 && (
        <QuietTextAction
          className="mt-2"
          onClick={() => setExpanded(!expanded)}
        >
          {expanded ? 'Show less' : `Show all ${groups.length} sources`}
        </QuietTextAction>
      )}
    </section>
  )
}
