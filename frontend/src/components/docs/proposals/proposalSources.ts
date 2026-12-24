import { buildAutomationActivityPath, buildAutomationFlowsPath } from '@/lib/automationUi'
import type { DocsChangeProposal, DocsChangeProposalSource } from '@/lib/docsTypes'

export const sourceKinds = {
  document: 'Article',
  conversation: 'Conversation',
  coverage_gap: 'Coverage gap',
  agent_run: 'Run',
  url: 'Link',
}

export function flowHref(slug: string, flow: NonNullable<DocsChangeProposal['flow']>) {
  return buildAutomationFlowsPath(slug, { show_rule: flow.id, show_rule_title: flow.name })
}

export function proposalSourceHref(source: DocsChangeProposalSource, slug: string, canViewActivity: boolean) {
  const id = source.id?.trim()
  if (id && id !== '.' && id !== '..') {
    const key = encodeURIComponent(id)
    if (source.type === 'conversation') return `/w/${slug}/support/${key}`
    if (source.type === 'document') return `/w/${slug}/docs/documents/${key}`
    if (source.type === 'coverage_gap') return `/w/${slug}/support/improvements?item=${key}`
    if (source.type === 'agent_run')
      return canViewActivity ? buildAutomationActivityPath(slug, { run_id: id }) : null
  }
  if (!source.url || !/^https?:\/\//i.test(source.url)) return null
  try {
    const url = new URL(source.url)
    return url.username || url.password ? null : url.href
  } catch {
    return null
  }
}

export function pullRequestNumber(href: string) {
  return href.match(/^https?:\/\/github\.com\/[^/]+\/[^/]+\/pull\/(\d+)(?:[/?#]|$)/i)?.[1]
}
