import type { DocsRedirect } from './services/docsRedirectService';

const sourceLabels: Record<string, string> = {
  manual: 'Manual',
  mcp: 'MCP',
  cli: 'CLI',
  api: 'API',
  auto_article_move: 'Article move',
  auto_collection_rename: 'Collection rename',
  slug_change: 'Slug change',
  imported: 'All imports',
  helpscout: 'Help Scout',
  csv: 'CSV import',
  intercom: 'Intercom',
  zendesk: 'Zendesk',
  freshdesk: 'Freshdesk',
  crisp: 'Crisp',
  hubspot: 'HubSpot',
  llmstxt: 'llms.txt',
  nextra: 'Nextra',
  legacy: 'Manual (legacy)',
};

export const redirectSourceOptions = Object.entries(sourceLabels).map(([value, label]) => ({ value, label }));

export function redirectSourceLabel(redirect: Pick<DocsRedirect, 'type' | 'source_system'>) {
  const { type, source_system } = redirect;
  const system = source_system?.trim().toLowerCase();
  let source: string = type;
  if (type === 'imported') {
    if (!system) return 'Imported';
    source = system.replace(/_public$/, '');
  } else if (type === 'manual') {
    // Older manual records include tool calls with no recorded channel.
    source = system || 'legacy';
  }
  return Object.hasOwn(sourceLabels, source) ? sourceLabels[source] : source_system || type;
}
