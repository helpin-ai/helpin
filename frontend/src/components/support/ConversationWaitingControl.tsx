import { useEffect, useState } from 'react'
import {
  QuietDropdownRoot, QuietDropdownTrigger, QuietDropdownContent, QuietDropdownOptions,
  QuietDropdownGroup, QuietDropdownItem,
} from '@/components/design-system/quiet-dropdown'
import { useNow } from '@/hooks/useNow'
import { HourglassIcon, UndoIcon } from '@/lib/icons'
import type { ConversationStatus, SupportConversation } from '@/lib/pmTypes'
import { onSupportShortcut } from '@/lib/supportShortcuts'
import { cn } from '@/lib/utils'
import { waitingDuration, waitingOptions } from './conversationWaiting'
import { ThreadIconButton } from './ThreadIconButton'

export function ConversationWaitingControl({ conversation, disabled, onChange }: {
  conversation: Pick<SupportConversation, 'id' | 'status' | 'waiting_since' | 'merged_into_id'>
  disabled: boolean
  onChange: (status: ConversationStatus) => void
}) {
  const [open, setOpen] = useState(false)
  const now = useNow(!!conversation.waiting_since)
  const closed = !!conversation.merged_into_id || conversation.status === 'resolved' || conversation.status === 'spam'

  useEffect(() => onSupportShortcut((detail) => {
    if (detail.action !== 'waiting' || detail.conversationId !== conversation.id || closed || disabled || detail.handled) return
    detail.handled = true
    setOpen(true)
  }), [closed, conversation.id, disabled])

  if (closed) return null

  const active = waitingOptions.find(option => option.status === conversation.status)
  const duration = active && waitingDuration(conversation.waiting_since, now)
  const hint = duration ? active.label + ' for ' + duration.spoken : active?.label
  function select(status: ConversationStatus) {
    setOpen(false)
    if (!disabled && status !== conversation.status) onChange(status)
  }
  return (
    <QuietDropdownRoot open={open} onOpenChange={setOpen}>
      <QuietDropdownTrigger asChild>
        <ThreadIconButton
          label={active ? 'Change waiting status' : 'Mark as waiting'}
          icon={HourglassIcon} hint={hint} aria-description={hint} elapsedLabel={duration?.short}
          disabled={disabled} tone={active?.tone} shortcut="waiting"
        />
      </QuietDropdownTrigger>
      <QuietDropdownContent side="bottom" align="end" sideOffset={7} className={duration ? 'w-[304px]' : 'w-[244px]'}>
        <QuietDropdownOptions searchMode="off" aria-label="Waiting reason" defaultValue={active?.status}>
          <QuietDropdownGroup>
            {waitingOptions.map(({ status, label, icon: Icon, color }) => {
              const selected = active?.status === status
              return (
                <QuietDropdownItem key={status} value={status} aria-label={label}
                  data-checked={selected || undefined} aria-description={selected ? hint : undefined}
                  className="gap-2.5 px-2.5 py-2.5 data-[checked=true]:bg-muted"
                  onSelect={() => select(status)}
                >
                  <Icon className={cn('size-[17px]', color)} />
                  <span className="flex-1 font-medium">{label}</span>
                  {selected && duration && (
                    <span className={cn('whitespace-nowrap text-[11px] font-medium tabular-nums', color)}>{duration.precise}</span>
                  )}
                </QuietDropdownItem>
              )
            })}
          </QuietDropdownGroup>
          {active && (
            <QuietDropdownGroup className="border-t border-border">
              <QuietDropdownItem value="stop" onSelect={() => select('open')} className="gap-2.5 px-2.5 py-2 text-destructive data-selected:text-destructive">
                <UndoIcon className="size-4" />Stop waiting
              </QuietDropdownItem>
            </QuietDropdownGroup>
          )}
        </QuietDropdownOptions>
      </QuietDropdownContent>
    </QuietDropdownRoot>
  )
}
