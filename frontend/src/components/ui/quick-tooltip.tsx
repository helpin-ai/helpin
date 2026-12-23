import { shortcutAriaLabel } from '@/lib/keyboardShortcuts'
import type { ReactNode } from 'react'
import { Tooltip, TooltipTrigger, TooltipContent } from '@/components/ui/tooltip'

interface QuickTooltipProps {
  label: string
  side?: 'top' | 'right' | 'bottom' | 'left'
  shortcut?: string
  hideContent?: boolean
  contentClassName?: string
  collisionPadding?: number
  children: ReactNode
}

export function QuickTooltip({ label, side = 'top', children, contentClassName, shortcut, hideContent, collisionPadding }: QuickTooltipProps) {
  return (
    <Tooltip>
      <TooltipTrigger asChild aria-keyshortcuts={shortcut ? shortcutAriaLabel(shortcut) : undefined}>{children}</TooltipTrigger>
      {!hideContent && (
        <TooltipContent side={side} sideOffset={shortcut ? 4 : undefined} collisionPadding={collisionPadding} className={contentClassName}
          aria-label={shortcut ? `${label} (${shortcut})` : undefined}>
          {label}
          {shortcut && <kbd className="ml-0.5 rounded border border-current/25 px-1 font-sans text-[11px] font-medium leading-4">{shortcut}</kbd>}
        </TooltipContent>
      )}
    </Tooltip>
  )
}
