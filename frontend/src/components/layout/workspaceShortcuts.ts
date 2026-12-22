import { createContext } from 'react'
import { isMacPlatform, KEYBOARD_SHORTCUTS_KEY } from '@/lib/keyboardShortcuts'
import { SUPPORT_SHORTCUTS, supportShortcutLabel } from '@/lib/supportShortcuts'
import type { WorkspaceModule } from '@/lib/types'

export const KeyboardShortcutsContext = createContext<{ open: boolean; show: () => void } | null>(null)

export type ShortcutGroup = 'workspace' | 'pm' | 'support' | 'docs' | 'crm' | 'agents'
type ShortcutRow = [description: string, keys: string]
export type ShortcutSection = { group: ShortcutGroup; rows: ShortcutRow[] }

export interface ShortcutScope {
  modules: readonly WorkspaceModule[]
  canUseAskAgents?: boolean
  supportDesktop?: boolean
}

// Keep one short list per module. Standard editing and navigation keys stay in context.
export function workspaceShortcutSections({ modules, canUseAskAgents, supportDesktop }: ShortcutScope, mac = isMacPlatform()) {
  const mod = mac ? '⌘' : 'Ctrl+'
  const submit = mod + 'Enter'
  const workspace: ShortcutRow[] = [
    ['Search your workspace', mod + 'K'],
    ['Switch workspace by position', mod + '1–9'],
  ]
  if (!supportDesktop) workspace.push(['Toggle sidebar', mod + 'B'])
  workspace.push(['Show keyboard shortcuts', KEYBOARD_SHORTCUTS_KEY])

  const sections: ShortcutSection[] = [{ group: 'workspace', rows: workspace }]
  if (modules.includes('pm')) {
    sections.push({ group: 'pm', rows: [
      ['Select a range of tasks', 'Shift + click'],
      ['Post a comment or update', submit],
    ] })
  }

  if (modules.includes('support')) {
    const rows = SUPPORT_SHORTCUTS.map<ShortcutRow>(({ action, label }) => [label, supportShortcutLabel(action, mac)])
    rows.push(['Find a saved reply', '!'], ['Send a reply or save a note', submit])
    sections.push({ group: 'support', rows })
  }

  if (modules.includes('docs')) {
    sections.push({ group: 'docs', rows: [
      ['Open the block menu', '/'],
      ['Set heading level', mac ? '⌘⌥1–6' : 'Ctrl+Alt+1–6'],
      ['Toggle Markdown source', mac ? '⌘⇧M' : 'Ctrl+Shift+M'],
    ] })
  }

  if (modules.includes('crm')) {
    sections.push({ group: 'crm', rows: [['Send an email or reply', submit]] })
  }

  if (canUseAskAgents) {
    sections.push({ group: 'agents', rows: [
      ['Open Ask Agents', '/'],
      ['Start a new chat with the panel open', 'N'],
    ] })
  }
  return sections
}
