import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import {
  BotIcon, Briefcase01Icon, ComputerIcon, File01Icon, FolderKanbanIcon, Layers01Icon,
  Message01Icon, Search01Icon, type IconComponent,
} from '@/lib/icons'
import { opensKeyboardShortcuts } from '@/lib/keyboardShortcuts'
import type { WorkspaceModule } from '@/lib/types'
import { cn } from '@/lib/utils'
import {
  KeyboardShortcutsContext, workspaceShortcutSections,
  type ShortcutGroup, type ShortcutScope, type ShortcutSection,
} from './workspaceShortcuts'

const groups = {
  all: { name: 'All shortcuts', icon: Layers01Icon },
  workspace: { name: 'Workspace', icon: ComputerIcon },
  pm: { name: 'Projects', icon: FolderKanbanIcon },
  support: { name: 'Support', icon: Message01Icon },
  docs: { name: 'Docs', icon: File01Icon },
  crm: { name: 'CRM', icon: Briefcase01Icon },
  agents: { name: 'Ask Agents', icon: BotIcon },
} satisfies Record<ShortcutGroup | 'all', { name: string; icon: IconComponent }>

type Filter = keyof typeof groups

function matchesKey(keys: string, query: string) {
  const normalize = (text: string) => text.toLowerCase().replace(/command|cmd|⌘|control/g, 'ctrl')
    .replace(/⇧/g, 'shift').replace(/option|⌥/g, 'alt').replace(/[+\s]/g, '')
  const needle = normalize(query)
  if (!needle) return false
  return keys.split(' / ').some(key => {
    const value = normalize(key)
    if (needle.length === 1 || /^(ctrl|shift|alt).+/.test(needle)) return value === needle
    return value.includes(needle)
  })
}

function ShortcutBrowser({ sections, currentModule }: { sections: ShortcutSection[]; currentModule?: WorkspaceModule | null }) {
  const available: Filter[] = ['all', ...sections.map(section => section.group)]
  const [selected, setSelected] = useState<Filter>(() => available.find(id => id === currentModule) ?? 'workspace')
  const [query, setQuery] = useState('')
  const search = query.trim().toLowerCase()
  const active = search ? 'all' : selected
  function selectGroup(id: Filter) {
    setSelected(id)
    setQuery('')
  }
  const visible = sections.flatMap(section => {
    if (active !== 'all' && active !== section.group) return []
    if (!search) return [section]
    const rows = section.rows.filter(([label, keys]) =>
      matchesKey(keys, search) || (search.length > 1 &&
        [groups[section.group].name, label].some(text => text.toLowerCase().includes(search))))
    return rows.length ? [{ ...section, rows }] : []
  })

  return (
    <>
      <DialogHeader className="gap-3 border-b border-border/70 px-5 pt-5 pb-3">
        <DialogTitle>Keyboard shortcuts</DialogTitle>
        <DialogDescription className="sr-only">Browse by module or search all shortcuts by action or key.</DialogDescription>
        <div className="relative">
          <Search01Icon className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input type="search" aria-label="Search keyboard shortcuts" placeholder="Search by action or key"
            value={query} onChange={event => setQuery(event.target.value)} className="rounded-lg pl-9" />
        </div>
      </DialogHeader>
      <div className="flex min-h-0 min-w-0 flex-col sm:flex-row">
        <div className="border-b border-border/70 px-5 py-2 sm:hidden">
          <Select value={active} onValueChange={id => selectGroup(id as Filter)}>
            <SelectTrigger aria-label="Shortcut module" className="w-full"><SelectValue /></SelectTrigger>
            <SelectContent>
              {available.map(id => <SelectItem key={id} value={id}>{groups[id].name}</SelectItem>)}
            </SelectContent>
          </Select>
        </div>
        <nav aria-label="Shortcut modules" className="hidden w-44 shrink-0 flex-col gap-0.5 overflow-auto border-r border-border/70 bg-muted/30 px-2 py-3 sm:flex">
          {available.map(id => {
            const { name, icon: Icon } = groups[id]
            return (
              <button key={id} type="button" aria-pressed={id === active}
                onClick={() => selectGroup(id)}
                className={cn(
                  'flex shrink-0 items-center gap-2 rounded-lg px-3 py-2 text-left text-sm whitespace-nowrap text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/40',
                  id === active && 'bg-muted font-medium text-foreground',
                )}>
                <Icon className="size-4" />{name}
              </button>
            )
          })}
        </nav>
        <div key={active + search} role="region" aria-label="Shortcut list" tabIndex={0}
          className="min-h-0 min-w-0 flex-1 space-y-5 overflow-y-auto overscroll-contain px-5 py-4 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring/40">
          {visible.map(({ group, rows }) => (
            <section key={group}>
              {active === 'all' && <h3 className="mb-1 text-xs font-medium text-muted-foreground">{groups[group].name}</h3>}
              <dl className="divide-y divide-border/60">
                {rows.map(([label, keys]) => (
                  <div key={label} className="flex items-center justify-between gap-3 py-2">
                    <dt className="text-sm">{label}</dt>
                    <dd className="shrink-0">
                      <kbd className="inline-flex min-w-6 justify-center rounded-md border border-border bg-muted/60 px-1.5 py-0.5 font-sans text-xs font-medium whitespace-nowrap">{keys}</kbd>
                    </dd>
                  </div>
                ))}
              </dl>
            </section>
          ))}
          {!visible.length && <p role="status" className="py-12 text-center text-sm text-muted-foreground">No matching shortcuts</p>}
        </div>
      </div>
    </>
  )
}

/** Keep the dialog outside the collapsible sidebar so ? works even when it is hidden. */
export function WorkspaceKeyboardShortcuts({ children, currentModule, modules, canUseAskAgents, supportDesktop }: ShortcutScope & {
  children: ReactNode
  currentModule?: WorkspaceModule | null
}) {
  const [open, setOpen] = useState(false)
  const show = useCallback(() => setOpen(true), [])
  const context = useMemo(() => ({ open, show }), [open, show])
  const sections = useMemo(() => workspaceShortcutSections({ modules, canUseAskAgents, supportDesktop }), [modules, canUseAskAgents, supportDesktop])

  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if (!opensKeyboardShortcuts(event)) return
      event.preventDefault()
      show()
    }
    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [show])

  return (
    <KeyboardShortcutsContext.Provider value={context}>
      {children}
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent variant="flush" className="h-[min(620px,90dvh)] max-w-full grid-cols-1 grid-rows-[auto_minmax(0,1fr)] overflow-hidden sm:max-w-[720px]">
          <ShortcutBrowser sections={sections} currentModule={currentModule} />
        </DialogContent>
      </Dialog>
    </KeyboardShortcutsContext.Provider>
  )
}
