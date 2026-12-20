import { useId, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { QuietPrimaryAction, QuietTextAction, QuietUnderlineInput, quietRelatedItemTitleClassName } from '@/components/design-system/quiet'
import { SlackSourceLabel, slackMessageOrigin } from '@/components/support/SlackMessageSource'
import { CollapsibleSection } from '@/components/ui/collapsible-section'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { RowActionArea, RowActionMenu } from '@/components/ui/row-actions'
import { DropdownMenuItem, DropdownMenuSeparator } from '@/components/ui/dropdown-menu'
import { QuickTooltip } from '@/components/ui/quick-tooltip'
import { useTaskSlackThreads } from '@/hooks/queries/useTaskSlackThreads'
import { ArrowUpRight01Icon, SlackIcon } from '@/lib/icons'
import { slackService, type SlackSyncMode, type SlackTaskThread } from '@/lib/services/slackService'
import { slackChannelLabel } from '@/lib/supportChannels'

type TaskRef = { workspaceId: string; taskId: string }
type Editor = { kind: 'add' } | { kind: 'edit' | 'disconnect' | 'stop'; thread: SlackTaskThread }

const modes = [
  { value: 'linked', title: 'Link only', description: 'Keep a shortcut to Slack. No messages are copied.' },
  { value: 'import', title: 'Import replies', description: 'Bring new Slack replies into this task. Helpin replies stay here.' },
  { value: 'two_way', title: 'Two-way sync', description: 'Share replies in this discussion with Slack. Other task comments stay in Helpin.' },
] as const

type LinkChoices = { mode: SlackSyncMode; history: boolean }

function readLinkChoices(key?: string): LinkChoices {
  if (key) {
    try {
      const saved = JSON.parse(localStorage.getItem(key) ?? 'null')
      const mode = modes.find(option => option.value === saved?.mode)?.value
      if (mode) return { mode, history: saved.history === true }
    } catch { /* Storage may be unavailable or contain invalid data. */ }
  }
  return { mode: 'linked', history: false }
}

function status(thread: SlackTaskThread) {
  if (thread.mode === 'linked') return 'Linked only'
  if (!thread.project || !thread.comment_id) return 'Sync paused'
  if (thread.mode === 'import') return 'Importing replies'
  if (thread.can_send === null) return 'Access checked on send'
  return thread.can_send ? 'Two-way sync' : 'Sending paused'
}

export function TaskDiscussionLabel({ workspaceId, taskId, commentId, channel, href }: TaskRef & {
  commentId: string; channel: string; href?: string | null
}) {
  const { data } = useTaskSlackThreads(workspaceId, taskId)
  const thread = data?.threads.find(t => t.comment_id === commentId)
  const name = slackChannelLabel(channel)
  let label = name
  if (thread?.project && thread.mode === 'two_way') {
    label = thread.can_send ? `Reply synced to ${name}` : `${name} · ${status(thread)}`
  } else if (thread) {
    label = `${name} · ${status(thread)} · Replies stay in Helpin`
  }
  return <SlackSourceLabel href={href} label={label} />
}

export function TaskSlackThreads({ workspaceId, taskId, currentUserId, canEdit, onChange, onOpenDiscussion }: TaskRef & {
  currentUserId?: string; canEdit: boolean; onChange: () => void; onOpenDiscussion: (id: string) => void
}) {
  const { data, refetch } = useTaskSlackThreads(workspaceId, taskId, true)
  const [editor, setEditor] = useState<Editor>()
  if (!data?.connected || (!canEdit && !data.threads.length)) return null
  const preferenceKey = currentUserId && editor?.kind === 'add'
    ? `helpin:slack-thread-link:${workspaceId}:${currentUserId}`
    : undefined

  return (
    <section aria-label="Slack threads">
      <CollapsibleSection
        title="Slack threads"
        count={data.threads.length}
        autoOpenWhenPopulated
        persistKey="task-details.slack-threads"
        addLabel="Link a Slack thread"
        emptyAddLabel="Link a thread"
        onAdd={canEdit ? () => setEditor({ kind: 'add' }) : undefined}
      >
        <ul className="divide-y divide-border/40">
          {data.threads.map(thread => {
            const name = slackChannelLabel(thread.channel)
            const label = status(thread)
            const slackUrl = slackMessageOrigin(thread.permalink) ? thread.permalink : undefined
            const discussion = thread.comment_id ? `#comment-${thread.comment_id}` : undefined
            const openDiscussion = () => { if (thread.comment_id) onOpenDiscussion(thread.comment_id) }
            const action = slackUrl ? `Open ${name} in Slack` : `View ${name} discussion in Helpin`
            const showDiscussion = slackUrl && discussion
            const row = (
              <>
                <SlackIcon className="size-3.5 shrink-0" />
                <span className={`min-w-0 truncate ${quietRelatedItemTitleClassName}`}>{name}</span>
                {slackUrl && <ArrowUpRight01Icon className="size-3 shrink-0 text-muted-foreground" />}
                <span className="ml-auto shrink-0 whitespace-nowrap text-xs text-muted-foreground">{label}</span>
              </>
            )
            return (
              <li key={thread.id}>
                <RowActionArea
                  className="rounded-md hover:bg-quiet-hover has-[:focus-visible]:bg-quiet-hover"
                  actions={(canEdit || showDiscussion) && (
                    <RowActionMenu label={`Manage ${name} thread`}>
                      {showDiscussion && (
                        <DropdownMenuItem asChild>
                          <a href={discussion} onClick={openDiscussion}>
                            View discussion in Helpin
                            {thread.replies > 0 && <span className="ml-auto text-xs text-muted-foreground">
                              {thread.replies} {thread.replies === 1 ? 'reply' : 'replies'}
                            </span>}
                          </a>
                        </DropdownMenuItem>
                      )}
                      {canEdit && <>
                        <DropdownMenuItem onSelect={() => setEditor({ kind: 'edit', thread })}>Sync settings</DropdownMenuItem>
                        {thread.mode !== 'linked' && <DropdownMenuItem onSelect={() => setEditor({ kind: 'stop', thread })}>Stop syncing</DropdownMenuItem>}
                        <DropdownMenuSeparator />
                        <DropdownMenuItem variant="destructive" onSelect={() => setEditor({ kind: 'disconnect', thread })}>Disconnect thread</DropdownMenuItem>
                      </>}
                    </RowActionMenu>
                  )}
                >
                  {slackUrl || discussion ? (
                    <QuickTooltip label={action}>
                      <a className="flex min-w-0 flex-1 items-center gap-1.5 rounded-md py-2 pr-1.5 focus-visible:outline-2 focus-visible:outline-quiet-field"
                        href={slackUrl ?? discussion} target={slackUrl ? '_blank' : undefined} rel={slackUrl ? 'noopener noreferrer' : undefined}
                        aria-label={`${action} · ${label}`} onClick={slackUrl ? undefined : openDiscussion}>
                        {row}
                      </a>
                    </QuickTooltip>
                  ) : <span className="flex min-w-0 flex-1 items-center gap-1.5 py-2 pr-1.5">{row}</span>}
                </RowActionArea>
              </li>
            )
          })}
        </ul>
      </CollapsibleSection>
      {canEdit && editor && (
        <ThreadDialog key={preferenceKey} preferenceKey={preferenceKey} workspaceId={workspaceId} taskId={taskId}
          editor={editor} close={() => setEditor(undefined)}
          saved={() => { void refetch(); onChange() }} />
      )}
    </section>
  )
}

function ThreadDialog({ workspaceId, taskId, editor, preferenceKey, close, saved }: TaskRef & {
  editor: Editor; preferenceKey?: string; close: () => void; saved: () => void
}) {
  const thread = editor.kind === 'add' ? undefined : editor.thread
  const stop = editor.kind === 'stop'
  const disconnect = editor.kind === 'disconnect'
  const name = thread && slackChannelLabel(thread.channel)
  const [{ mode, history }, setChoices] = useState<LinkChoices>(() =>
    thread ? { mode: thread.mode, history: false } : readLinkChoices(preferenceKey),
  )
  const [permalink, setPermalink] = useState('')
  const urlId = useId()
  const mutation = useMutation({
    mutationFn: () => {
      if (editor.kind === 'disconnect') return slackService.disconnectTaskThread(workspaceId, taskId, editor.thread.id)
      return slackService.saveTaskThread(workspaceId, taskId, {
        mode: stop ? 'linked' : mode,
        permalink: thread ? undefined : permalink.trim(),
        import_history: !stop && mode !== 'linked' && history,
      }, thread?.id)
    },
    onSuccess: () => { saved(); close() },
  })
  function choose(next: LinkChoices) {
    setChoices(next)
    mutation.reset()
    if (preferenceKey) {
      try { localStorage.setItem(preferenceKey, JSON.stringify(next)) } catch { /* Keep the form usable without storage. */ }
    }
  }
  const title = disconnect ? `Disconnect ${name}?` : stop ? `Stop syncing ${name}?` : thread ? `Sync settings for ${name}` : 'Link a Slack thread'
  const submit = disconnect ? 'Disconnect' : stop ? 'Stop syncing' : thread ? 'Save changes' : 'Link thread'

  return (
    <Dialog open onOpenChange={open => { if (!open && !mutation.isPending) close() }}>
      <DialogContent className="max-h-[90dvh] grid-cols-1 overflow-y-auto sm:max-w-md">
        <DialogHeader>
          <DialogTitle className="break-words">{title}</DialogTitle>
          <DialogDescription>
            {disconnect ? 'This removes the link and stops syncing. Existing comments stay in Helpin.'
              : stop ? 'The link and existing comments will stay here. New replies will stay where they were posted.'
                : 'Choose how this thread connects to the task. Other threads keep their own settings.'}
          </DialogDescription>
        </DialogHeader>
        <form className="space-y-5" onSubmit={event => { event.preventDefault(); mutation.mutate() }}>
          {!thread && (
            <div className="space-y-1">
              <label className="text-sm font-medium" htmlFor={urlId}>Slack message link</label>
              <QuietUnderlineInput id={urlId} autoFocus type="url" required placeholder="https://workspace.slack.com/archives/…"
                value={permalink} onChange={event => setPermalink(event.target.value)} />
            </div>
          )}
          {!disconnect && !stop && (
            <fieldset className="space-y-3" disabled={mutation.isPending}>
              <legend className="sr-only">Thread sharing</legend>
              {modes.map(option => (
                <label key={option.value} className="flex cursor-pointer items-start gap-2.5">
                  <input type="radio" name="sharing" className="mt-1 size-3.5 shrink-0 accent-foreground" value={option.value}
                    checked={mode === option.value} onChange={() => choose({ mode: option.value, history })} />
                  <span>
                    <span className="block text-sm font-medium">{option.title}</span>
                    <span className="block text-xs leading-relaxed text-muted-foreground">{option.description}</span>
                  </span>
                </label>
              ))}
              {mode !== 'linked' && (
                <div className="space-y-2 border-t border-border/60 pt-3">
                  <label className="flex cursor-pointer items-center gap-2 text-sm">
                    <Checkbox checked={history} onCheckedChange={checked => choose({ mode, history: checked === true })} />
                    Include earlier Slack replies
                  </label>
                  <p className="text-xs leading-relaxed text-muted-foreground">
                    Only replies from linked task editors are imported. Everyone who can view the task can read them.
                  </p>
                  {mode === 'two_way' && (
                    <p role="status" className="text-xs leading-relaxed text-foreground">
                      Anyone who can read {thread ? name : 'this Slack channel'} can see the task title, status, priority, type, severity, due date, blocked status and replies in this discussion, even without a Helpin account. Replies and changes show who made them.
                    </p>
                  )}
                </div>
              )}
            </fieldset>
          )}
          {mutation.error && <p role="alert" className="text-sm text-destructive">{mutation.error.message}</p>}
          <DialogFooter>
            <QuietTextAction type="button" disabled={mutation.isPending} onClick={close}>Cancel</QuietTextAction>
            <QuietPrimaryAction type="submit" disabled={mutation.isPending || (!thread && !permalink.trim())}>
              {mutation.isPending ? 'Saving…' : submit}
            </QuietPrimaryAction>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
