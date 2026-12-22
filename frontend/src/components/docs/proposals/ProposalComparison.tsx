import { createContext, useContext, Fragment, useState, type ReactNode } from 'react'
import { Tick01Icon, Cancel01Icon, MinusSignIcon, PencilEdit01Icon, PlusSignIcon } from '@/lib/icons'
import type { DocsProposalDecision } from '@/lib/docsTypes'
import type { Units } from './proposalCompare'
import { QuickTooltip } from '@/components/ui/quick-tooltip'
import { Button } from '@/components/ui/button'
import { NwdiagBlock } from '@/components/editor/NwdiagBlock'
import { MermaidBlock } from '@/components/editor/MermaidBlock'
import { diffLines } from '@/lib/markdownDiff'
import {
  proposalPreviewKind,
  proposalNodeText as text,
  type ProposalBlockNode as Node,
} from '../proposalPreview'
import { ImagePane } from './ProposalImage'
import { align, children, equal, tableRows, fingerprint, type Pair } from './proposalCompare'
import './proposalComparison.css'

type Actions = { units?: Units; onDecision?: (decision: DocsProposalDecision) => void }
const Options = createContext<Actions & { compact: boolean; workspaceId?: string }>({ compact: false })

function Controls({ node }: { node: Node }) {
  const { units, onDecision } = useContext(Options)
  const unit = units?.get(node)
  if (!unit || !onDecision) return null
  const { label, ...selection } = unit
  return (
    <span className="proposal-actions">
      {(['reject', 'accept'] as const).map((action) => {
        const accept = action === 'accept'
        const title = accept ? 'Accept' : 'Reject'
        return (
          <QuickTooltip key={action} label={title}>
            <Button
              variant="ghost"
              size="icon-xs"
              className={
                accept
                  ? 'text-emerald-700 hover:bg-emerald-500/15 hover:text-emerald-800 dark:text-emerald-300 dark:hover:bg-emerald-400/20 dark:hover:text-emerald-200'
                  : 'text-rose-700 hover:bg-rose-500/15 hover:text-rose-800 dark:text-rose-300 dark:hover:bg-rose-400/20 dark:hover:text-rose-200'
              }
              aria-label={title + ' ' + label}
              onClick={() => onDecision({ ...selection, action })}
            >
              {accept ? <Tick01Icon className="size-4" /> : <Cancel01Icon className="size-4" />}
            </Button>
          </QuickTooltip>
        )
      })}
    </span>
  )
}

function DecisionBlock({ node, children: body }: { node?: Node; children: ReactNode }) {
  const { units, onDecision } = useContext(Options)
  if (!node || !units?.has(node)) return body
  return (
    <div className="proposal-unit" data-review-change="" data-edit="">
      {onDecision && <Controls node={node} />}
      {body}
    </div>
  )
}

function inline(node: Node) {
  let out: ReactNode = node.text
  for (const m of node.marks ?? []) {
    switch (m.type) {
      case 'bold':
        out = <strong>{out}</strong>
        break
      case 'italic':
        out = <em>{out}</em>
        break
      case 'code':
        out = <code>{out}</code>
        break
      case 'strike':
        out = <s>{out}</s>
        break
      case 'underline':
        out = <u>{out}</u>
        break
      case 'link':
        out = (
          <span className="text-primary underline">
            {out} <small>({String(m.attrs?.href ?? '')})</small>
          </span>
        )
        break
      case 'highlight':
        out = <mark>{out}</mark>
        break
      default:
        out = (
          <span>
            {out} <small>{m.type}</small>
          </span>
        )
    }
  }
  return out
}

function tokens(n: Node) {
  return children(n).flatMap((c) =>
    c.type === 'text'
      ? (c.text ?? '')
          .split(/(\s+|[\p{Script=Han}\p{Script=Hiragana}])/u)
          .filter(Boolean)
          .map((t) => ({ ...c, text: t }))
      : [c],
  )
}

function Words({ left, right }: { left: Node; right: Node }) {
  const a = tokens(left),
    b = tokens(right)
  let i = 0,
    j = 0
  const ops = diffLines(a.map(fingerprint), b.map(fingerprint))
  // Keep contiguous replacements together, including spaces and link labels.
  const groups: { kind: (typeof ops)[number]['kind']; nodes: Node[] }[] = []
  for (const { kind } of ops) {
    const node = kind === 'deleted' ? a[i++]! : b[j++]!
    if (kind === 'kept') i++
    if (groups.at(-1)?.kind !== kind) groups.push({ kind, nodes: [] })
    const nodes = groups.at(-1)!.nodes
    const prev = nodes.at(-1)
    if (node.type === 'text' && prev?.type === 'text' && fingerprint(prev.marks) === fingerprint(node.marks))
      prev.text = (prev.text ?? '') + node.text
    else nodes.push({ ...node })
  }
  // A shared space between two replacements should not split a phrase into two arrows.
  for (let k = groups.length - 3; k >= 2; k--) {
    const gap = groups[k]!
    if (gap.kind !== 'kept' || !gap.nodes.every((n) => n.type === 'text' && /^ +$/.test(n.text ?? '')))
      continue
    const old = groups[k - 2]!,
      updated = groups[k - 1]!,
      nextOld = groups[k + 1]!,
      nextUpdated = groups[k + 2]!
    if (
      old.kind !== 'deleted' ||
      updated.kind !== 'added' ||
      nextOld.kind !== 'deleted' ||
      nextUpdated.kind !== 'added'
    )
      continue
    old.nodes.push(...gap.nodes, ...nextOld.nodes)
    updated.nodes.push(...gap.nodes, ...nextUpdated.nodes)
    groups.splice(k, 3)
  }
  return groups.map(({ kind, nodes }, idx) => {
    const value = nodes.map((node, k) => (
      <Fragment key={k}>
        {node.type === 'text' ? (
          inline(node)
        ) : node.type === 'hardBreak' && kind !== 'kept' ? (
          '↵'
        ) : (
          <Rich right={node} clean />
        )}
      </Fragment>
    ))
    if (kind === 'kept') return <Fragment key={idx}>{value}</Fragment>
    if (kind === 'deleted')
      return (
        <del key={idx} data-edit="">
          {value}
        </del>
      )
    const replacement = groups[idx - 1]?.kind === 'deleted'
    return (
      <Fragment key={idx}>
        {replacement && (
          <span className="mx-1 text-muted-foreground" aria-hidden>
            →
          </span>
        )}
        <ins data-edit={replacement ? undefined : ''}>{value}</ins>
      </Fragment>
    )
  })
}

function ContextRun({
  count,
  children: body,
  columns,
}: {
  count: number
  children: ReactNode
  columns?: number
}) {
  const [open, setOpen] = useState(false)
  const control = (
    <Button
      size="sm"
      variant="ghost"
      className="w-full text-xs text-muted-foreground"
      aria-expanded={open}
      onClick={() => setOpen(!open)}
    >
      {open ? 'Hide' : 'Show'} {count} unchanged {columns ? 'rows' : 'blocks'}
    </Button>
  )
  return (
    <>
      {columns ? (
        <tr>
          <td colSpan={columns}>{control}</td>
        </tr>
      ) : (
        control
      )}
      {open && body}
    </>
  )
}

function sequence(
  pairs: Pair[],
  compact: boolean,
  render: (p: Pair, i: number) => ReactNode,
  columns?: number,
) {
  const output: ReactNode[] = []
  for (let i = 0; i < pairs.length; ) {
    let end = i
    if (compact) while (end < pairs.length && equal(pairs[end]!.left, pairs[end]!.right)) end++
    if (end - i >= 4) {
      output.push(
        render(pairs[i]!, i),
        <ContextRun key={'run' + i} count={end - i - 2} columns={columns}>
          {pairs.slice(i + 1, end - 1).map((p, k) => render(p, i + k + 1))}
        </ContextRun>,
        render(pairs[end - 1]!, end - 1),
      )
    } else for (let k = i; k < Math.max(i + 1, end); k++) output.push(render(pairs[k]!, k))
    i = Math.max(i + 1, end)
  }
  return output
}

function ChangeMarker({ kind, row = false }: { kind: 'added' | 'removed' | 'edited'; row?: boolean }) {
  const Icon = kind === 'added' ? PlusSignIcon : kind === 'removed' ? MinusSignIcon : PencilEdit01Icon
  const label = kind === 'added' ? 'Added' : kind === 'removed' ? 'Removed' : 'Edited'
  return (
    <span
      role="img"
      aria-label={row ? 'Row ' + kind : label}
      data-label={row ? undefined : label}
      className={
        kind === 'added'
          ? 'review-marker review-add'
          : kind === 'removed'
            ? 'review-marker review-remove'
            : 'review-marker review-edit'
      }
    >
      <Icon className="size-3" aria-hidden="true" />
    </span>
  )
}

function Grid({ left, right, clean }: Pair & { clean: boolean }) {
  const { compact } = useContext(Options)
  const rows =
    left && right
      ? tableRows(left, right)
      : children(right ?? left).map((row) => ({ right: row, left: undefined }))
  if (!rows)
    return (
      <>
        <p className="text-xs text-muted-foreground">
          Rows or columns cannot be matched reliably. Compare both tables.
        </p>
        <Both left={left} right={right} />
      </>
    )
  function row({ left: a, right: b }: Pair, i: number) {
    const kind = clean ? '' : !a ? 'added' : !b ? 'removed' : equal(a, b) ? '' : 'edited'
    return (
      <tr
        key={i}
        data-kind={kind}
        data-review-change={kind ? '' : undefined}
        data-edit={kind ? '' : undefined}
      >
        {children(b ?? a).map((cell, j) => {
          const Tag = cell.type === 'tableHeader' ? 'th' : 'td'
          const old = children(a)[j]
          const changed = a && b && !equal(old, cell)
          return (
            <Tag
              key={j}
              scope={Tag === 'th' ? 'col' : undefined}
              colSpan={Number(cell.attrs?.colspan ?? 1)}
              rowSpan={Number(cell.attrs?.rowspan ?? 1)}
              data-edit={changed ? '' : undefined}
            >
              {j === 0 && kind && <ChangeMarker kind={kind} row />}
              {kind && j === children(b ?? a).length - 1 && <Controls node={(b ?? a)!} />}
              <Rich left={changed ? old : undefined} right={cell} clean={!changed} />
            </Tag>
          )
        })}
      </tr>
    )
  }
  const header = children(rows[0]?.right ?? rows[0]?.left)[0]?.type === 'tableHeader'
  return (
    <div className="overflow-auto">
      <table>
        {header && <thead>{row(rows[0]!, -1)}</thead>}
        <tbody>
          {sequence(
            rows.slice(header ? 1 : 0),
            compact && !clean,
            row,
            children(rows[0]?.right ?? rows[0]?.left).length,
          )}
        </tbody>
      </table>
    </div>
  )
}

// A shared physical row keeps wrapped text and missing rows aligned, even
// when both sides need to scroll horizontally.
function SplitTable({ rows }: { rows: Pair[] }) {
  const width = children(rows[0]?.left ?? rows[0]?.right).length
  return (
    <div className="overflow-auto">
      <table>
        <thead>
          <tr>
            {['Original', 'Proposed'].map((label) => (
              <th key={label} scope="colgroup" colSpan={width}>
                {label}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map(({ left, right }, i) => (
            <tr key={i}>
              {[left, right].map((row, side) => {
                if (!row)
                  return (
                    <td key={side} colSpan={width} className="bg-muted/40 text-center">
                      —
                    </td>
                  )
                return children(row).map((cell, j) => {
                  const Tag = cell.type === 'tableHeader' ? 'th' : 'td'
                  const changed = !equal(children(left)[j], children(right)[j])
                  return (
                    <Tag
                      key={side + '-' + j}
                      data-kind={changed ? (side ? 'added' : 'removed') : undefined}
                      className={side && j === 0 ? 'border-l-2!' : ''}
                    >
                      <Rich right={cell} clean />
                    </Tag>
                  )
                })
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function Both({ left, right }: Pair) {
  if (left?.type === 'table' && right?.type === 'table') {
    const rows = tableRows(left, right)
    if (rows) return <SplitTable rows={rows} />
  }
  return (
    <div data-edit="" className="grid gap-3 @xl:grid-cols-2">
      {[left, right].map((n, i) => (
        <div key={i} className="min-w-0">
          <div className="mb-2 text-xs font-medium text-muted-foreground">{i ? 'Proposed' : 'Original'}</div>
          {n ? <Rich right={n} clean /> : '—'}
        </div>
      ))}
    </div>
  )
}

export function Rich({ left, right, clean = false }: Pair & { clean?: boolean }): ReactNode {
  const { compact, workspaceId } = useContext(Options)
  const n = right ?? left
  if (!n) return null
  if (left && right && equal(left, right)) return <Rich right={right} clean />
  if (!clean && (!left || !right))
    return (
      <div data-edit="" data-kind={left ? 'removed' : 'added'} className="my-1 border-l-2 px-3 py-1">
        <ChangeMarker kind={left ? 'removed' : 'added'} />
        <Rich right={n} clean />
      </div>
    )
  if (left && right && left.type !== right.type) return <Both left={left} right={right} />
  const media = proposalPreviewKind(null, n)
  if (media !== 'text') {
    if (left && right) return <Both left={left} right={right} />
    return (
      <figure>
        {media === 'image' ? (
          <ImagePane node={n} workspaceId={workspaceId} />
        ) : media === 'mermaid' ? (
          <MermaidBlock source={text(n)} />
        ) : (
          <NwdiagBlock source={text(n)} />
        )}
        <figcaption className="text-xs text-muted-foreground">
          {Object.entries(n.attrs ?? {})
            .filter(([k, v]) => v && k !== 'blockId')
            .map(([k, v]) => k + ' ' + String(v))
            .join(' · ')}
        </figcaption>
      </figure>
    )
  }
  if (n.type === 'table') return <Grid left={left} right={right} clean={clean} />
  if (n.type === 'hardBreak') return <br />
  if (n.type === 'horizontalRule') return <hr />
  if (n.type === 'text') return inline(n)
  const attrs = (v: Node) =>
    Object.fromEntries(Object.entries(v.attrs ?? {}).filter(([k, val]) => k !== 'blockId' && val != null))
  const metadata =
    left && right && fingerprint(attrs(left)) !== fingerprint(attrs(right)) ? (
      <small data-edit="" className="block">
        <del>{JSON.stringify(attrs(left))}</del> → <ins>{JSON.stringify(attrs(right))}</ins>
      </small>
    ) : null
  const render = (p: Pair, i: number) =>
    clean ? (
      <Rich key={i} {...p} clean />
    ) : (
      <DecisionBlock key={i} node={p.right ?? p.left}>
        <Rich {...p} />
      </DecisionBlock>
    )
  const body = () => {
    if (
      !children(n).length &&
      !children(left).length &&
      !['doc', 'paragraph', 'heading', 'codeBlock'].includes(n.type ?? '')
    )
      return (
        <code>
          {n.type} {JSON.stringify(n.attrs)}
        </code>
      )
    if (clean) return children(n).map((right, i) => render({ right }, i))
    if (left && right && ['paragraph', 'heading', 'codeBlock'].includes(n.type ?? ''))
      return <Words left={left} right={right} />
    const pairs = align(children(left), children(right))
    return sequence(pairs, compact && n.type === 'doc', render)
  }
  switch (n.type) {
    case 'heading': {
      const H = (['h1', 'h2', 'h3', 'h4', 'h5', 'h6'] as const)[Number(n.attrs?.level) - 1] ?? 'h2'
      return (
        <H>
          {metadata}
          {body()}
        </H>
      )
    }
    case 'paragraph':
      return (
        <p>
          {metadata}
          {body()}
        </p>
      )
    case 'bulletList':
    case 'taskList':
    case 'orderedList': {
      const List = n.type === 'orderedList' ? 'ol' : 'ul'
      const pairs = clean ? children(n).map((right) => ({ right })) : align(children(left), children(right))
      return (
        <>
          {metadata}
          <List start={Number(n.attrs?.start ?? 1)}>
            {pairs.map((pair: Pair, i) =>
              compact && !clean && equal(pair.left, pair.right) ? null : (
                <li key={i} value={compact && List === 'ol' ? Number(n.attrs?.start ?? 1) + i : undefined}>
                  {render(pair, i)}
                </li>
              ),
            )}
          </List>
        </>
      )
    }
    case 'codeBlock':
      return (
        <pre>
          {metadata}
          {body()}
        </pre>
      )
    case 'blockquote':
      return (
        <blockquote>
          {metadata}
          {body()}
        </blockquote>
      )
    default:
      return (
        <>
          {metadata}
          {n.type === 'taskItem' && (n.attrs?.checked ? '☑ ' : '☐ ')}
          {body()}
        </>
      )
  }
}

export function ProposalComparison({
  pair,
  mode,
  compact,
  workspaceId,
  context,
  units,
  onDecision,
}: Actions & {
  pair: Pair
  mode: string
  compact: boolean
  workspaceId?: string
  context?: Node
}) {
  return (
    <Options.Provider
      value={{
        compact,
        workspaceId,
        units: mode === 'Changes' ? units : undefined,
        onDecision: mode === 'Changes' ? onDecision : undefined,
      }}
    >
      <div className="proposal-rich @container">
        {context && (
          <div className="mb-3 border-b pb-3 text-muted-foreground">
            <small>Insert after</small>
            <Rich right={context} clean />
          </div>
        )}
        {mode === 'Changes' ? (
          <DecisionBlock node={pair.right ?? pair.left}>
            {!pair.left && pair.right?.type === 'doc' ? (
              children(pair.right).map((right, i) => (
                <DecisionBlock key={i} node={right}>
                  <Rich right={right} />
                </DecisionBlock>
              ))
            ) : (
              <Rich {...pair} />
            )}
          </DecisionBlock>
        ) : mode === 'Side by side' ? (
          <Both {...pair} />
        ) : (mode === 'Current' ? pair.left : pair.right) ? (
          <Rich right={mode === 'Current' ? pair.left : pair.right} clean />
        ) : (
          <p className="text-muted-foreground">
            {mode === 'Current' ? 'No existing content at this position.' : 'This block will be removed.'}
          </p>
        )}
      </div>
    </Options.Provider>
  )
}
