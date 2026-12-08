import { PRIORITY_LABELS, STATUS_LABELS } from '@/components/support/constants';
import { LEAD_STATUS_OPTIONS, LIFECYCLE_STAGE_OPTIONS } from '@/lib/crmLifecycle';
import { PRIORITY_CONFIG, TASK_TYPE_CONFIG } from '@/lib/pmConstants';
import type { SupportConversationSearchParams } from '@/lib/pmTypes';
import type { QueryFilterGroup, QueryFilterRule } from '@/lib/queryBuilder';
import type { WorkspaceSearchEntityType } from '@/lib/services/searchService';
import { SEARCH_APPS, SEARCH_ENTITY_LABELS, searchTypesForApps, type SearchAppId } from '@/lib/workspaceSearch';

/** The result types with filters of their own. Only one group's filters apply at a time. */
export type SearchFilterGroup = 'support_conversation' | 'task' | 'crm_deal' | 'crm_contact';

/** Filters in the search box (`in:` only changes the app scope, so it is not one of these). */
export type SearchFilterKey =
  | 'type'
  // Conversations
  | 'is' | 'priority' | 'assignee' | 'inbox' | 'tag' | 'ai' | 'created' | 'from'
  // Tasks
  | 'task_assignee' | 'state' | 'task_priority' | 'label' | 'sprint' | 'task_type'
  // Deals
  | 'stage' | 'deal_owner' | 'close' | 'deal_created'
  // Contacts
  | 'lifecycle' | 'lead' | 'contact_owner' | 'contact_created';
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

export interface SearchFilterMember {
  /** Workspace member ID, used by task and CRM owner filters. */
  id: string;
  /** User ID, used by conversation assignment. */
  userId: string;
  name: string;
  /** The signed-in user. */
  me: boolean;
}

export interface SearchFilterSources {
  tags: { id: string; name: string }[];
  mailboxes: { id: string; name: string }[];
  members: SearchFilterMember[];
  labels: { id: string; name: string }[];
  sprints: { id: string; name: string }[];
  stages: { id: string; name: string }[];
}

export interface SearchFilterDef {
  key: SearchFilterKey;
  label: string;
  /** `multi` values mean "any of", `single` keeps one value, `text` is free text. */
  input: 'multi' | 'single' | 'text';
  /** The result type this filter narrows; Type has none and applies everywhere. */
  group: SearchFilterGroup | null;
  /** What people type before the colon, when the filter has a shortcut. */
  token?: string;
}

/** Filters in display order. */
export const SEARCH_FILTER_KEYS: SearchFilterDef[] = [
  { key: 'type', label: 'Type', input: 'multi', group: null, token: 'type' },
  { key: 'is', label: 'Status', input: 'multi', group: 'support_conversation', token: 'is' },
  { key: 'priority', label: 'Priority', input: 'multi', group: 'support_conversation', token: 'priority' },
  { key: 'assignee', label: 'Assignee', input: 'multi', group: 'support_conversation', token: 'assignee' },
  { key: 'inbox', label: 'Inbox', input: 'multi', group: 'support_conversation', token: 'inbox' },
  { key: 'tag', label: 'Tag', input: 'multi', group: 'support_conversation', token: 'tag' },
  { key: 'ai', label: 'AI state', input: 'multi', group: 'support_conversation', token: 'ai' },
  { key: 'created', label: 'Created', input: 'single', group: 'support_conversation', token: 'created' },
  { key: 'from', label: 'From', input: 'text', group: 'support_conversation', token: 'from' },
  { key: 'task_assignee', label: 'Assignee', input: 'multi', group: 'task', token: 'assignee' },
  { key: 'state', label: 'State', input: 'multi', group: 'task', token: 'state' },
  { key: 'task_priority', label: 'Priority', input: 'multi', group: 'task', token: 'priority' },
  { key: 'label', label: 'Label', input: 'multi', group: 'task', token: 'label' },
  { key: 'sprint', label: 'Sprint', input: 'multi', group: 'task', token: 'sprint' },
  { key: 'task_type', label: 'Task type', input: 'multi', group: 'task' },
  { key: 'stage', label: 'Stage', input: 'multi', group: 'crm_deal', token: 'stage' },
  { key: 'deal_owner', label: 'Owner', input: 'multi', group: 'crm_deal', token: 'owner' },
  { key: 'close', label: 'Close date', input: 'single', group: 'crm_deal', token: 'close' },
  { key: 'deal_created', label: 'Created', input: 'single', group: 'crm_deal', token: 'created' },
  { key: 'lifecycle', label: 'Lifecycle stage', input: 'multi', group: 'crm_contact', token: 'lifecycle' },
  { key: 'lead', label: 'Lead status', input: 'multi', group: 'crm_contact', token: 'lead' },
  { key: 'contact_owner', label: 'Owner', input: 'multi', group: 'crm_contact', token: 'owner' },
  { key: 'contact_created', label: 'Created', input: 'single', group: 'crm_contact', token: 'created' },
];

const KEY_DEFS = new Map(SEARCH_FILTER_KEYS.map((def) => [def.key, def]));

export const SEARCH_FILTER_GROUPS: SearchFilterGroup[] = ['support_conversation', 'task', 'crm_deal', 'crm_contact'];

/** The module a member needs for each group's filters. */
export const SEARCH_FILTER_GROUP_MODULES: Record<SearchFilterGroup, string> = {
  support_conversation: 'support',
  task: 'pm',
  crm_deal: 'crm',
  crm_contact: 'crm',
};

// A single selected app opens the filters of its main type; CRM has three types, so it needs Type.
const APP_GROUP: Partial<Record<SearchAppId, SearchFilterGroup>> = { support: 'support_conversation', pm: 'task' };

// Typed shortcuts; a word several groups share (priority:, owner:) goes to the group in focus,
// and otherwise to the first group listed.
const TYPED_KEYS: Record<string, TokenKey[]> = { in: ['in'], status: ['is'], email: ['from'] };
for (const def of SEARCH_FILTER_KEYS) {
  if (def.token) (TYPED_KEYS[def.token] ??= []).push(def.key);
}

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

const STATE_OPTIONS: SearchFilterOption[] = [
  { value: 'backlog', label: 'Backlog', token: 'backlog' },
  { value: 'unstarted', label: 'To do', token: 'todo' },
  { value: 'started', label: 'In progress', token: 'started' },
  { value: 'done', label: 'Done', token: 'done' },
];

const CLOSE_OPTIONS: SearchFilterOption[] = [
  { value: 'overdue', label: 'Past close date', token: 'overdue' },
  { value: 'next30', label: 'Next 30 days', token: '30d' },
  { value: 'next90', label: 'Next 90 days', token: '90d' },
];

const APP_TOKENS: Record<SearchAppId, string> = { support: 'support', pm: 'projects', crm: 'crm', docs: 'docs' };

const SUPPORT_PARAM: Partial<Record<SearchFilterKey, keyof SupportConversationSearchParams>> = {
  is: 'statuses',
  priority: 'priorities',
  assignee: 'assigned_to',
  inbox: 'mailbox_ids',
  tag: 'tag_ids',
  ai: 'ai',
  created: 'created_from',
  from: 'customer_email',
};

const TASK_PARAM: Partial<Record<SearchFilterKey, string>> = {
  task_assignee: 'owner_member_ids',
  state: 'state_type',
  task_priority: 'priority',
  label: 'label_id',
  sprint: 'sprint_id',
  task_type: 'task_type',
};

const slug = (text: string) => text.trim().toLowerCase().replace(/\s+/g, '-');
const named = (items: { id: string; name: string }[]) => items.map((item) => ({ value: item.id, label: item.name, token: slug(item.name) }));

function memberOptions(members: SearchFilterMember[], value: 'id' | 'userId'): SearchFilterOption[] {
  return [...members]
    .sort((a, b) => Number(b.me) - Number(a.me) || a.name.localeCompare(b.name))
    .map((member) => ({ value: member[value], label: member.me ? `${member.name} (you)` : member.name, token: member.me ? 'me' : slug(member.name) }));
}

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
      // "Assigned to me" already covers the signed-in user.
      return [...ASSIGNEE_OPTIONS, ...memberOptions(sources.members.filter((member) => !member.me), 'userId')];
    case 'inbox':
      return [{ value: 'shared', label: 'Main inbox', token: 'main' }, ...named(sources.mailboxes)];
    case 'tag':
      return named(sources.tags);
    case 'ai':
      return AI_OPTIONS;
    case 'created':
    case 'deal_created':
    case 'contact_created':
      return CREATED_OPTIONS;
    case 'from':
      return [];
    case 'task_assignee':
      return [...memberOptions(sources.members, 'id'), { value: 'unassigned', label: 'Unassigned', token: 'unassigned' }];
    case 'state':
      return STATE_OPTIONS;
    case 'task_priority':
      return Object.entries(PRIORITY_CONFIG).map(([value, config]) => ({ value, label: config.label, token: value }));
    case 'label':
      return named(sources.labels);
    case 'sprint':
      return named(sources.sprints);
    case 'task_type':
      return Object.entries(TASK_TYPE_CONFIG).map(([value, config]) => ({ value, label: config.label, token: value }));
    case 'stage':
      return named(sources.stages);
    case 'deal_owner':
    case 'contact_owner':
      return memberOptions(sources.members, 'id');
    case 'close':
      return CLOSE_OPTIONS;
    case 'lifecycle':
      return LIFECYCLE_STAGE_OPTIONS.map((option) => ({ value: option.value, label: option.label, token: option.value }));
    case 'lead':
      return LEAD_STATUS_OPTIONS.map((option) => ({ value: option.value, label: option.label, token: option.value }));
  }
}

/** The filter a typed word means, given the group in focus. */
function typedKey(word: string, focus: SearchFilterGroup | null): TokenKey | undefined {
  const keys = TYPED_KEYS[word.toLowerCase()];
  if (!keys) return undefined;
  return keys.find((key) => key !== 'in' && KEY_DEFS.get(key)?.group === focus) ?? keys[0];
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
export function activeSearchFilterToken(text: string, focus: SearchFilterGroup | null = null): { key: TokenKey; partial: string; start: number } | null {
  const match = /(^|\s)([a-z]+):(\S*)$/i.exec(text);
  const key = match ? typedKey(match[2], focus) : undefined;
  if (!match || !key) return null;
  return { key, partial: match[3], start: match.index + match[1].length };
}

/**
 * Pulls finished filters (a known `key:value` followed by a space) out of the typed text.
 * Values that match nothing stay in the text, so a search for "is:maybe" still works.
 */
export function extractSearchFilterTokens(text: string, sources: SearchFilterSources, focus: SearchFilterGroup | null = null) {
  const filters: SearchFilter[] = [];
  const apps: SearchAppId[] = [];
  const rest = text.replace(/(^|\s)([a-z]+):(\S+)(?=\s)/gi, (whole, lead: string, rawKey: string, rawValue: string) => {
    const key = typedKey(rawKey, focus);
    const option = key ? resolveOption(key, rawValue, sources) : undefined;
    if (!key || !option) return whole;
    if (key === 'in') apps.push(option.value as SearchAppId);
    else filters.push({ key, value: option.value, label: option.label });
    return lead;
  });
  return { text: filters.length || apps.length ? rest.replace(/\s{2,}/g, ' ').replace(/^\s+/, '') : text, filters, apps };
}

/** The word people type before the colon for a filter. */
export function searchFilterToken(key: TokenKey) {
  return key === 'in' ? 'in' : KEY_DEFS.get(key)?.token ?? key;
}

/** The label people see for a filter, such as "Status". */
export function searchFilterLabel(key: TokenKey) {
  return key === 'in' ? 'Search in' : KEY_DEFS.get(key)?.label ?? key;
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

export function searchFilterGroup(key: SearchFilterKey): SearchFilterGroup | null {
  return KEY_DEFS.get(key)?.group ?? null;
}

const groupApp = (group: SearchFilterGroup) => SEARCH_APPS.find((app) => (app.types as string[]).includes(group))!.id;

/**
 * Brings a typed filter into focus: its app joins the scope (from "All" it narrows to that
 * app) and, unless the scope already focuses on its type, Type is set to that type alone.
 */
export function focusSearchFilter(filters: SearchFilter[], apps: SearchAppId[], next: SearchFilter, modules: string[]) {
  const group = searchFilterGroup(next.key);
  const app = next.key === 'type' ? SEARCH_APPS.find((entry) => (entry.types as string[]).includes(next.value))?.id : group && groupApp(group);
  const nextApps = app && !apps.includes(app) ? [...apps, app] : apps;
  let nextFilters = addSearchFilter(filters, next);
  if (group && searchFilterFocus(nextFilters, nextApps, modules) !== group) {
    nextFilters = [...nextFilters.filter((f) => f.key !== 'type'), { key: 'type', value: group, label: SEARCH_ENTITY_LABELS[group] }];
  }
  return { filters: nextFilters, apps: nextApps };
}

/**
 * The one result type whose filters apply: the only type picked in Type, or the main type of
 * the only selected app (Support → Conversations, Projects → Tasks). Mixed scopes have none.
 */
export function searchFilterFocus(filters: SearchFilter[], apps: SearchAppId[], modules: string[]): SearchFilterGroup | null {
  const scopeTypes = searchTypesForApps(apps) as string[];
  const types = filters.filter((f) => f.key === 'type' && scopeTypes.includes(f.value)).map((f) => f.value);
  const group = types.length === 1
    ? SEARCH_FILTER_GROUPS.find((entry) => entry === types[0])
    : types.length === 0 && apps.length === 1 ? APP_GROUP[apps[0]] : undefined;
  return group && modules.includes(SEARCH_FILTER_GROUP_MODULES[group]) ? group : null;
}

/**
 * The filters that apply to the current scope. Filters outside it are kept, not deleted,
 * so switching the scope back brings them back.
 */
export function effectiveSearchFilters(filters: SearchFilter[], apps: SearchAppId[], modules: string[]): SearchFilter[] {
  const scopeTypes = searchTypesForApps(apps) as string[];
  const focus = searchFilterFocus(filters, apps, modules);
  return filters.filter((f) => (f.key === 'type' ? scopeTypes.includes(f.value) : searchFilterGroup(f.key) === focus));
}

/** The group the applied filters narrow to, if any filter besides Type applies. */
export function filteredSearchGroup(active: SearchFilter[]): SearchFilterGroup | null {
  return active.map((f) => searchFilterGroup(f.key)).find((group) => group !== null) ?? null;
}

export function searchFilterTypes(filters: SearchFilter[]): WorkspaceSearchEntityType[] {
  return filters.filter((filter) => filter.key === 'type').map((filter) => filter.value as WorkspaceSearchEntityType);
}

const pad = (n: number) => String(n).padStart(2, '0');
const localDate = (date: Date) => `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;

function shiftedDate(now: Date, days: number) {
  const date = new Date(now);
  date.setDate(date.getDate() + days);
  return localDate(date);
}

/** A Created preset as the first day it includes, in local time. */
export function createdFromDate(preset: string, now = new Date()): string {
  const days = /^(\d+)d$/.exec(preset);
  if (days) return shiftedDate(now, -Number(days[1]));
  if (preset === '12m') {
    const date = new Date(now);
    date.setFullYear(date.getFullYear() - 1);
    return localDate(date);
  }
  return localDate(now);
}

function joinedParams(filters: SearchFilter[], params: Partial<Record<SearchFilterKey, string>>, value = (f: SearchFilter) => f.value) {
  const out: Record<string, string> = {};
  for (const filter of filters) {
    const param = params[filter.key];
    if (!param) continue;
    const next = value(filter);
    out[param] = out[param] && KEY_DEFS.get(filter.key)?.input === 'multi' ? `${out[param]},${next}` : next;
  }
  return out;
}

/** Conversation filters as the conversation search's URL params; values for the same key mean "any of". */
export function supportSearchParams(filters: SearchFilter[], now = new Date()): Partial<SupportConversationSearchParams> {
  return joinedParams(filters, SUPPORT_PARAM, (f) => (f.key === 'created' ? createdFromDate(f.value, now) : f.value));
}

/** Task filters as the task list's URL params. */
export function taskSearchParams(filters: SearchFilter[]): Record<string, string> {
  return joinedParams(filters, TASK_PARAM);
}

function valuesOf(filters: SearchFilter[], key: SearchFilterKey) {
  return filters.filter((f) => f.key === key).map((f) => f.value);
}

function anyOf(filters: SearchFilter[], key: SearchFilterKey, field: string): QueryFilterRule[] {
  const values = valuesOf(filters, key);
  return values.length ? [{ field, operator: 'is_any_of', values }] : [];
}

function createdRule(filters: SearchFilter[], key: SearchFilterKey, now: Date): QueryFilterRule[] {
  const [preset] = valuesOf(filters, key);
  return preset ? [{ field: 'created_at', operator: 'on_or_after', value: createdFromDate(preset, now) }] : [];
}

function closeRule(filters: SearchFilter[], now: Date): QueryFilterRule[] {
  const [preset] = valuesOf(filters, 'close');
  if (preset === 'overdue') return [{ field: 'close_date', operator: 'before', value: localDate(now) }];
  const days = preset === 'next30' ? 30 : preset === 'next90' ? 90 : 0;
  return days ? [{ field: 'close_date', operator: 'between', values: [localDate(now), shiftedDate(now, days)] }] : [];
}

function filterGroupParam(rules: QueryFilterRule[]): { filters?: string } {
  const group: QueryFilterGroup = { logic: 'and', rules };
  return rules.length ? { filters: JSON.stringify(group) } : {};
}

/** Deal filters as the deal list's `filters` param, in the shared query-builder shape. */
export function dealSearchParams(filters: SearchFilter[], now = new Date()): { filters?: string } {
  return filterGroupParam([
    ...anyOf(filters, 'stage', 'stage_id'),
    ...anyOf(filters, 'deal_owner', 'owner_member_id'),
    ...closeRule(filters, now),
    ...createdRule(filters, 'deal_created', now),
  ]);
}

/** Contact filters as the contact list's `filters` param, in the shared query-builder shape. */
export function contactSearchParams(filters: SearchFilter[], now = new Date()): { filters?: string } {
  return filterGroupParam([
    ...anyOf(filters, 'lifecycle', 'lifecycle_stage'),
    ...anyOf(filters, 'lead', 'lead_status'),
    ...anyOf(filters, 'contact_owner', 'owner_member_id'),
    ...createdRule(filters, 'contact_created', now),
  ]);
}

/** One "Name: value, value" line per filter, in display order. */
export function describeSearchFilters(filters: SearchFilter[]): string[] {
  return SEARCH_FILTER_KEYS.flatMap((def) => {
    const labels = filters.filter((f) => f.key === def.key).map((f) => f.label);
    return labels.length ? [`${def.label}: ${labels.join(', ')}`] : [];
  });
}

/** Filters for the results page URL, as `key:value` pairs joined by commas. */
export function serializeSearchFilters(filters: SearchFilter[]): string | undefined {
  return filters.length ? filters.map((f) => `${f.key}:${f.value}`).join(',') : undefined;
}

/** Reads filters back from the results page URL, naming values from the loaded sources. */
export function parseSearchFilters(raw: unknown, sources: SearchFilterSources): SearchFilter[] {
  if (typeof raw !== 'string' || !raw) return [];
  return raw.split(',').reduce<SearchFilter[]>((filters, pair) => {
    const at = pair.indexOf(':');
    const key = pair.slice(0, at) as SearchFilterKey;
    const value = pair.slice(at + 1);
    if (at < 1 || !value || !KEY_DEFS.has(key)) return filters;
    const label = searchFilterOptions(key, sources).find((option) => option.value === value)?.label ?? value;
    return addSearchFilter(filters, { key, value, label });
  }, []);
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
