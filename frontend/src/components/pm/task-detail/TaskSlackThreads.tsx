import { useId, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { QuietIconAction, QuietPrimaryAction, QuietTextAction, QuietUnderlineInput } from '@/components/design-system/quiet'
import { SlackSourceLabel, slackMessageOrigin } from '@/components/support/SlackMessageSource'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { QuickTooltip } from '@/components/ui/quick-tooltip'
import { useTaskSlackThreads } from '@/hooks/queries/useTaskSlackThreads'
import { ArrowUpRight01Icon, MoreHorizontalIcon, PlusSignIcon, SlackIcon } from '@/lib/icons'
import { slackService, type SlackSyncMode, type SlackTaskThread } from '@/lib/services/slackService'
import { slackChannelLabel } from '@/lib/supportChannels'

type TaskRef = { workspaceId: string; taskId: string }
type Editor = { kind: 'add' } | { kind: 'edit' | 'disconnect' | 'stop'; thread: SlackTaskThread }

const modes = [
  { value: 'linked', title: 'Link only', description: 'Keep a shortcut to Slack. No messages are copied.' },
  { value: 'import', title: 'Import replies', description: 'Bring new Slack replies into this task. Helpin replies stay here.' },
  { value: 'two_way', title: 'Two-way sync', description: 'Share replies in both directions. Only replies in this discussion go to Slack.' },
] as const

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
    label = thread.can_send ? `Replies sync to ${name}` : `${name} · ${status(thread)}`
  } else if (thread) {
    label = `${name} · ${status(thread)} · Replies stay in Helpin`
  }
  return <SlackSourceLabel href={href} label={label} />
}

export function TaskSlackThreads({ workspaceId, taskId, canEdit, onChange, onOpenDiscussion }: TaskRef & {
  canEdit: boolean; onChange: () => void; onOpenDiscussion: (id: string) => void
}) {
  const { data, refetch } = useTaskSlackThreads(workspaceId, taskId, true)
  const [editor, setEditor] = useState<Editor>()
  if (!data?.connected || (!canEdit && !data.threads.length)) return null

  return (
    <>
      <div className="my-2 h-px bg-border/60" />
      <section aria-label="Slack threads">
        <div className="flex items-center justify-between gap-1.5">
          <h3 className="text-[12.5px] font-semibold uppercase tracking-wide text-foreground/70">Slack threads</h3>
          {data.threads.length > 0 && <span className="text-xs text-muted-foreground">({data.threads.length})</span>}
          <div className="flex-1" />
          {canEdit && (
            <QuickTooltip label="Link a Slack thread">
              <QuietIconAction aria-label="Link a Slack thread" className="size-6" onClick={() => setEditor({ kind: 'add' })}>
                <PlusSignIcon className="size-3.5" />
              </QuietIconAction>
            </QuickTooltip>
          )}
        </div>
        <ul className="divide-y divide-border/40">
          {data.threads.map(thread => {
            const name = slackChannelLabel(thread.channel)
            const label = status(thread)
            return (
              <li key={thread.id} className="flex items-center gap-2 py-2">
                <SlackIcon className="size-4 shrink-0 text-muted-foreground" />
                <div className="min-w-0 flex-1">
                  {slackMessageOrigin(thread.permalink) ? (
                    <a className="flex w-fit max-w-full items-center gap-1 text-[13px] font-medium hover:underline" href={thread.permalink}
                      target="_blank" rel="noopener noreferrer" aria-label={`Open ${name} in Slack`}>
                      <span className="truncate">{name}</span>
                      <ArrowUpRight01Icon className="size-3 shrink-0 text-muted-foreground" />
                    </a>
                  ) : <div className="truncate text-[13px] font-medium">{name}</div>}
                  <div className="mt-0.5 flex flex-wrap items-center gap-x-1.5 text-xs text-muted-foreground">
                    <span>{label}</span>
                    {thread.comment_id && <>
                      <span aria-hidden="true">·</span>
                      <a className="hover:text-foreground hover:underline" href={`#comment-${thread.comment_id}`}
                        onClick={() => { if (thread.comment_id) onOpenDiscussion(thread.comment_id) }}>
                        {thread.replies === 0 ? 'View discussion' : `${thread.replies} ${thread.replies === 1 ? 'reply' : 'replies'}`}
                      </a>
                    </>}
                  </div>
                </div>
                {canEdit && (
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <QuietIconAction aria-label={`Manage ${name} thread`} className="size-6"><MoreHorizontalIcon /></QuietIconAction>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end">
                      <DropdownMenuItem onSelect={() => setEditor({ kind: 'edit', thread })}>Sync settings</DropdownMenuItem>
                      {thread.mode !== 'linked' && <DropdownMenuItem onSelect={() => setEditor({ kind: 'stop', thread })}>Stop syncing</DropdownMenuItem>}
                      <DropdownMenuSeparator />
                      <DropdownMenuItem variant="destructive" onSelect={() => setEditor({ kind: 'disconnect', thread })}>Disconnect thread</DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                )}
              </li>
            )
          })}
        </ul>
        {canEdit && editor && (
          <ThreadDialog workspaceId={workspaceId} taskId={taskId} editor={editor} close={() => setEditor(undefined)}
            saved={() => { void refetch(); onChange() }} />
        )}
      </section>
    </>
  )
}

function ThreadDialog({ workspaceId, taskId, editor, close, saved }: TaskRef & {
  editor: Editor; close: () => void; saved: () => void
}) {
  const thread = editor.kind === 'add' ? undefined : editor.thread
  const stop = editor.kind === 'stop'
  const disconnect = editor.kind === 'disconnect'
  const name = thread && slackChannelLabel(thread.channel)
  const [mode, setMode] = useState<SlackSyncMode>(thread?.mode ?? 'linked')
  const [permalink, setPermalink] = useState('')
  const [history, setHistory] = useState(false)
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
            <fieldset className="space-y-3">
              <legend className="sr-only">Thread sharing</legend>
              {modes.map(option => (
                <label key={option.value} className="flex cursor-pointer items-start gap-2.5">
                  <input type="radio" name="sharing" className="mt-1 size-3.5 shrink-0 accent-foreground" value={option.value}
                    checked={mode === option.value} onChange={() => { setMode(option.value); mutation.reset() }} />
                  <span>
                    <span className="block text-sm font-medium">{option.title}</span>
                    <span className="block text-xs leading-relaxed text-muted-foreground">{option.description}</span>
                  </span>
                </label>
              ))}
              {mode !== 'linked' && (
                <div className="space-y-2 border-t border-border/60 pt-3">
                  <label className="flex cursor-pointer items-center gap-2 text-sm">
                    <Checkbox checked={history} onCheckedChange={checked => setHistory(checked === true)} />
                    Include earlier Slack replies
                  </label>
                  <p className="text-xs leading-relaxed text-muted-foreground">
                    Only replies from linked task editors are imported. Everyone who can view the task can read them.
                    {mode === 'two_way' && ' Task title and status are also shared. Everyone in the private channel needs task access.'}
                  </p>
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
