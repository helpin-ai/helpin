import { Fragment, useMemo } from 'react'
import { FormDropdown } from '@/components/design-system/overlay-layout'
import type { QuietDropdownOption } from '@/components/design-system/quiet'
import { StoredIcon } from '@/components/ui/icon-picker'
import { QuickTooltip } from '@/components/ui/quick-tooltip'
import type { DocsCollection, DocsSpace } from '@/lib/docsTypes'
import { ArrowRight01Icon, BookOpen01Icon, Building03Icon, Folder01Icon, LockKeyIcon } from '@/lib/icons'
import { buildCollectionTreeOptions } from './CollectionTreePicker'
import { MAX_COLLECTION_DEPTH } from './docsCollectionTree'

function SpaceIcon({ space }: { space: DocsSpace }) {
  const Icon = space.type === 'external_capable' ? BookOpen01Icon : Building03Icon
  return space.icon
    ? <StoredIcon name={space.icon} className="size-4 shrink-0" />
    : <Icon className="size-4 shrink-0 text-quiet-text-secondary" />
}

interface SpaceFieldProps {
  spaces: DocsSpace[]
  value: string
  onChange: (spaceId: string) => void
  readOnly?: boolean
  loading?: boolean
  failed?: boolean
}

export function SpaceField({ spaces, value, onChange, readOnly, loading, failed }: SpaceFieldProps) {
  const current = spaces.find((space) => space.id === value)
  const status = loading ? 'Loading spaces…' : failed ? 'Couldn’t load spaces' : 'No spaces available'
  if (readOnly) {
    return (
      <div className="flex min-w-0 items-center justify-between gap-3 py-0.5">
        <span data-slot="label">Space</span>
        <div className="flex min-w-0 items-center gap-2 text-[13.5px]">
          {current && <SpaceIcon space={current} />}
          <span className="truncate">{current?.name ?? (loading || failed ? status : 'Current space')}</span>
          <QuickTooltip label="A collection stays in its original space.">
            <button type="button" aria-label="Space cannot be changed" className="grid size-6 shrink-0 cursor-help place-items-center rounded text-quiet-text-secondary">
              <LockKeyIcon className="size-3.5" />
            </button>
          </QuickTooltip>
        </div>
      </div>
    )
  }
  return (
    <FormDropdown
      id="docs-space"
      label="Space"
      disabled={!spaces.length}
      options={spaces.map((space) => ({ value: space.id, label: space.name, leading: <SpaceIcon space={space} /> }))}
      selected={current ? [current.id] : []}
      placeholder={spaces.length ? 'Choose a space' : status}
      onSelect={(next) => { if (next !== value) onChange(next) }}
      searchPlaceholder="Search spaces…"
    >
      {current && <><SpaceIcon space={current} /><span className="truncate">{current.name}</span></>}
    </FormDropdown>
  )
}

interface CollectionFieldProps {
  spaceId: string
  collections: DocsCollection[]
  value: string | null
  onChange: (id: string | null) => void
  parent?: boolean
  editingId?: string
  allowNone?: boolean
  loading?: boolean
  failed?: boolean
}

const NONE = '__none__'

export function CollectionField({
  spaceId, collections, value, onChange, parent, editingId, allowNone = true, loading, failed,
}: CollectionFieldProps) {
  const rows = useMemo(() => buildCollectionTreeOptions(spaceId, collections, editingId), [spaceId, collections, editingId])
  const current = rows.find((row) => row.id === value)
  const noneLabel = parent ? 'Top level' : 'Uncategorized'
  const hasChildren = !!editingId && collections.some((item) => item.parent_collection_id === editingId && !item.deleted_at)
  const limitHint = hasChildren
    ? 'A collection with subcollections must stay at the top level.'
    : 'Only top-level collections can have subcollections.'
  const options: QuietDropdownOption[] = rows.map((row) => {
    const limit = parent && (hasChildren || row.depth >= MAX_COLLECTION_DEPTH)
    return {
      value: row.id,
      label: row.name,
      keywords: [row.path, [...row.ancestors, row.name].join(' ')],
      leading: (
        <span className="inline-flex items-center gap-2 text-quiet-text-secondary" style={{ paddingLeft: row.depth * 13 }}>
          {row.depth > 0 && <span className="-mt-1 size-2 rounded-bl-[3px] border-b border-l border-quiet-field" />}
          <Folder01Icon className="size-3.5" />
        </span>
      ),
      disabled: limit,
      tooltip: limit ? limitHint : undefined,
      trailing: limit && <span className="shrink-0 text-xs text-quiet-text-tertiary">Level limit</span>,
    }
  })
  if (allowNone) options.unshift({ value: NONE, label: noneLabel, leading: <Folder01Icon className="size-3.5" /> })
  const unassigned = value === null && allowNone && !loading && !failed
  const placeholder = loading ? 'Loading collections…' : failed ? 'Couldn’t load collections'
    : options.length ? 'Choose a collection' : 'No collections available'

  return (
    <FormDropdown
      id={parent ? 'parent-collection' : 'doc-collection'}
      label={parent ? 'Parent collection' : 'Collection'}
      selected={current ? [current.id] : unassigned ? [NONE] : []}
      valueTitle={current?.path}
      options={options}
      onSelect={(next) => onChange(next === NONE ? null : next)}
      placeholder={placeholder}
      disabled={loading || failed || !options.length}
      empty="No matching collections."
      searchPlaceholder="Search collections…"
      searchMode="always"
      footer={parent && <span className="block px-2 py-1.5 text-xs leading-[18px] text-quiet-text-secondary">{limitHint}</span>}
    >
      {(current || unassigned) ? (
        <>
          <Folder01Icon className="size-4 shrink-0 text-quiet-text-secondary" />
          {current ? (
            <span className="inline-flex min-w-0 items-center gap-1.5">
              {current.ancestors.map((part, index) => (
                <Fragment key={index}>
                  <span className="shrink-[2] truncate text-quiet-text-secondary">{part}</span>
                  <ArrowRight01Icon className="size-3.5 shrink-0 text-quiet-text-secondary" />
                </Fragment>
              ))}
              <span className="truncate">{current.name}</span>
            </span>
          ) : noneLabel}
        </>
      ) : null}
    </FormDropdown>
  )
}
