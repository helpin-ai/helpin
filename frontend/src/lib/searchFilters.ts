import { PRIORITY_LABELS, STATUS_LABELS } from '@/components/support/constants';
import type { SupportConversationSearchParams } from '@/lib/pmTypes';
import type { WorkspaceSearchEntityType } from '@/lib/services/searchService';
import { SEARCH_APPS, SEARCH_ENTITY_LABELS, searchTypesForApps, type SearchAppId } from '@/lib/workspaceSearch';

/** Filters in the search box (`in:` only changes the app scope, so it is not one of these). */
export type SearchFilterKey = 'type' | 'is' | 'priority' | 'assignee' | 'inbox' | 'tag' | 'ai' | 'created' | 'from';
type TokenKey = SearchFilterKey | 'in';

export interface SearchFilter {
  key: SearchFilterKey;
  value: string;
  label: string;
}

export interface SearchFilterOption {
  value: string;
  label: string;
  /** What the user types after `key:`. */
  token: string;
}

export interface SearchFilterSources {
  tags: { id: string; name: string }[];
  mailboxes: { id: string; name: string }[];
}

/**
 * Filters in display order. `multi` values mean "any of", `single` keeps one value,
 * `text` is free text. Every filter except Type narrows conversations only.
 */
export const SEARCH_FILTER_KEYS: { key: SearchFilterKey; label: string; input: 'multi' | 'single' | 'text'; supportOnly: boolean }[] = [
  { key: 'type', label: 'Type', input: 'multi', supportOnly: false },
  { key: 'is', label: 'Status', input: 'multi', supportOnly: true },
  { key: 'priority', label: 'Priority', input: 'multi', supportOnly: true },
  { key: 'assignee', label: 'Assignee', input: 'multi', supportOnly: true },
  { key: 'inbox', label: 'Inbox', input: 'multi', supportOnly: true },
  { key: 'tag', label: 'Tag', input: 'multi', supportOnly: true },
  { key: 'ai', label: 'AI state', input: 'multi', supportOnly: true },
  { key: 'created', label: 'Created', input: 'single', supportOnly: true },
  { key: 'from', label: 'From', input: 'text', supportOnly: true },
];

const KEY_DEFS = new Map(SEARCH_FILTER_KEYS.map((def) => [def.key, def]));

const KEY_ALIASES: Record<string, TokenKey> = {
  in: 'in',
  type: 'type',
  is: 'is',
  status: 'is',
  priority: 'priority',
  assignee: 'assignee',
  inbox: 'inbox',
  tag: 'tag',
  ai: 'ai',
  created: 'created',
  from: 'from',
  email: 'from',
};

const TYPE_TOKENS: Record<WorkspaceSearchEntityType, string> = {
  support_conversation: 'conversation',
  task: 'task',
  epic: 'epic',
  sprint: 'sprint',
  objective: 'objective',
  document: 'doc',
  crm_contact: 'contact',
  crm_company: 'company',
  crm_deal: 'deal',
  workspace_member: 'person',
};

const STATUS_TOKENS: Record<string, string> = { waiting_on_customer: 'waiting' };

// The values conversation search accepts for assignment; it has no per-teammate filter.
const ASSIGNEE_OPTIONS: SearchFilterOption[] = [
  { value: 'me', label: 'Assigned to me', token: 'me' },
  { value: 'unassigned', label: 'Unassigned', token: 'unassigned' },
  { value: 'mentioned_me', label: 'Mentioned me', token: 'mentioned' },
  { value: 'opened_by_me', label: 'Opened by me', token: 'opened' },
];

const AI_OPTIONS: SearchFilterOption[] = [
  { value: 'handling', label: 'AI handling', token: 'handling' },
  { value: 'handoff', label: 'AI handoff', token: 'handoff' },
  { value: 'resolved', label: 'AI resolved', token: 'resolved' },
];

const CREATED_OPTIONS: SearchFilterOption[] = [
  { value: 'today', label: 'Today', token: 'today' },
  { value: '7d', label: 'Last 7 days', token: '7d' },
  { value: '30d', label: 'Last 30 days', token: '30d' },
  { value: '90d', label: 'Last 90 days', token: '90d' },
  { value: '12m', label: 'Last 12 months', token: '12m' },
];

const APP_TOKENS: Record<SearchAppId, string> = { support: 'support', pm: 'projects', crm: 'crm', docs: 'docs' };

const SUPPORT_PARAM: Record<Exclude<SearchFilterKey, 'type'>, keyof SupportConversationSearchParams> = {
  is: 'statuses',
  priority: 'priorities',
  assignee: 'assigned_to',
  inbox: 'mailbox_ids',
  tag: 'tag_ids',
  ai: 'ai',
  created: 'created_from',
  from: 'customer_email',
};

const slug = (text: string) => text.trim().toLowerCase().replace(/\s+/g, '-');

/** Every value a filter offers; free-text filters offer none. */
export function searchFilterOptions(key: TokenKey, sources: SearchFilterSources): SearchFilterOption[] {
  switch (key) {
    case 'in':
      return SEARCH_APPS.map((app) => ({ value: app.id, label: app.label, token: APP_TOKENS[app.id] }));
    case 'type':
      return (Object.keys(TYPE_TOKENS) as WorkspaceSearchEntityType[]).map((type) => ({
        value: type,
        label: SEARCH_ENTITY_LABELS[type],
        token: TYPE_TOKENS[type],
      }));
    case 'is':
      return Object.entries(STATUS_LABELS).map(([value, label]) => ({ value, label, token: STATUS_TOKENS[value] ?? value }));
    case 'priority':
      return Object.entries(PRIORITY_LABELS).map(([value, label]) => ({ value, label, token: value }));
    case 'assignee':
      return ASSIGNEE_OPTIONS;
    case 'inbox':
      return [
        { value: 'shared', label: 'Main inbox', token: 'main' },
        ...sources.mailboxes.map((mailbox) => ({ value: mailbox.id, label: mailbox.name, token: slug(mailbox.name) })),
      ];
    case 'tag':
      return sources.tags.map((tag) => ({ value: tag.id, label: tag.name, token: slug(tag.name) }));
    case 'ai':
      return AI_OPTIONS;
    case 'created':
      return CREATED_OPTIONS;
    case 'from':
      return [];
  }
}

/** Options whose token or label contains what was typed after `key:`; free text offers itself. */
export function matchSearchFilterOptions(key: TokenKey, partial: string, sources: SearchFilterSources): SearchFilterOption[] {
  if (key === 'from') {
    const value = partial.trim();
    return value ? [{ value, label: value, token: value }] : [];
  }
  const needle = slug(partial);
  const options = searchFilterOptions(key, sources);
  if (!needle) return options;
  return options
    .filter((option) => option.token.includes(needle) || slug(option.label).includes(needle))
    .sort((a, b) => Number(!a.token.startsWith(needle)) - Number(!b.token.startsWith(needle)));
}

function resolveOption(key: TokenKey, raw: string, sources: SearchFilterSources): SearchFilterOption | undefined {
  if (key === 'from') return { value: raw, label: raw, token: raw };
  const needle = slug(raw);
  return searchFilterOptions(key, sources).find((option) => option.token === needle || slug(option.label) === needle || option.value === raw);
}

/** The `key:value` still being typed at the end of the text, if any. */
export function activeSearchFilterToken(text: string): { key: TokenKey; partial: string; start: number } | null {
  const match = /(^|\s)([a-z]+):(\S*)$/i.exec(text);
  const key = match ? KEY_ALIASES[match[2].toLowerCase()] : undefined;
  if (!match || !key) return null;
  return { key, partial: match[3], start: match.index + match[1].length };
}

/**
 * Pulls finished filters (a known `key:value` followed by a space) out of the typed text.
 * Values that match nothing stay in the text, so a search for "is:maybe" still works.
 */
export function extractSearchFilterTokens(text: string, sources: SearchFilterSources) {
  const filters: SearchFilter[] = [];
  const apps: SearchAppId[] = [];
  const rest = text.replace(/(^|\s)([a-z]+):(\S+)(?=\s)/gi, (whole, lead: string, rawKey: string, rawValue: string) => {
    const key = KEY_ALIASES[rawKey.toLowerCase()];
    const option = key ? resolveOption(key, rawValue, sources) : undefined;
    if (!key || !option) return whole;
    if (key === 'in') apps.push(option.value as SearchAppId);
    else filters.push({ key, value: option.value, label: option.label });
    return lead;
  });
  return { text: filters.length || apps.length ? rest.replace(/\s{2,}/g, ' ').replace(/^\s+/, '') : text, filters, apps };
}

/** Adds a value; single-value and free-text filters replace their previous value. */
export function addSearchFilter(filters: SearchFilter[], next: SearchFilter): SearchFilter[] {
  if (filters.some((f) => f.key === next.key && f.value === next.value)) return filters;
  const replaces = KEY_DEFS.get(next.key)?.input !== 'multi';
  return [...filters.filter((f) => !(replaces && f.key === next.key)), next];
}

/** Sets every value of one filter, as a dropdown does. */
export function setSearchFilterValues(filters: SearchFilter[], key: SearchFilterKey, values: string[], sources: SearchFilterSources): SearchFilter[] {
  const options = searchFilterOptions(key, sources);
  const label = (value: string) => options.find((option) => option.value === value)?.label ?? value;
  const kept = filters.filter((f) => f.key !== key);
  return [...kept, ...values.map((value) => ({ key, value, label: label(value) }))];
}

/** Apps a filter needs in scope: conversations for support filters, the owning app for a type. */
export function appsForSearchFilters(filters: SearchFilter[]): SearchAppId[] {
  const apps = new Set<SearchAppId>();
  for (const filter of filters) {
    const app = filter.key === 'type'
      ? SEARCH_APPS.find((entry) => (entry.types as string[]).includes(filter.value))?.id
      : 'support';
    if (app) apps.add(app);
  }
  return [...apps];
}

/**
 * Conversation filters apply once conversations are the focus: Support is selected, or Type
 * includes Conversations. "All" alone mixes every app, so they wait there.
 */
export function supportSearchFiltersApply(filters: SearchFilter[], apps: SearchAppId[], canSearchSupport: boolean) {
  const scopeTypes = searchTypesForApps(apps);
  if (!canSearchSupport || !scopeTypes.includes('support_conversation')) return false;
  const types = filters.filter((f) => f.key === 'type' && (scopeTypes as string[]).includes(f.value));
  if (types.length > 0) return types.some((f) => f.value === 'support_conversation');
  return apps.includes('support');
}

/**
 * The filters that apply to the current scope. Filters outside it are kept, not deleted,
 * so switching an app off and on again brings them back.
 */
export function effectiveSearchFilters(filters: SearchFilter[], apps: SearchAppId[], canSearchSupport: boolean): SearchFilter[] {
  const scopeTypes = searchTypesForApps(apps) as string[];
  const supportApplies = supportSearchFiltersApply(filters, apps, canSearchSupport);
  return filters.filter((f) => (f.key === 'type' ? scopeTypes.includes(f.value) : supportApplies));
}

export function hasSupportSearchFilters(filters: SearchFilter[]) {
  return filters.some((filter) => filter.key !== 'type');
}

export function searchFilterTypes(filters: SearchFilter[]): WorkspaceSearchEntityType[] {
  return filters.filter((filter) => filter.key === 'type').map((filter) => filter.value as WorkspaceSearchEntityType);
}

/** A Created preset as the first day it includes, in local time. */
export function createdFromDate(preset: string, now = new Date()): string {
  const date = new Date(now);
  const days = /^(\d+)d$/.exec(preset);
  if (days) date.setDate(date.getDate() - Number(days[1]));
  else if (preset === '12m') date.setFullYear(date.getFullYear() - 1);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

/** Support filters as the conversation search's URL params; values for the same key mean "any of". */
export function supportSearchParams(filters: SearchFilter[], now = new Date()): Partial<SupportConversationSearchParams> {
  const params: Record<string, string> = {};
  for (const filter of filters) {
    if (filter.key === 'type') continue;
    const param = SUPPORT_PARAM[filter.key];
    const value = filter.key === 'created' ? createdFromDate(filter.value, now) : filter.value;
    params[param] = params[param] && KEY_DEFS.get(filter.key)?.input === 'multi' ? `${params[param]},${value}` : value;
  }
  return params;
}

/** One "Name: value, value" line per filter, in display order. */
export function describeSearchFilters(filters: SearchFilter[]): string[] {
  return SEARCH_FILTER_KEYS.flatMap((def) => {
    const labels = filters.filter((f) => f.key === def.key).map((f) => f.label);
    return labels.length ? [`${def.label}: ${labels.join(', ')}`] : [];
  });
}

// ── Recent searches (this browser only) ─────────────────────────────

export interface RecentSearch {
  q: string;
  apps: SearchAppId[];
  filters: SearchFilter[];
}

const RECENT_LIMIT = 8;
const recentKey = (workspaceId: string) => `search-recent:${workspaceId}`;

export function loadRecentSearches(workspaceId: string): RecentSearch[] {
  try {
    const parsed: unknown = JSON.parse(window.localStorage.getItem(recentKey(workspaceId)) ?? '[]');
    return Array.isArray(parsed)
      ? (parsed as RecentSearch[]).filter((entry) => typeof entry?.q === 'string' && Array.isArray(entry.filters) && Array.isArray(entry.apps)
        && entry.filters.every((f) => KEY_DEFS.has(f?.key) && typeof f.value === 'string'))
      : [];
  } catch {
    return [];
  }
}

export function saveRecentSearch(workspaceId: string, entry: RecentSearch) {
  if (!entry.q.trim() && entry.filters.length === 0) return;
  const id = recentSearchId(entry);
  const next = [entry, ...loadRecentSearches(workspaceId).filter((item) => recentSearchId(item) !== id)].slice(0, RECENT_LIMIT);
  try {
    window.localStorage.setItem(recentKey(workspaceId), JSON.stringify(next));
  } catch {
    // Storage can be full or blocked; recent searches are a convenience.
  }
}

export function recentSearchId(entry: RecentSearch) {
  return JSON.stringify([entry.q.trim().toLowerCase(), [...entry.apps].sort(), entry.filters.map((f) => `${f.key}:${f.value}`).sort()]);
}
