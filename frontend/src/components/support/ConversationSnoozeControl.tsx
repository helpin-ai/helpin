import { useEffect, useState } from 'react'
import { format } from 'date-fns'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useSnoozeConversation, useUnsnoozeConversation } from '@/hooks/queries/useSupportOperations'
import { Clock01Icon } from '@/lib/icons'
import type { SupportConversation } from '@/lib/pmTypes'
import { isSnoozedConversation } from '@/lib/supportInboxFilters'
import { onSupportShortcut, supportShortcutLabel } from '@/lib/supportShortcuts'
import { SnoozeMenu } from './SnoozeMenu'

/** Keep the same space in the toolbar whether or not a snooze is active. */
export function ConversationSnoozeControl({
  workspaceId,
  conversation,
  disabled,
}: {
  workspaceId: string
  conversation: Pick<SupportConversation, 'id' | 'status' | 'snoozed_until' | 'merged_into_id'>
  disabled?: boolean
}) {
  const snooze = useSnoozeConversation(workspaceId)
  const unsnooze = useUnsnoozeConversation(workspaceId)
  const [menuOpen, setMenuOpen] = useState(false)
  const closed = !!conversation.merged_into_id || conversation.status === 'resolved' || conversation.status === 'spam'
  const snoozed = isSnoozedConversation(conversation)

  // Z opens the snooze menu.
  useEffect(() => onSupportShortcut((detail) => {
    if (detail.action !== 'snooze' || detail.conversationId !== conversation.id || closed || disabled) return
    detail.handled = true
    setMenuOpen(true)
  }), [closed, conversation.id, disabled])

  if (closed) return null

  if (snoozed && conversation.snoozed_until) {
    const until = format(new Date(conversation.snoozed_until), "EEEE, MMM d 'at' HH:mm")
    const label = `Snoozed until ${until}`
    return (
      <DropdownMenu open={menuOpen} onOpenChange={setMenuOpen}>
        <Tooltip>
          <TooltipTrigger asChild>
            <DropdownMenuTrigger asChild>
              <Button
                size="sm"
                variant="outline"
                className="h-7 w-7 border-quiet-lifecycle/40 p-0 text-quiet-lifecycle hover:text-quiet-lifecycle aria-expanded:text-quiet-lifecycle"
                aria-label={label}
                data-testid="snoozed-indicator"
              >
                <Clock01Icon className="h-3.5 w-3.5" aria-hidden="true" />
              </Button>
            </DropdownMenuTrigger>
          </TooltipTrigger>
          {!menuOpen && <TooltipContent side="bottom">{label}</TooltipContent>}
        </Tooltip>
        <DropdownMenuContent align="end" className="w-56">
          <DropdownMenuLabel className="text-xs text-muted-foreground">
            Snoozed until
            <time className="block text-sm text-foreground" dateTime={conversation.snoozed_until}>{until}</time>
          </DropdownMenuLabel>
          <DropdownMenuItem
            disabled={disabled || unsnooze.isPending}
            onSelect={() => unsnooze.mutate({ conversationId: conversation.id })}
          >
            Unsnooze
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    )
  }

  return (
    <SnoozeMenu
      open={menuOpen}
      onOpenChange={setMenuOpen}
      disabled={disabled || snooze.isPending}
      onSnooze={(until) => snooze.mutate({ conversationId: conversation.id, until })}
      trigger={(
        <Button size="sm" variant="outline" className="h-7 w-7 p-0" disabled={disabled || snooze.isPending} aria-label="Snooze conversation" title={`Snooze (${supportShortcutLabel('snooze')})`}>
          <Clock01Icon className="h-3.5 w-3.5" />
        </Button>
      )}
    />
  )
}
