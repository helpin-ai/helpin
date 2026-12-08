import type { WorkspaceSearchEntityType, WorkspaceSearchItem } from '@/lib/services/searchService';

/** Apps a search can be scoped to; an empty selection means every app. */
export type SearchAppId = 'support' | 'pm' | 'crm' | 'docs';

export const SEARCH_APPS: { id: SearchAppId; label: string; types: WorkspaceSearchEntityType[] }[] = [
  { id: 'support', label: 'Support', types: ['support_conversation'] },
  { id: 'pm', label: 'Projects', types: ['task', 'epic', 'sprint', 'objective'] },
  { id: 'crm', label: 'CRM', types: ['crm_contact', 'crm_company', 'crm_deal'] },
  { id: 'docs', label: 'Docs', types: ['document'] },
];

/** Result groups in display order. People only show when every app is searched. */
const SEARCH_ENTITY_ORDER: WorkspaceSearchEntityType[] = [
  'support_conversation',
  'task',
  'epic',
  'sprint',
  'objective',
  'document',
  'crm_contact',
  'crm_company',
  'crm_deal',
  'workspace_member',
];

export const SEARCH_ENTITY_LABELS: Record<WorkspaceSearchEntityType, string> = {
  support_conversation: 'Conversations',
  task: 'Tasks',
  epic: 'Epics',
  sprint: 'Sprints',
  objective: 'Objectives',
  document: 'Documents',
  crm_contact: 'Contacts',
  crm_company: 'Companies',
  crm_deal: 'Deals',
  workspace_member: 'People',
};

const APP_IDS = new Set<string>(SEARCH_APPS.map((app) => app.id));

/** Reads a comma-separated `apps` URL value, dropping unknown and duplicate ids. */
export function parseSearchApps(value: unknown): SearchAppId[] {
  if (typeof value !== 'string') return [];
  const out: SearchAppId[] = [];
  for (const raw of value.split(',')) {
    const id = raw.trim();
    if (APP_IDS.has(id) && !out.includes(id as SearchAppId)) out.push(id as SearchAppId);
  }
  return out;
}

export function serializeSearchApps(apps: SearchAppId[]): string | undefined {
  return apps.length > 0 ? apps.join(',') : undefined;
}

/** The app the user is in, used to preselect the search scope. */
export function searchAppFromPath(pathname: string, slug: string): SearchAppId | null {
  const prefix = `/w/${slug}/`;
  if (!slug || !pathname.startsWith(prefix)) return null;
  const section = pathname.slice(prefix.length).split('/')[0];
  if (section === 'support') return 'support';
  if (section === 'pm') return 'pm';
  if (section === 'crm') return 'crm';
  if (section === 'docs') return 'docs';
  return null;
}

/** Entity types searched for a scope, in display order. */
export function searchTypesForApps(apps: SearchAppId[]): WorkspaceSearchEntityType[] {
  if (apps.length === 0) return SEARCH_ENTITY_ORDER;
  const types = new Set(SEARCH_APPS.filter((app) => apps.includes(app.id)).flatMap((app) => app.types));
  return SEARCH_ENTITY_ORDER.filter((type) => types.has(type));
}

export function searchScopeLabel(apps: SearchAppId[]): string {
  if (apps.length === 0) return 'all apps';
  return SEARCH_APPS.filter((app) => apps.includes(app.id)).map((app) => app.label).join(', ');
}

export function isSearchEntityType(value: unknown): value is WorkspaceSearchEntityType {
  return typeof value === 'string' && (SEARCH_ENTITY_ORDER as string[]).includes(value);
}

/**
 * Where a result opens. Tasks use a full page load like the palette always has,
 * because the task panel is driven by the `?task=` param on the tasks page.
 */
export function searchResultHref(slug: string, item: Pick<WorkspaceSearchItem, 'entity_type' | 'id' | 'key'>): { href: string; fullReload?: boolean } {
  const base = `/w/${slug}`;
  switch (item.entity_type) {
    case 'support_conversation':
      return { href: `${base}/support/${item.id}` };
    case 'task':
      return { href: `${base}/pm/tasks?task=${encodeURIComponent(item.key || item.id)}`, fullReload: true };
    case 'epic':
      return { href: `${base}/pm/epics/${item.id}` };
    case 'sprint':
      return { href: `${base}/pm/sprints/${item.id}` };
    case 'objective':
      return { href: `${base}/pm/objectives/${item.id}` };
    case 'document':
      return { href: `${base}/docs/documents/${item.id}` };
    case 'crm_contact':
      return { href: `${base}/crm/contacts/${item.id}` };
    case 'crm_company':
      return { href: `${base}/crm/companies/${item.id}` };
    case 'crm_deal':
      return { href: `${base}/crm/deals/${item.id}` };
    case 'workspace_member':
      return { href: `${base}/settings/members` };
  }
}

/** Groups results by entity type in display order, keeping the server ranking inside each group. */
export function groupSearchResults(items: WorkspaceSearchItem[]): { type: WorkspaceSearchEntityType; items: WorkspaceSearchItem[] }[] {
  const byType = new Map<WorkspaceSearchEntityType, WorkspaceSearchItem[]>();
  for (const item of items) {
    const list = byType.get(item.entity_type) ?? [];
    list.push(item);
    byType.set(item.entity_type, list);
  }
  return SEARCH_ENTITY_ORDER.filter((type) => byType.has(type)).map((type) => ({ type, items: byType.get(type)! }));
}

/** Session key for the page to return to when the results page closes. */
export const searchReturnKey = (slug: string) => `search-return:${slug}`;

/** Context worth showing beside a result: skipped when it only repeats the title. */
export function showContext(item: Pick<WorkspaceSearchItem, 'title' | 'context'>): boolean {
  const context = item.context?.trim();
  return !!context && context.toLowerCase() !== item.title.trim().toLowerCase();
}
