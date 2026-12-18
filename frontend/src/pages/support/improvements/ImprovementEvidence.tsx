import { useState, type ReactNode } from 'react'
import { QuietTextAction } from '@/components/design-system/quiet'
import { groupEvidenceByConversation } from '@/components/support/coverage/evidenceGrouping'
import { SupportCreateTaskModal } from '@/components/support/SupportCreateTaskModal'
import { useTask } from '@/hooks/queries/useTasks'
import type { AssociationObjectSummary } from '@/lib/pmTypes'
import { useConversationAssociations } from '@/hooks/queries/useAssociations'
import { recordDate } from './improvementCopy'
import type {
  SupportGapEvidence,
  SupportImprovementWork,
} from '@/lib/supportCoverageTypes'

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
  work,
  onChanged,
  id,
  wsId,
  slug,
  canCreate,
  agentAvailable,
}: {
  work?: SupportImprovementWork[]
  onChanged: () => Promise<void>
  id: string
  wsId: string
  slug: string
  canCreate: boolean
  agentAvailable: boolean
}) {
  const [creating, setCreating] = useState(false)
  // Only legacy responses need to fetch individual associations.
  const tasks = useConversationAssociations(work ? '' : wsId, id)
  const canAdd = work
    ? !work.some(
        (row) =>
          row.kind === 'task' &&
          (!row.conversation_ids?.length || row.conversation_ids.includes(id)),
      )
    : tasks.isSuccess && !tasks.data?.tasks?.length
  if (work && (!canCreate || !canAdd) && !creating) return null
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
      {canCreate && canAdd && (
        <QuietTextAction
          className="h-auto px-0 py-1 text-xs"
          onClick={() => setCreating(true)}
        >
          {agentAvailable
            ? 'Create a task manually'
            : 'Create an investigation task'}
        </QuietTextAction>
      )}
      {creating && (
        <SupportCreateTaskModal
          workspaceId={wsId}
          workspaceSlug={slug}
          conversationId={id}
          onOpenChange={(open) => {
            setCreating(open)
            if (!open) void (work ? onChanged() : tasks.refetch())
          }}
        />
      )}
    </div>
  )
}

export function ImprovementEvidence({
  work,
  onChanged,
  evidence,
  wsId,
  slug,
  canReadDocs,
  canReadTasks,
  canCreateTasks,
  agentAvailable,
}: {
  work?: SupportImprovementWork[]
  onChanged: () => Promise<void>
  evidence: SupportGapEvidence[]
  wsId: string
  slug: string
  canReadDocs: boolean
  canReadTasks: boolean
  canCreateTasks: boolean
  agentAvailable: boolean
}) {
  const [expanded, setExpanded] = useState(false)
  const groups = groupEvidenceByConversation(evidence)
  if (!groups.length) return null
  const conversationsOnly = groups.every((group) => group.kind !== 'standalone')
  return (
    <section className="border-t py-5">
      <h3 className="mb-3 text-sm font-semibold">
        {conversationsOnly ? 'Customer conversations' : 'Sources'}{' '}
        <span className="ml-1 text-xs text-muted-foreground">
          {groups.length}
        </span>
      </h3>
      <ul className="space-y-3">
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
          const number = items.find(
            (e) => e.conversation_number,
          )?.conversation_number
          const subject = items
            .find((e) => e.conversation_title?.trim())
            ?.conversation_title?.trim()
          const who = items.find((e) => e.customer_name)?.customer_name
          return (
            <li
              key={group.conversationId}
              className="break-words text-[13px] leading-6"
            >
              <div className="flex items-center justify-between gap-3">
                <RecordLink href={`/w/${slug}/support/${group.conversationId}`}>
                  {number ? `#${number} · ` : ''}
                  {subject ||
                    (who
                      ? `${who}’s conversation`
                      : `Conversation on ${recordDate(items[0].created_at)}`)}
                </RecordLink>
                {who && subject && (
                  <span className="hidden text-xs text-muted-foreground sm:inline">
                    {who}
                  </span>
                )}
              </div>
              {canReadTasks && (
                <ConversationTasks
                  work={work}
                  onChanged={onChanged}
                  id={group.conversationId}
                  wsId={wsId}
                  slug={slug}
                  canCreate={canCreateTasks}
                  agentAvailable={agentAvailable}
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
          {expanded
            ? 'Show less'
            : `Show all ${groups.length} ${conversationsOnly ? 'conversations' : 'sources'}`}
        </QuietTextAction>
      )}
    </section>
  )
}
