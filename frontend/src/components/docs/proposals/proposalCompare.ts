import type { DocsChangeProposal, DocsBlock, DocsProposalDecision } from '@/lib/docsTypes'
import { diffLines } from '@/lib/markdownDiff'
import {
  proposalNodeText as text,
  asProposalBlockNode,
  type ProposalBlockNode as Node,
} from '../proposalPreview'

export type Pair = { left?: Node; right?: Node }
export const children = (n?: Node) => n?.content ?? []
const key = (n: Node) => text(children(n)[0] ?? null).trim()
export const fingerprint = (v: unknown) =>
  JSON.stringify(v, (_, o) =>
    o && typeof o === 'object' && !Array.isArray(o)
      ? Object.fromEntries(
          Object.keys(o)
            .sort()
            .map((k) => [k, o[k]]),
        )
      : o,
  )
function visibleNode(n?: Node): Node | undefined {
  if (!n) return n
  const attrs = { ...n.attrs }
  delete attrs.blockId
  return {
    ...n,
    attrs: Object.keys(attrs).length ? attrs : undefined,
    content: n.type === 'doc' ? children(n).map((c) => visibleNode(c)!) : n.content,
  }
}
export const equal = (a?: Node, b?: Node) =>
  a === b || fingerprint(visibleNode(a)) === fingerprint(visibleNode(b))

export function reviewIssue(p: DocsChangeProposal, blocks?: DocsBlock[], current?: unknown) {
  if (p.status !== 'pending') return ''
  if (p.scope === 'document') {
    if ((current || p.base_markdown) && !p.base_content)
      return 'This older proposal has no verified original. Request a fresh proposal before replacing the draft.'
    if (current !== undefined && fingerprint(p.base_content) !== fingerprint(current))
      return 'The draft changed. Request a fresh proposal to preserve the latest edits.'
  } else if (blocks) {
    const block = blocks.find((b) => b.id === p.block_id)
    if (!block) return 'The target block is missing. Request a new proposal for the current draft.'
    if (p.scope !== 'insert_after' && block.revision !== p.revision)
      return 'The target block changed. Request a fresh proposal before accepting.'
  }
  return ''
}

export function sides(p: DocsChangeProposal, live?: unknown): Pair {
  const left = p.scope === 'insert_after' ? undefined : asProposalBlockNode(p.base_content ?? live)
  const right = p.scope === 'delete_block' ? undefined : asProposalBlockNode(p.content)
  return { left: left?.type ? left : undefined, right: right?.type ? right : undefined }
}

// Preserve sequence. For a table, never zip unmatched rows by index.
// For prose, use exact anchors first and pair only compatible runs.
export function align(a: Node[], b: Node[], rows = false): Pair[] {
  const id = (n: Node) => (rows ? key(n) : n.type + '|' + text(n))
  const result: Pair[] = []
  let i = 0,
    j = 0
  let old: Node[] = [],
    next: Node[] = []
  function flush() {
    if (!rows && old.length && next.length) {
      // Align edits around an inserted list item by matching common opening words.
      let x = 0,
        y = 0
      const first = (n: Node) => text(n).trim().split(/\s+/, 1)[0]
      while (x < old.length && y < next.length) {
        const l = old[x]!,
          r = next[y]!
        if (next.length - y > old.length - x && first(l) !== first(r) && first(l) === first(next[y + 1]!)) {
          result.push({ right: r })
          y++
          continue
        }
        if (old.length - x > next.length - y && first(l) !== first(r) && first(r) === first(old[x + 1]!)) {
          result.push({ left: l })
          x++
          continue
        }
        result.push({ left: l, right: r })
        x++
        y++
      }
      old = old.slice(x)
      next = next.slice(y)
    }
    old.forEach((left) => result.push({ left }))
    next.forEach((right) => result.push({ right }))
    old = []
    next = []
  }
  for (const op of diffLines(a.map(id), b.map(id))) {
    if (op.kind === 'deleted') old.push(a[i++]!)
    else if (op.kind === 'added') next.push(b[j++]!)
    else {
      flush()
      result.push({ left: a[i++], right: b[j++] })
    }
  }
  flush()
  return result
}

export function tableRows(a: Node, b: Node) {
  const l = children(a),
    r = children(b)
  const header = (n: Node) => children(n)[0]?.type === 'tableHeader'
  if (!l.length || !r.length || header(l[0]!) !== header(r[0]!)) return null
  const width = children(l[0]).length
  const start = header(l[0]!) ? 1 : 0
  const valid = (rows: Node[]) => {
    const ids = rows.slice(start).map(key)
    return (
      ids.every(Boolean) &&
      new Set(ids).size === ids.length &&
      rows.every(
        (row) =>
          children(row).length === width &&
          children(row).every(
            (c) => Number(c.attrs?.colspan ?? 1) === 1 && Number(c.attrs?.rowspan ?? 1) === 1,
          ),
      )
    )
  }
  if (!valid(l) || !valid(r)) return null
  // A reordered header would make positional comparisons misleading.
  if (
    start &&
    children(l[0]).some(
      (c, i) => text(c) !== text(children(r[0])[i]!) && children(r[0]).some((d) => text(c) === text(d)),
    )
  )
    return null
  return [...(start ? [{ left: l[0], right: r[0] }] : []), ...align(l.slice(start), r.slice(start), true)]
}

export function describe(p: DocsChangeProposal, current?: unknown) {
  const { left, right } = sides(p, current)
  if (left?.type === 'table' && right?.type === 'table') {
    const rows = tableRows(left, right)
    if (rows) {
      let edited = 0,
        added = 0,
        removed = 0
      for (const { left: l, right: r } of rows) {
        if (!l) added++
        else if (!r) removed++
        else edited += children(l).filter((c, i) => !equal(c, children(r)[i])).length
      }
      const count = (n: number, name: string, v: string) =>
        n ? `${n} ${name}${n === 1 ? '' : 's'} ${v}` : ''
      const labels = [
        count(edited, 'cell', 'edited'),
        count(added, 'row', 'added'),
        count(removed, 'row', 'removed'),
      ].filter(Boolean)
      return labels.length ? labels : ['Table']
    }
  }
  return undefined
}

type Unit = Omit<DocsProposalDecision, 'action'> & { label: string }
export type Units = Map<Node, Unit>

// A missing node refers to a gap in its parent's sequence. Count only real
// children on each side to preserve the original server indices.
export function reviewUnits(pair: Pair, scope: string): Units {
  const units: Units = new Map()
  function collect({ left, right }: Pair, before: number[], after: number[]) {
    const node = right ?? left
    if (!node || equal(left, right)) return
    const both = left && right && left.type === right.type
    const doc = node.type === 'doc' && (both || scope === 'insert_after')
    const list = both && ['bulletList', 'orderedList', 'taskList'].includes(node.type ?? '')
    const table = both && node.type === 'table'
    const pairs = table
      ? tableRows(left!, right!)
      : doc || list
        ? align(children(left), children(right))
        : null
    if (pairs && before.length < 2) {
      let i = 0,
        j = 0
      for (const entry of pairs) {
        collect(entry, [...before, i], [...after, j])
        if (entry.left) i++
        if (entry.right) j++
      }
      return
    }
    const label =
      node.type === 'tableRow'
        ? 'row ' + key(node)
        : node.type === 'listItem' || node.type === 'taskItem'
          ? 'list item'
          : node.type === 'paragraph'
            ? 'paragraph'
            : 'change'
    units.set(node, {
      label: node.type === 'tableRow' ? label : label + ' ' + (units.size + 1),
      before,
      after,
      kind: !left ? 'add' : !right ? 'remove' : 'replace',
    })
  }
  collect(pair, [], [])
  return units
}
