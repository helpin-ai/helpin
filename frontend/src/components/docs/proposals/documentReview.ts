import type { DocsBlock, DocsChangeProposal } from '@/lib/docsTypes'
import {
  asProposalBlockNode,
  proposalNodeText,
  proposalScopeLabel,
  proposalDiffRows,
} from '../proposalPreview'
import { sides, reviewIssue, describe, reviewUnits, equal } from './proposalCompare'

const names: Record<string, string> = {
  table: 'Table',
  bulletList: 'List',
  orderedList: 'Numbered list',
  taskList: 'Checklist',
  heading: 'Heading',
  paragraph: 'Paragraph',
  codeBlock: 'Code',
  image: 'Image',
  resizableImage: 'Image',
}

export function inArticleOrder(proposals: DocsChangeProposal[], blocks?: DocsBlock[]) {
  const positions = new Map(blocks?.map((b, i) => [b.id, i]))
  const order = (p: DocsChangeProposal) =>
    p.scope === 'document' ? -1 : (positions.get(p.block_id ?? '') ?? Infinity)
  return [...proposals].sort(
    (a, b) => order(a) - order(b) || a.created_at.localeCompare(b.created_at) || a.id.localeCompare(b.id),
  )
}

// Each entry owns its original decision paths. The offset is only for the
// article-wide navigator and is never sent as a position in the stored JSON.
export function documentReview(
  selected: DocsChangeProposal,
  pending: DocsChangeProposal[],
  blocks?: DocsBlock[],
  current?: unknown,
  fallback = '',
) {
  const proposals = inArticleOrder(
    selected.status === 'pending'
      ? [
          ...pending.filter(
            (p) => p.status === 'pending' && p.id !== selected.id && p.document_id === selected.document_id,
          ),
          selected,
        ]
      : [selected],
    blocks,
  )
  const locations = new Map(blocks?.map((b) => [b.id, b]))
  const headings = new Map<string, string>()
  const sections = new Map<string, string>()
  let sectionId = ''
  let heading = ''
  blocks?.forEach((b) => {
    if (b.type === 'heading') {
      heading = proposalNodeText(asProposalBlockNode(b.content)).trim()
      sectionId = b.id
    }
    sections.set(b.id, sectionId)
    headings.set(b.id, heading)
  })
  const hasDocument = proposals.some((p) => p.scope === 'document')
  const totals = { replace: 0, add: 0, remove: 0 }
  let count = 0
  const targets = new Map<string, number>()
  for (const p of proposals) if (p.block_id) targets.set(p.block_id, (targets.get(p.block_id) ?? 0) + 1)
  const entries = proposals.map((p) => {
    const block = p.scope === 'document' ? undefined : locations.get(p.block_id ?? '')
    const live = p.scope === 'document' ? current : block?.content
    const pair = sides(p, live)
    const base = p.base_markdown || block?.content_text || (p.id === selected.id ? fallback : '')
    const structured =
      (p.scope === 'insert_after' || !!pair.left || (p.scope === 'document' && !base)) &&
      (p.scope === 'delete_block' || !!pair.right)
    const rows = structured ? [] : proposalDiffRows(p.scope, base, p.content_markdown ?? '')
    const unchanged = structured ? equal(pair.left, pair.right) : rows.every((r) => r.kind === 'kept')
    const units = reviewUnits(pair, p.scope)
    const issue = reviewIssue(p, blocks, current)
    const overlap = proposals.length > 1 && (hasDocument || (targets.get(p.block_id ?? '') ?? 0) > 1)
    const instruction =
      /\b(?:discard|reject|ignore|supersedes?|in place of)\b.{0,60}\b(?:proposal|suggestion)\b/i.test(
        p.content_markdown,
      )
    // An insertion can start a section of its own. Its anchor still belongs
    // to the previous section and is only used to place the edit.
    const first = pair.right?.type === 'doc' ? pair.right.content?.[0] : pair.right
    const insertedTitle =
      p.scope === 'insert_after' && first?.type === 'heading' ? proposalNodeText(first).trim() : ''
    const kind = p.scope === 'insert_after' ? first?.type : (block?.type ?? pair.right?.type)
    const title =
      insertedTitle ||
      headings.get(block?.id ?? '') ||
      (p.scope === 'block' && kind && names[kind]) ||
      proposalScopeLabel(p.scope)
    const start = count
    if (!unchanged) {
      if (structured && units.size) for (const unit of units.values()) totals[unit.kind]++
      else totals[p.scope === 'insert_after' ? 'add' : p.scope === 'delete_block' ? 'remove' : 'replace']++
      count += structured ? Math.max(1, units.size) : 1
    }
    return {
      p,
      block,
      pair,
      base,
      structured,
      rows,
      units,
      issue,
      overlap,
      instruction,
      unchanged,
      kind,
      title,
      section: insertedTitle ? p.id : sections.get(block?.id ?? '') || p.id,
      start,
      size: count - start,
    }
  })
  const summary =
    (entries.length === 1 ? describe(selected, entries[0]?.block?.content) : undefined) ??
    [
      totals.replace ? totals.replace + ' edited' : '',
      totals.add ? totals.add + ' added' : '',
      totals.remove ? totals.remove + ' removed' : '',
    ].filter(Boolean)
  const byBlock = new Map<string, typeof entries>()
  for (const entry of entries) {
    if (!entry.block) continue
    const items = byBlock.get(entry.block.id) ?? []
    items.push(entry)
    byBlock.set(entry.block.id, items)
  }
  // The change index follows the document hierarchy even when an agent
  // submitted the entire document as one replacement.
  const outline: { title: string; start: number; size: number }[] = []
  if (entries.length === 1 && hasDocument && entries[0]!.structured) {
    const { pair, units } = entries[0]!
    const sectionNames = (node: typeof pair.left) => {
      let name = 'Introduction'
      return (
        node?.content?.map((n) => {
          if (n.type === 'heading') name = proposalNodeText(n).trim() || name
          return name
        }) ?? []
      )
    }
    const before = sectionNames(pair.left),
      after = sectionNames(pair.right)
    let i = 0
    for (const unit of units.values()) {
      const title = (unit.kind === 'remove' ? before[unit.before[0]!] : after[unit.after[0]!]) || 'Article'
      const previous = outline.at(-1)
      if (previous?.title === title) previous.size++
      else outline.push({ title, start: i, size: 1 })
      i++
    }
  }
  return { entries, byBlock, summary, count, hasDocument, outline }
}
export type ReviewEntry = ReturnType<typeof documentReview>['entries'][number]
