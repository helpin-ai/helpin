import { useContext, type ReactElement } from 'react'
import { QuickTooltip } from '@/components/ui/quick-tooltip'
import { SupportShortcutsEnabled } from '@/hooks/useSupportInboxShortcuts'
import { supportShortcutLabel, type SupportShortcutAction } from '@/lib/supportShortcuts'

export function SupportShortcutTooltip({ label, action, children, menuOpen, side = 'top' }: {
  label: string
  action?: SupportShortcutAction
  children: ReactElement
  menuOpen?: boolean
  side?: 'top' | 'bottom'
}) {
  const enabled = useContext(SupportShortcutsEnabled)
  const shortcut = enabled && action ? supportShortcutLabel(action) : undefined
  return (
    <QuickTooltip label={label} shortcut={shortcut} side={side} hideContent={menuOpen}>
      {children}
    </QuickTooltip>
  )
}
