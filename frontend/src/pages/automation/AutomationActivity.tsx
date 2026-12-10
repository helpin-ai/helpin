import { ActivityColumnsMenu, AutomationActivityTable, useActivityColumns } from './AutomationActivityTable';
import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react';
import { useLocation, useNavigate } from '@tanstack/react-router';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import {
  ArrowReloadHorizontalIcon,
  ArrowLeft02Icon,
  Cancel01Icon,
  FilterHorizontalIcon,
  Loading01Icon,
  Tick01Icon,
} from '@/lib/icons';
import { AgentAvatar } from '@/components/agents/AgentAvatar';
import { AutomationShell } from '@/components/automation/AutomationShell';
import { QuietEmptyState, QuietMetricBlock, QuietMetricGrid, QuietTextAction } from '@/components/design-system/quiet';
import { CodingSessionDrawer } from '@/components/pm/CodingSession/CodingSessionDrawer';
import { openEpicRoute } from '@/components/pm/epic-detail/epicRouteNavigation';
import { openTaskRoute } from '@/components/pm/task-detail/taskRouteNavigation';
import { openDealRoute } from '@/components/crm/deal-detail/dealRouteNavigation';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Skeleton } from '@/components/ui/skeleton';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { useAgents, useActivityPages, useWorkspaceMembers, useAutomationOverview, useAutomationTriggerCatalog, useWorkspaceAccess, usePermissions } from '@/hooks/queries';
import { useTitle } from '@/hooks/useTitle';
import { buildAutomationFlowsPath, type AutomationActivitySearch } from '@/lib/automationUi';
import { queryKeys } from '@/lib/queryKeys';
import { unwrap } from '@/lib/queryUtils';
import { automationService } from '@/lib/services/automationService';
import type {
  AutomationInventoryItem,
  AutomationTriggerExecutionListItem,
} from '@/lib/types';
import { cn } from '@/lib/utils';
import { useWorkspaceStore } from '@/stores/workspaceStore';
import { activityTriggerNames, formatDuration, normalizeActivityTargetType, startOfDay } from './automationActivityRunPresentation';

const STATUS_FILTER_OPTIONS = [
  { value: 'queued', label: 'Queued' },
  { value: 'running', label: 'Running' },
  { value: 'paused', label: 'Paused' },
  { value: 'completed', label: 'Completed' },
  { value: 'failed', label: 'Failed' },
  { value: 'cancelled', label: 'Cancelled' },
  { value: 'skipped', label: 'Skipped' },
];

const SOURCE_FILTER_OPTIONS = [
  { value: 'automation_rule', label: 'Flow' },
  { value: 'manual', label: 'Manual' },
  { value: 'schedule', label: 'Schedule' },
  { value: 'support_widget', label: 'Support' },
  { value: 'task_assignment', label: 'Task assignment' },
];

const DATE_FILTER_OPTIONS = [
  { value: 'all', label: 'All time' },
  { value: '24h', label: 'Last 24h' },
  { value: '7d', label: 'Last 7d' },
  { value: '30d', label: 'Last 30d' },
  { value: '90d', label: 'Last 90d' },
  { value: '180d', label: 'Last 6 months' },
  { value: '365d', label: 'Last 12 months' },
];

type ActivityFilterKey = 'status' | 'reference_id' | 'actor_id' | 'agent_id' | 'source' | 'trigger_type' | 'binding_id' | 'date';
type ActivityFilterState = Partial<Record<ActivityFilterKey, string[]>>;

interface ActivityFilterOption {
  value: string;
  label: string;
  icon?: ReactNode;
}

interface ActivityFilterDefinition {
  key: ActivityFilterKey;
  label: string;
  options: ActivityFilterOption[];
  searchableValues?: boolean;
  singleSelect?: boolean;
}

function ActivityFilterValueSelect({
  definition,
  selected,
  onToggle,
}: {
  definition: ActivityFilterDefinition;
  selected: string[];
  onToggle: (value: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const selectedLabels = selected.map((value) =>
    definition.options.find((option) => option.value === value)?.label ?? value,
  );

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button className="inline-flex max-w-[180px] items-center gap-1 rounded border border-border bg-background px-1.5 py-0.5 text-xs transition-colors hover:bg-accent">
          <span className="truncate">
            {selectedLabels.length === 0
              ? 'Choose value'
              : selectedLabels.length === 1
                ? selectedLabels[0]
                : `${selectedLabels.length} selected`}
          </span>
        </button>
      </PopoverTrigger>
      <PopoverContent className={`${definition.searchableValues ? 'w-80' : 'w-56'} p-0`} align="start">
        <Command>
          {definition.searchableValues ? (
            <CommandInput placeholder={`Search ${definition.label.toLowerCase()}...`} />
          ) : null}
          <CommandList>
            <CommandEmpty>No results.</CommandEmpty>
            <CommandGroup>
              {definition.options.map((option) => {
                const isSelected = selected.includes(option.value);
                return (
                  <CommandItem
                    key={option.value}
                    value={option.value}
                    keywords={[option.label]}
                    onSelect={() => {
                      onToggle(option.value);
                      if (definition.singleSelect) setOpen(false);
                    }}
                  >
                    <div className={cn(
                      'mr-2 flex h-4 w-4 shrink-0 items-center justify-center rounded-sm border',
                      isSelected ? 'border-primary bg-primary text-primary-foreground' : 'border-muted-foreground/40',
                    )}>
                      {isSelected ? <Tick01Icon className="h-3 w-3" /> : null}
                    </div>
                    {option.icon ? <span className="mr-1.5 shrink-0">{option.icon}</span> : null}
                    <span className="min-w-0 flex-1 truncate">{option.label}</span>
                  </CommandItem>
                );
              })}
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}

function ActivityFilterPill({
  definition,
  selected,
  onToggle,
  onRemove,
}: {
  definition: ActivityFilterDefinition;
  selected: string[];
  onToggle: (value: string) => void;
  onRemove: () => void;
}) {
  return (
    <div className="inline-flex max-w-full items-center gap-1 rounded-md border border-border bg-muted/40 px-2 py-1 text-xs">
      <span className="font-medium text-muted-foreground">{definition.label}</span>
      <span className="text-muted-foreground/60">is</span>
      <ActivityFilterValueSelect definition={definition} selected={selected} onToggle={onToggle} />
      <button
        type="button"
        onClick={onRemove}
        className="ml-0.5 rounded p-0.5 text-muted-foreground/60 transition-colors hover:bg-accent hover:text-foreground"
        aria-label={`Remove ${definition.label} filter`}
      >
        <Cancel01Icon className="h-3 w-3" />
      </button>
    </div>
  );
}

function ActivityFilterTrigger({
  definitions,
  filterState,
  visibleKeys,
  activeCount,
  onAdd,
  onToggle,
}: {
  definitions: ActivityFilterDefinition[];
  filterState: ActivityFilterState;
  visibleKeys: ActivityFilterKey[];
  activeCount: number;
  onAdd: (key: ActivityFilterKey) => void;
  onToggle: (key: ActivityFilterKey, value: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const [selectedKey, setSelectedKey] = useState<ActivityFilterKey | null>(null);
  const visible = new Set(visibleKeys);
  const available = definitions.filter((definition) => !visible.has(definition.key) && definition.options.length > 0);
  const selectedDefinition = selectedKey
    ? definitions.find((definition) => definition.key === selectedKey)
    : undefined;
  const canChooseFilter = available.length > 0 || Boolean(selectedDefinition);

  const handleOpenChange = (nextOpen: boolean) => {
    setOpen(nextOpen);
    if (!nextOpen) setSelectedKey(null);
  };

  return canChooseFilter ? (
    <Popover open={open} onOpenChange={handleOpenChange}>
      <PopoverTrigger asChild>
        <Button variant="ghost" size="sm" className="h-7 min-w-[88px] justify-between gap-2 px-2 text-xs text-muted-foreground">
          <span className="inline-flex items-center gap-1">
            <FilterHorizontalIcon className="h-3.5 w-3.5" />
            Filters
          </span>
          <Badge
            variant="secondary"
            className={cn('rounded-full px-1.5 py-0 text-[10px] transition-opacity', activeCount > 0 ? 'opacity-100' : 'opacity-0')}
          >
            {activeCount || 0}
          </Badge>
        </Button>
      </PopoverTrigger>
      <PopoverContent
        className={`${selectedDefinition ? (selectedDefinition.searchableValues ? 'w-80' : 'w-56') : 'w-48'} p-0`}
        align="start"
      >
        {selectedDefinition ? (
          <Command>
            <div className="flex items-center gap-1 border-b border-border/70 px-1.5 py-1">
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="h-6 w-6"
                aria-label="Back to filter fields"
                onClick={() => setSelectedKey(null)}
              >
                <ArrowLeft02Icon className="h-3.5 w-3.5" />
              </Button>
              <span className="truncate text-xs font-medium">{selectedDefinition.label}</span>
            </div>
            {selectedDefinition.searchableValues ? (
              <CommandInput placeholder={`Search ${selectedDefinition.label.toLowerCase()}...`} />
            ) : null}
            <CommandList>
              <CommandEmpty>No results.</CommandEmpty>
              <CommandGroup>
                {selectedDefinition.options.map((option) => {
                  const isSelected = filterState[selectedDefinition.key]?.includes(option.value) ?? false;
                  return (
                    <CommandItem
                      key={option.value}
                      value={option.value}
                      keywords={[option.label]}
                      onSelect={() => {
                        onToggle(selectedDefinition.key, option.value);
                        if (selectedDefinition.singleSelect) {
                          setOpen(false);
                          setSelectedKey(null);
                        }
                      }}
                    >
                      <div className={cn(
                        'mr-2 flex h-4 w-4 shrink-0 items-center justify-center rounded-sm border',
                        isSelected ? 'border-primary bg-primary text-primary-foreground' : 'border-muted-foreground/40',
                      )}>
                        {isSelected ? <Tick01Icon className="h-3 w-3" /> : null}
                      </div>
                      {option.icon ? <span className="mr-1.5 shrink-0">{option.icon}</span> : null}
                      <span className="min-w-0 flex-1 truncate">{option.label}</span>
                    </CommandItem>
                  );
                })}
              </CommandGroup>
            </CommandList>
          </Command>
        ) : (
          <Command>
            <CommandInput placeholder="Filter by..." />
            <CommandList>
              <CommandEmpty>No filters.</CommandEmpty>
              <CommandGroup>
                {available.map((definition) => (
                  <CommandItem
                    key={definition.key}
                    value={definition.label}
                    onSelect={() => {
                      onAdd(definition.key);
                      setSelectedKey(definition.key);
                    }}
                  >
                    {definition.label}
                  </CommandItem>
                ))}
              </CommandGroup>
            </CommandList>
          </Command>
        )}
      </PopoverContent>
    </Popover>
  ) : (
    <Button variant="ghost" size="sm" className="h-7 min-w-[88px] justify-between gap-2 px-2 text-xs text-muted-foreground" disabled>
      <span className="inline-flex items-center gap-1">
        <FilterHorizontalIcon className="h-3.5 w-3.5" />
        Filters
      </span>
      <Badge variant="secondary" className="ml-0.5 rounded-full px-1.5 py-0 text-[10px]">
        {activeCount}
      </Badge>
    </Button>
  );
}

function trimFilterValue(value?: string) {
  const trimmed = value?.trim();
  return trimmed || undefined;
}

function getTimeFilterDate(value?: string) {
  if (!value || value === '__all__') return undefined;
  const normalized = value.toLowerCase();
  const date = new Date();

  if (normalized.endsWith('h')) {
    const hours = Number.parseInt(normalized, 10);
    if (!Number.isNaN(hours) && hours > 0) {
      date.setHours(date.getHours() - hours);
      return date.toISOString().split('T')[0];
    }
  }

  if (normalized.endsWith('d')) {
    const days = Number.parseInt(normalized, 10);
    if (!Number.isNaN(days) && days > 0) {
      date.setDate(date.getDate() - days);
      return date.toISOString().split('T')[0];
    }
  }

  return undefined;
}

function singleFilterValue(values: string[]) {
  return values.length > 0 ? values[values.length - 1] : undefined;
}

function multiFilterValues(value?: string) {
  return value?.split(',').map((item) => item.trim()).filter(Boolean) ?? [];
}

function multiFilterValue(values: string[]) {
  const unique = Array.from(new Set(values.map((item) => item.trim()).filter(Boolean)));
  return unique.length > 0 ? unique.join(',') : undefined;
}

function dateFilterValue(search: AutomationActivitySearch) {
  if (!search.fired_after || search.fired_before) return undefined;
  const firedAfter = search.fired_after.trim();
  for (const option of DATE_FILTER_OPTIONS) {
    if (option.value !== 'all' && firedAfter === getTimeFilterDate(option.value)) {
      return option.value;
    }
  }
  return undefined;
}

function flowIdFromInventoryItem(item: AutomationInventoryItem) {
  if (item.kind !== 'automation_rule') return null;
  const marker = 'automation_rule:rule:';
  if (item.inventory_id.startsWith(marker)) return item.inventory_id.slice(marker.length);
  return item.scope_type === 'workspace' ? item.scope_id : null;
}

function SparkBars({ values, tone = 'neutral' }: { values: number[]; tone?: 'neutral' | 'good' | 'warn' | 'bad' }) {
  const hasData = values.length > 0 && values.some((value) => value > 0);
  if (!hasData) {
    return (
      <div className="flex h-8 items-center">
        <span className="h-[2px] w-14 rounded-full bg-muted-foreground/20" aria-hidden />
        <span className="sr-only">No activity yet</span>
      </div>
    );
  }

  const max = Math.max(...values, 1);
  const color = tone === 'good'
    ? 'bg-emerald-500'
    : tone === 'warn'
      ? 'bg-amber-500'
      : tone === 'bad'
        ? 'bg-rose-500'
        : 'bg-foreground/45';

  return (
    <div className="flex h-8 items-end gap-1">
      {values.map((value, index) => (
        <span
          key={`${tone}-${index}`}
          className={cn('w-1.5 rounded-sm opacity-80', color)}
          style={{ height: `${Math.max((value / max) * 100, 18)}%` }}
        />
      ))}
    </div>
  );
}

export function AutomationActivityPage({
  search,
  onSearchChange,
}: {
  search: AutomationActivitySearch;
  onSearchChange: (updates: Partial<AutomationActivitySearch>, options?: { preserveScroll?: boolean }) => void;
}) {
  useTitle('Automation Activity');
  const workspace = useWorkspaceStore((state) => state.currentWorkspace);
  const workspaceId = workspace?.id ?? '';
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const location = useLocation();
  const { data: access } = useWorkspaceAccess(workspaceId);
  const permissions = usePermissions(access);

  const [selectedRunId, setSelectedRunId] = useState<string | null>(null);
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [approvingRunId, setApprovingRunId] = useState<string | null>(null);
  const [selectedActivityTab, setActiveTab] = useState<'timeline' | 'needs_you'>('timeline');
  const columnSettings = useActivityColumns();
  const [visibleActivityFilterKeys, setVisibleActivityFilterKeys] = useState<ActivityFilterKey[]>([]);
  const openRun = useCallback((runId: string) => {
    setSelectedRunId(runId);
    setDrawerOpen(true);
  }, []);

  useEffect(() => {
    const runId = trimFilterValue(search.run_id);
    if (!runId) return;
    setSelectedRunId(runId);
    setDrawerOpen(true);
  }, [search.run_id]);

  const openFlow = useCallback((href: string) => {
    void navigate({ to: href });
  }, [navigate]);

  const openTargetByType = useCallback((targetTypeValue?: string | null, targetIdValue?: string | null) => {
    const slug = workspace?.slug;
    const targetID = targetIdValue?.trim();
    if (!slug || !targetID) return;

    switch (normalizeActivityTargetType(targetTypeValue)) {
      case 'task':
        openTaskRoute(navigate as never, { pathname: location.pathname } as never, slug, targetID);
        return;
      case 'epic':
        openEpicRoute(navigate as never, { pathname: location.pathname } as never, slug, targetID);
        return;
      case 'document':
        void navigate({
          to: '/w/$slug/docs/documents/$docId' as string,
          params: { slug, docId: targetID },
        });
        return;
      case 'support_conversation':
        void navigate({
          to: '/w/$slug/support/$conversationId' as string,
          params: { slug, conversationId: targetID },
        });
        return;
      case 'crm_contact':
        void navigate({
          to: '/w/$slug/crm/contacts/$contactId' as string,
          params: { slug, contactId: targetID },
        });
        return;
      case 'crm_company':
        void navigate({
          to: '/w/$slug/crm/companies/$companyId' as string,
          params: { slug, companyId: targetID },
        });
        return;
      case 'crm_deal':
        openDealRoute(navigate as never, { pathname: location.pathname }, slug, targetID);
        return;
      default:
        return;
    }
  }, [location.pathname, navigate, workspace?.slug]);

  const openTarget = useCallback((item: AutomationTriggerExecutionListItem) => {
    openTargetByType(item.target_type, item.target_id);
  }, [openTargetByType]);

  const { data: agents = [] } = useAgents(workspaceId);
  const overviewQuery = useAutomationOverview(workspaceId, true);
  const triggerCatalogQuery = useAutomationTriggerCatalog(workspaceId, permissions.canManageSettings);
  const { data: members } = useWorkspaceMembers(permissions.canManageSettings ? workspaceId : '');
  const executionsQuery = useActivityPages(workspaceId, search, permissions.canManageSettings);
  const attentionQuery = useActivityPages(workspaceId, { needs_attention: true }, permissions.canManageSettings);
  const needsYou = selectedActivityTab === 'needs_you';
  const pageQuery = needsYou ? attentionQuery : executionsQuery;
  const attentionTotal = attentionQuery.data?.pages[0]?.total;
  const total = pageQuery.data?.pages[0]?.total ?? 0;
  const executions = useMemo(() => {
    const unique = new Map<string, AutomationTriggerExecutionListItem>();
    for (const page of pageQuery.data?.pages ?? []) {
      for (const item of page.data) {
        if (!unique.has(item.execution_id)) unique.set(item.execution_id, item);
      }
    }
    return Array.from(unique.values());
  }, [pageQuery.data]);
  const runsQuery = useQuery({
    queryKey: queryKeys.automation.runs(workspaceId, 1, 100),
    queryFn: async () => {
      const payload = unwrap(await automationService.listWorkspaceRuns(workspaceId, 1, 100));
      return {
        data: Array.isArray(payload?.data) ? payload.data : [],
        total: payload?.total ?? 0,
        page: payload?.page ?? 1,
        per_page: payload?.per_page ?? 100,
        total_pages: payload?.total_pages ?? 0,
      };
    },
    enabled: !!workspaceId && permissions.canManageSettings,
    staleTime: 15_000,
    refetchInterval: 30_000,
  });
  const isRefreshing = runsQuery.isFetching || attentionQuery.isFetching || executionsQuery.isFetching || overviewQuery.isFetching;

  const agentList = Array.isArray(agents) ? agents : [];
  const agentById = useMemo(() => new Map(agentList.map((agent) => [agent.id, agent])), [agentList]);
  const rawWorkspaceRuns = runsQuery.data?.data;
  const workspaceRuns = Array.isArray(rawWorkspaceRuns) ? rawWorkspaceRuns : [];
  const rawItems = overviewQuery.data?.items;
  const items = Array.isArray(rawItems) ? rawItems : [];
  const agentFilterOptions = useMemo(
    () => agentList.map((agent) => ({
      value: agent.id,
      label: agent.name,
      icon: <AgentAvatar agent={agent} className="h-4 w-4" />,
    })),
    [agentList],
  );
  const triggerTypeFilterOptions = useMemo(() => {
    const names = new Map(Object.entries(activityTriggerNames));
    for (const entry of triggerCatalogQuery.data ?? []) {
      if (entry.trigger_type && !activityTriggerNames[entry.trigger_type]) {
        names.set(entry.trigger_type, entry.title || entry.trigger_type);
      }
    }
    return Array.from(names, ([value, label]) => ({ value, label }));
  }, [triggerCatalogQuery.data]);
  const triggerSurfaceFilterOptions = useMemo(
    () => (triggerCatalogQuery.data ?? []).map((trigger) => ({
      value: trigger.id,
      label: trigger.title || trigger.id,
    })),
    [triggerCatalogQuery.data],
  );
  const flowFilterOptions = useMemo(
    () => items
      .map((item) => {
        const id = flowIdFromInventoryItem(item);
        return id ? { value: id, label: item.scope_label?.trim() || id } : null;
      })
      .filter((item): item is { value: string; label: string } => Boolean(item)),
    [items],
  );
  const selectedDateFilter = dateFilterValue(search);
  const activityFilterDefinitions = useMemo<ActivityFilterDefinition[]>(
    () => [
      { key: 'status', label: 'Status', options: STATUS_FILTER_OPTIONS },
      { key: 'reference_id', label: 'Flow', options: flowFilterOptions, searchableValues: true },
      { key: 'actor_id', label: 'Started by', options: (members ?? []).map(member => ({ value: member.user_id, label: member.full_name || member.email })), searchableValues: true },
      { key: 'agent_id', label: 'Agent', options: agentFilterOptions, searchableValues: true },
      { key: 'trigger_type', label: 'Trigger', options: triggerTypeFilterOptions, searchableValues: true },
      { key: 'binding_id', label: 'Surface', options: triggerSurfaceFilterOptions, searchableValues: true },
      { key: 'source', label: 'Source', options: SOURCE_FILTER_OPTIONS },
      { key: 'date', label: 'Date', options: DATE_FILTER_OPTIONS, singleSelect: true },
    ],
    [members, agentFilterOptions, flowFilterOptions, triggerSurfaceFilterOptions, triggerTypeFilterOptions],
  );
  const activityFilterState = useMemo<ActivityFilterState>(() => ({
    status: multiFilterValues(search.status),
    reference_id: multiFilterValues(search.reference_id),
    actor_id: multiFilterValues(search.actor_id),
    agent_id: multiFilterValues(search.agent_id),
    trigger_type: multiFilterValues(search.trigger_type),
    binding_id: multiFilterValues(search.binding_id),
    source: search.source && !(multiFilterValues(search.source).includes('automation_rule') && search.reference_id)
      ? multiFilterValues(search.source)
      : [],
    date: selectedDateFilter ? [selectedDateFilter] : [],
  }), [search.actor_id, search.agent_id, search.binding_id, search.reference_id, search.source, search.status, search.trigger_type, selectedDateFilter]);
  const activeActivityFilterKeys = useMemo<ActivityFilterKey[]>(
    () => activityFilterDefinitions
      .map((definition) => definition.key)
      .filter((key) => (activityFilterState[key]?.length ?? 0) > 0),
    [activityFilterDefinitions, activityFilterState],
  );

  useEffect(() => {
    if (activeActivityFilterKeys.length === 0) return;
    setVisibleActivityFilterKeys((current) => {
      const next = [...current];
      for (const key of activeActivityFilterKeys) {
        if (!next.includes(key)) next.push(key);
      }
      return next.length === current.length ? current : next;
    });
  }, [activeActivityFilterKeys]);

  const setMultiFilter = useCallback((key: 'status' | 'actor_id' | 'agent_id' | 'source' | 'reference_id' | 'trigger_type' | 'binding_id', values: string[]) => {
    const value = multiFilterValue(values);
    if (key === 'reference_id') {
      onSearchChange({
        reference_id: value,
        source: value ? 'automation_rule' : undefined,
        execution_id: undefined,
        run_id: undefined,
        page: undefined,
      });
      return;
    }
    if (key === 'source') {
      const sourceValues = multiFilterValues(value);
      onSearchChange({
        source: value,
        reference_id: sourceValues.includes('automation_rule') ? search.reference_id : undefined,
        execution_id: undefined,
        run_id: undefined,
        page: undefined,
      });
      return;
    }
    onSearchChange({
      [key]: value,
      execution_id: undefined,
      run_id: undefined,
      page: undefined,
    });
  }, [onSearchChange, search.reference_id]);

  const setDateFilter = useCallback((values: string[]) => {
    const value = singleFilterValue(values);
    onSearchChange({
      fired_after: value && value !== 'all' ? getTimeFilterDate(value) : undefined,
      fired_before: undefined,
      execution_id: undefined,
      run_id: undefined,
      page: undefined,
    });
  }, [onSearchChange]);

  const handleActivityFilterAdd = useCallback((key: ActivityFilterKey) => {
    setVisibleActivityFilterKeys((current) => current.includes(key) ? current : [...current, key]);
  }, []);

  const handleActivityFilterToggle = useCallback((key: ActivityFilterKey, value: string) => {
    const current = activityFilterState[key] ?? [];
    const next = current.includes(value)
      ? current.filter((item) => item !== value)
      : [...current, value];
    if (key === 'date') {
      setDateFilter(current.includes(value) ? [] : [value]);
      return;
    }
    setMultiFilter(key, next);
  }, [activityFilterState, setDateFilter, setMultiFilter]);

  const handleActivityFilterRemove = useCallback((key: ActivityFilterKey) => {
    setVisibleActivityFilterKeys((current) => current.filter((item) => item !== key));
    if (key === 'date') {
      setDateFilter([]);
      return;
    }
    setMultiFilter(key, []);
  }, [setDateFilter, setMultiFilter]);

  const recent24hRuns = useMemo(() => {
    const threshold = Date.now() - 86_400_000;
    return workspaceRuns.filter((run) => {
      const createdAt = new Date(run.created_at).getTime();
      return !Number.isNaN(createdAt) && createdAt >= threshold;
    });
  }, [workspaceRuns]);

  const healthSummary = useMemo(() => {
    // Only count items the backend explicitly marked with each status.
    // Items that are `inactive` (disabled) or `unknown` (never ran) should not
    // be counted as healthy — that was the old bug that made an empty
    // workspace look like "11 healthy".
    const errorCount = items.filter((item) => item.health.status === 'error').length;
    const warningCount = items.filter((item) => item.health.status === 'warning').length;
    const healthyCount = items.filter((item) => item.health.status === 'healthy').length;
    const idleCount = items.length - errorCount - warningCount - healthyCount;
    return { errorCount, warningCount, healthyCount, idleCount, totalCount: items.length };
  }, [items]);

  const recentStatusBars = useMemo(
    () => workspaceRuns.slice(0, 7).reverse().map((run) => (
      run.status === 'completed' ? 4 : run.status === 'failed' ? 1 : 2
    )),
    [workspaceRuns],
  );

  const recentFailureBars = useMemo(() => {
    const perDay = new Map<string, number>();
    for (const run of recent24hRuns.filter((run) => run.status === 'failed')) {
      const key = startOfDay(run.created_at);
      perDay.set(key, (perDay.get(key) ?? 0) + 1);
    }
    return Array.from(perDay.values()).slice(-7);
  }, [recent24hRuns]);

  const attentionRows = attentionQuery.data?.pages[0]?.data ?? [];
  const needsYouBars = attentionRows.slice(0, 7).reverse().map(item => item.pause_reason === 'human_approval' ? 4 : 2);
  const oldest = attentionRows.length > 0 && attentionRows.length === attentionTotal
    ? attentionRows.at(-1) : undefined;

  const handleClearFilters = useCallback(() => {
    onSearchChange({
      page: undefined,
      execution_id: undefined,
      actor_id: undefined,
      agent_id: undefined,
      binding_id: undefined,
      trigger_type: undefined,
      status: undefined,
      source: undefined,
      reference_id: undefined,
      run_id: undefined,
      fired_after: undefined,
      fired_before: undefined,
    });
  }, [onSearchChange]);

  const handleActivityClearFilters = useCallback(() => {
    setVisibleActivityFilterKeys([]);
    handleClearFilters();
  }, [handleClearFilters]);

  const applyAllRunsShortcut = useCallback((updates: Partial<AutomationActivitySearch>, visibleKeys: ActivityFilterKey[]) => {
    setActiveTab('timeline');
    setVisibleActivityFilterKeys(visibleKeys);
    onSearchChange({
      page: undefined,
      execution_id: undefined,
      actor_id: undefined,
      agent_id: undefined,
      binding_id: undefined,
      trigger_type: undefined,
      status: undefined,
      source: undefined,
      reference_id: undefined,
      run_id: undefined,
      fired_after: undefined,
      fired_before: undefined,
      ...updates,
    });
  }, [onSearchChange]);

  const openNeedsYouShortcut = useCallback(() => {
    setActiveTab('needs_you');
    setVisibleActivityFilterKeys([]);
    handleClearFilters();
  }, [handleClearFilters]);

  const handleApproveRun = useCallback(async (runId: string) => {
    if (!workspaceId) return;
    setApprovingRunId(runId);
    try {
      unwrap(await automationService.approveRun(workspaceId, runId));
      toast.success('Run approved');
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: queryKeys.automation.activityRoot(workspaceId) }),
        queryClient.invalidateQueries({ queryKey: queryKeys.automation.runsRoot(workspaceId) }),
        queryClient.invalidateQueries({ queryKey: queryKeys.automation.runAttentionCount(workspaceId) }),
      ]);
    } catch (error) {
      toast.error('Failed to approve run', { description: error instanceof Error ? error.message : undefined });
    } finally {
      setApprovingRunId(null);
    }
  }, [queryClient, workspaceId]);

  if (!workspaceId) {
    return <p className="text-sm text-muted-foreground">Workspace not found.</p>;
  }

  if (!permissions.canManageSettings) {
    return (
      <AutomationShell
        title="Automation Activity"
        description="See what fired, what needs a human, and which flows are delivering value."
      >
        <QuietEmptyState
          title="Automation activity unavailable"
          description="You do not have permission to view workspace-wide automation activity. Ask a workspace administrator for access."
        />
      </AutomationShell>
    );
  }

  return (
    <AutomationShell
      title="Activity"
      description="Review agent and flow runs across your workspace."
      actions={(
        <QuietTextAction
          className="gap-1.5"
          disabled={isRefreshing}
          onClick={() => void Promise.all([runsQuery.refetch(), executionsQuery.refetch(), attentionQuery.refetch(), overviewQuery.refetch()])}
        >
          {isRefreshing
            ? <Loading01Icon className="mr-1.5 h-3.5 w-3.5 animate-spin" />
            : <ArrowReloadHorizontalIcon className="mr-1.5 h-3.5 w-3.5" />}
          Refresh
        </QuietTextAction>
      )}
    >
      <div className="space-y-5">
        <QuietMetricGrid>
          <QuietMetricBlock
            label="Needs You"
            value={attentionTotal?.toLocaleString() ?? '—'}
            description={oldest ? `Oldest waiting run · ${formatDuration(oldest.run_created_at || oldest.fired_at, new Date().toISOString())}` : attentionTotal === 0 ? 'No runs waiting on a human' : 'Runs waiting on a human'}
            tone={Boolean(attentionTotal) ? 'warning' : 'neutral'}
            trailing={<SparkBars values={needsYouBars} tone={Boolean(attentionTotal) ? 'warn' : 'neutral'} />}
            onClick={openNeedsYouShortcut}
          />
          <QuietMetricBlock
            label="Runs · 24h"
            value={String(recent24hRuns.length)}
            description={recent24hRuns.length > 0 ? `${recent24hRuns.filter((run) => run.status === 'completed').length} completed in the latest day` : 'No recent runs'}
            tone="neutral"
            trailing={<SparkBars values={recentStatusBars} tone="neutral" />}
            onClick={() => applyAllRunsShortcut({ fired_after: getTimeFilterDate('24h') }, ['date'])}
          />
          <QuietMetricBlock
            label="Failed · 24h"
            value={String(recent24hRuns.filter((run) => run.status === 'failed').length)}
            description={recent24hRuns.filter((run) => run.status === 'failed').length > 0 ? 'Investigate repeated failures and flaky flows' : 'No recent failures'}
            tone={recent24hRuns.some((run) => run.status === 'failed') ? 'danger' : 'neutral'}
            trailing={<SparkBars values={recentFailureBars} tone={recent24hRuns.some((run) => run.status === 'failed') ? 'bad' : 'neutral'} />}
            onClick={() => applyAllRunsShortcut({ status: 'failed', fired_after: getTimeFilterDate('24h') }, ['status', 'date'])}
          />
          <QuietMetricBlock
            label="Fleet Health"
            value={String(
              healthSummary.errorCount > 0
                ? healthSummary.errorCount
                : healthSummary.warningCount > 0
                  ? healthSummary.warningCount
                  : healthSummary.healthyCount > 0
                    ? healthSummary.healthyCount
                    : healthSummary.idleCount,
            )}
            description={
              healthSummary.errorCount > 0
                ? `${healthSummary.errorCount === 1 ? 'error' : 'errors'} reported`
                : healthSummary.warningCount > 0
                  ? `${healthSummary.warningCount === 1 ? 'warning' : 'warnings'} to review`
                  : healthSummary.healthyCount > 0
                    ? `${healthSummary.healthyCount === 1 ? 'automation' : 'automations'} healthy`
                    : healthSummary.idleCount > 0
                      ? `${healthSummary.idleCount === 1 ? 'automation' : 'automations'} idle — no runs yet`
                      : 'No automations configured'
            }
            tone={
              healthSummary.errorCount > 0
                ? 'danger'
                : healthSummary.warningCount > 0
                  ? 'warning'
                  : healthSummary.healthyCount > 0
                    ? 'positive'
                    : 'neutral'
            }
            onClick={
              workspace?.slug
                ? () => void navigate({ to: buildAutomationFlowsPath(workspace.slug) })
                : undefined
            }
          />
        </QuietMetricGrid>

        <Tabs value={selectedActivityTab} onValueChange={(value) => setActiveTab(value as 'timeline' | 'needs_you')} className="space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
            <TabsList variant="quiet">
              <TabsTrigger value="timeline">
                All runs
              </TabsTrigger>
              <TabsTrigger value="needs_you">
                Needs you
                {Boolean(attentionTotal) ? (
                  <span className="ml-1 text-[11.5px] font-normal tabular-nums text-quiet-muted">{attentionTotal?.toLocaleString()}</span>
                ) : null}
              </TabsTrigger>
            </TabsList>
            <div className="flex items-center gap-1">
              {selectedActivityTab === 'timeline' ? (
                <ActivityFilterTrigger
                  definitions={activityFilterDefinitions}
                  filterState={activityFilterState}
                  visibleKeys={visibleActivityFilterKeys}
                  activeCount={activeActivityFilterKeys.length}
                  onAdd={handleActivityFilterAdd}
                  onToggle={handleActivityFilterToggle}
                />
              ) : null}
              <ActivityColumnsMenu {...columnSettings} />
            </div>
          </div>

          <TabsContent value={selectedActivityTab} className="mt-0 space-y-3">
            {!needsYou && (visibleActivityFilterKeys.length > 0 || search.execution_id || search.run_id) && (
              <div className="flex flex-col gap-2">
                {visibleActivityFilterKeys.length > 0 ? (
                  <div className="ui-divider-bottom-fade flex flex-wrap items-center justify-start gap-1.5 pb-2">
                    {activityFilterDefinitions
                      .filter((definition) => visibleActivityFilterKeys.includes(definition.key))
                      .map((definition) => (
                        <ActivityFilterPill
                          key={definition.key}
                          definition={definition}
                          selected={activityFilterState[definition.key] ?? []}
                          onToggle={(value) => handleActivityFilterToggle(definition.key, value)}
                          onRemove={() => handleActivityFilterRemove(definition.key)}
                        />
                      ))}
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      className="h-6 px-2 text-[10px] text-muted-foreground"
                      onClick={handleActivityClearFilters}
                    >
                      Clear all
                    </Button>
                  </div>
                ) : null}
                {search.execution_id || search.run_id ? (
                  <div className="flex flex-wrap items-center justify-end gap-2">
                    <p className="text-xs text-muted-foreground">
                      Showing a linked run. Clear filters to return to the full timeline.
                    </p>
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      className="h-6 px-2 text-[10px] text-muted-foreground"
                      onClick={handleActivityClearFilters}
                    >
                      Clear all
                    </Button>
                  </div>
                ) : null}
              </div>
            )}
            {pageQuery.isLoading ? (
              <Skeleton aria-label="Loading activity" className="h-36 w-full" />
            ) : pageQuery.isError && !executions.length ? (
              <div role="alert" className="border-y border-border py-6 text-center text-sm">
                Could not load activity. <Button type="button" variant="link" onClick={() => void pageQuery.refetch()}>Retry</Button>
              </div>
            ) : executions.length > 0 ? (
              <AutomationActivityTable items={executions} columns={columnSettings.columns} needsYou={needsYou}
                agents={agentById} workspaceSlug={workspace?.slug} onOpenRun={openRun} onOpenFlow={openFlow}
                onOpenTarget={openTarget} onApprove={handleApproveRun} approvingRunId={approvingRunId}
                canAct={permissions.hasAny('pm.edit', 'docs.edit', 'crm.edit', 'support.edit')} />
            ) : (
              <div className="border-y border-border py-12 text-center text-sm text-muted-foreground">
                {needsYou ? 'No runs need your attention.' : 'No activity matches the current filter.'}
              </div>
            )}
            {(total > 0 || pageQuery.hasPreviousPage) && (
              <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
                <span aria-live="polite">Showing {executions.length.toLocaleString()} of {total.toLocaleString()} {needsYou ? 'runs needing attention' : 'activities'}</span>
                {pageQuery.isError && executions.length > 0 && <span role="alert">Could not refresh activity. Please retry.</span>}
                <div className="flex gap-2">
                  {pageQuery.hasPreviousPage && <Button variant="outline" size="sm" disabled={pageQuery.isFetching} onClick={() => void pageQuery.fetchPreviousPage()}>Load newer runs</Button>}
                  {pageQuery.hasNextPage && <Button variant="outline" size="sm" disabled={pageQuery.isFetching} onClick={() => void pageQuery.fetchNextPage()}>
                    {pageQuery.isFetchingNextPage ? 'Loading…' : 'Load older runs'}
                  </Button>}
                </div>
              </div>
            )}
          </TabsContent>
        </Tabs>
      </div>

      <CodingSessionDrawer
        sessionId={selectedRunId}
        open={drawerOpen && !!selectedRunId}
        onOpenChange={(open) => {
          setDrawerOpen(open);
          if (!open && search.run_id) {
            onSearchChange({ run_id: undefined }, { preserveScroll: true });
          }
        }}
        title="Agent Run"
        description="Interactive transcript, approvals, artifacts, and session details."
      />
    </AutomationShell>
  );
}
