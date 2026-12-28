import { useEffect, useRef, useState } from 'react'
import { QuietSearchInput } from '@/components/design-system/quiet'
import { QuietDropdown } from '@/components/design-system/quiet-dropdown'
import { FilterSelectionFooter } from '@/components/design-system/filter-selection'
import { PMFilterBar } from '@/components/pm/PMFilterControls'
import { isShortcutBlockedTarget } from '@/lib/keyboardShortcuts'
import {
  ArrowDown01Icon,
  ArrowUpDownIcon,
  BookOpen01Icon,
  Bug01Icon,
  CheckListIcon,
  DatabaseIcon,
  Shield01Icon,
  Tag01Icon,
  WorkflowSquare01Icon,
  AlertCircleIcon,
} from '@/lib/icons'
import {
  categories,
  workStatuses,
  sortOptions,
  type ImprovementLocation,
} from '@/lib/services/supportImprovementsService'
import type { SupportCoverageGapListItem } from '@/lib/supportCoverageTypes'
import { Stamp } from './ImprovementTime'

const icons = {
  knowledge: BookOpen01Icon,
  action: WorkflowSquare01Icon,
  bug: Bug01Icon,
  policy: Shield01Icon,
  data: DatabaseIcon,
  other: AlertCircleIcon,
}
type Category = keyof typeof categories

function categoryOf(item: SupportCoverageGapListItem): Category {
  if (
    item.improvement_category &&
    Object.hasOwn(categories, item.improvement_category)
  )
    return item.improvement_category as Category
  if (item.gap_category === 'bug' || item.failure_mode === 'product_bug')
    return 'bug'
  if (item.gap_kind === 'content') return 'knowledge'
  return Object.hasOwn(categories, item.gap_kind)
    ? (item.gap_kind as Category)
    : 'other'
}

function typeLabel(item: SupportCoverageGapListItem, category: Category) {
  const { v1_gap_type: type, gap_category: kind, failure_mode: failure } = item
  switch (category) {
    case 'bug':
      return 'Bug'
    case 'data':
      return kind === 'incorrect_data' || failure === 'incorrect_data'
        ? 'AI used data incorrectly'
        : type === 'add_data' || kind === 'context'
          ? 'AI missing account data'
          : 'AI and account data'
    case 'action':
      if (
        kind === 'action_failed' ||
        failure === 'action_failed' ||
        failure === 'tool_error'
      )
        return 'AI action failed'
      if (kind === 'workflow' || type === 'improve_workflow')
        return 'AI workflow issue'
      return type === 'add_action'
        ? 'AI missing a capability'
        : 'AI action issue'
    case 'policy':
      return type === 'define_policy' ? 'Unclear policy' : 'Policy'
    case 'knowledge':
      if (kind === 'incorrect_knowledge') return 'Incorrect knowledge'
      if (kind === 'outdated_knowledge') return 'Outdated knowledge'
      if (kind === 'conflict' || type === 'outdated_or_conflicting_article')
        return 'Outdated or conflicting knowledge'
      if (kind === 'structure' || failure === 'no_retrieval')
        return 'AI missed existing guidance'
      if (type === 'missing_article' || type === 'create_article')
        return 'Missing knowledge'
      if (type === 'weak_article' || type === 'update_article')
        return 'Incomplete knowledge'
      return 'Knowledge'
    default:
      return 'Needs review'
  }
}
export function ImprovementType({
  item,
}: {
  item: SupportCoverageGapListItem
}) {
  const key = categoryOf(item)
  const Icon = icons[key]
  return (
    <span className={'type ' + key}>
      <Icon aria-hidden="true" />
      {typeLabel(item, key)}
    </span>
  )
}

const stages: Record<string, string> = {
  ...workStatuses,
  task: 'Task linked',
  archived: 'Article archived',
  task_archived: 'Task archived',
}
export function ImprovementRow({ item }: { item: SupportCoverageGapListItem }) {
  const stamp =
    item.status === 'open'
      ? item.last_seen_at
      : (item.closed_at ?? item.status_changed_at)
  const labels = Object.keys(stages).filter((k) =>
    item.work_statuses?.includes(k),
  )
  const stage = labels[0]
  return (
    <>
      <span className="rowtop">
        <span className="rowtitle">{item.title}</span>
        {stamp && <Stamp at={stamp} />}
      </span>
      <span className="rowmeta">
        <ImprovementType item={item} />
        {stage ? (
          <span
            className="stage"
            data-stage={stage}
            title={labels.map((k) => stages[k]).join(', ')}
          >
            {stages[stage]}
            {labels.length > 1 ? ' +' + (labels.length - 1) : ''}
          </span>
        ) : item.has_agent_chat ? (
          <span className="stage">Agent chat</span>
        ) : null}
        {!!item.human_after_ai_30d && (
          <span className="text-xs text-muted-foreground">
            Team replied after AI in {item.human_after_ai_30d.toLocaleString()}{' '}
            {item.human_after_ai_30d === 1 ? 'conversation' : 'conversations'}{' '}
            in the last 30 days
          </span>
        )}
      </span>
    </>
  )
}

const definitions = [
  {
    key: 'category' as const,
    label: 'Category',
    Icon: Tag01Icon,
    options: Object.entries(categories).map(([value, label]) => {
      const Icon = icons[value as Category]
      return {
        value,
        label,
        icon: (
          <span className={'size-4 impr-category ' + value}>
            <Icon className="size-4" />
          </span>
        ),
      }
    }),
  },
  {
    key: 'work' as const,
    label: 'Work status',
    Icon: CheckListIcon,
    options: Object.entries(workStatuses).map(([value, label]) => ({
      value,
      label,
      icon: (
        <span
          aria-hidden="true"
          className="impr-filter-dot"
          data-stage={value}
        />
      ),
    })),
  },
]
type Key = 'category' | 'work'
const searchShortcut = 'S'

export function ImprovementFilters({
  search,
  onChange,
}: {
  search: ImprovementLocation
  onChange: (values: ImprovementLocation) => void
}) {
  const values = { category: search.category ?? [], work: search.work ?? [] }
  const visible = new Set(
    definitions.filter((d) => values[d.key].length).map((d) => d.key),
  )
  const [query, setQuery] = useState(search.q ?? '')
  const [openFilter, setOpenFilter] = useState<Key | null>(null)
  const input = useRef<HTMLInputElement>(null)
  const sort = search.sort ?? 'priority'
  const orders: Record<string, string> = {
    ...sortOptions,
    priority: search.view ? 'Recently closed' : 'Priority',
  }
  const lastQuery = useRef(search.q)
  useEffect(() => {
    if (lastQuery.current !== search.q) {
      lastQuery.current = search.q
      setQuery(search.q ?? '')
    }
  }, [search.q])
  useEffect(() => {
    if (query === (search.q ?? '')) return
    const timer = window.setTimeout(
      () => onChange({ q: query || undefined }),
      250,
    )
    return () => window.clearTimeout(timer)
  }, [query, search.q, onChange])
  useEffect(() => {
    function focus(e: KeyboardEvent) {
      if (
        // Ask Agents handles / on document. Keep it as an alias when unclaimed.
        e.defaultPrevented ||
        e.isComposing ||
        e.repeat ||
        (e.key.toUpperCase() !== searchShortcut && e.key !== '/') ||
        e.metaKey ||
        e.ctrlKey ||
        e.altKey ||
        isShortcutBlockedTarget(e.target) ||
        document.querySelector(
          '[role="dialog"], [role="alertdialog"], [data-radix-popper-content-wrapper]',
        )
      )
        return
      e.preventDefault()
      input.current?.focus()
    }
    window.addEventListener('keydown', focus)
    return () => window.removeEventListener('keydown', focus)
  }, [])
  function toggle(key: Key, value: string) {
    const selected = values[key]
    const next = selected.includes(value)
      ? selected.filter((v) => v !== value)
      : [...selected, value]
    onChange({ [key]: next.length ? next : undefined, q: query || undefined })
  }
  return (
    <div
      className="list-tools"
      role="group"
      aria-label="Search, filter and sort improvements"
    >
      <div className="filters">
        <QuietSearchInput
          toolbar
          ref={input}
          placeholder="Search improvements"
          containerClassName="searchbox"
          maxLength={200}
          value={query}
          onValueChange={setQuery}
          onClear={() => onChange({ q: undefined })}
          shortcut={searchShortcut}
        />
        {definitions.map(({ key, label, Icon, options }) => (
          <QuietDropdown
            key={key}
            label={label}
            multiple
            selectedFirst
            selected={values[key]}
            open={openFilter === key}
            onOpenChange={open => setOpenFilter(open ? key : null)}
            footer={
              <FilterSelectionFooter
                label={label}
                count={values[key].length}
                onClear={() => onChange({ [key]: undefined, q: query || undefined })}
                onDone={() => setOpenFilter(null)}
              />
            }
            options={options.map(({ value, label, icon }) => ({
              value,
              label,
              leading: icon,
            }))}
            onSelect={(v) => toggle(key, v)}
            trigger={
              <button
                type="button"
                className="filterBtn"
                data-active={visible.has(key)}
              >
                <Icon aria-hidden="true" />
                {label}
                <ArrowDown01Icon aria-hidden="true" />
              </button>
            }
          />
        ))}
        <QuietDropdown
          label="Sort improvements"
          selected={[sort]}
          searchMode="off"
          options={Object.entries(orders).map(([value, label]) => ({
            value,
            label,
          }))}
          onSelect={(value) =>
            onChange({ sort: value === 'priority' ? undefined : value })
          }
          trigger={
            <button
              type="button"
              aria-label="Sort improvements"
              title={'Sorted by ' + orders[sort]}
              className="sortBtn"
              data-sorted={sort !== 'priority'}
            >
              <ArrowUpDownIcon />
              <span>Sort</span>
            </button>
          }
        />
      </div>
      {visible.size > 0 && (
        <div className="pills">
          <PMFilterBar
            definitions={definitions}
            values={values}
            visibleKeys={visible}
            onToggle={toggle}
            onClearAll={() =>
              onChange({ category: undefined, work: undefined })
            }
            onRemove={(key) => onChange({ [key]: undefined })}
          />
        </div>
      )}
    </div>
  )
}
