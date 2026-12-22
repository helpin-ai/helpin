import { ActivityRunResults } from './ActivityWorkLinks';
import { ActivityColumnsMenu, AutomationActivityTable } from './AutomationActivityTable';
import { useActivityColumns } from './useActivityColumns';
import { useCallback, useMemo, useState, type ReactNode } from 'react';
import { useNavigate } from '@tanstack/react-router';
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
import type { AutomationActivitySearch } from '@/lib/automationUi';
import { queryKeys } from '@/lib/queryKeys';
import { unwrap } from '@/lib/queryUtils';
import { automationService } from '@/lib/services/automationService';
import { dockChatService } from '@/lib/services/dockChatService';
import type {
  AutomationInventoryItem,
  AutomationTriggerExecutionListItem,
} from '@/lib/types';
import { cn } from '@/lib/utils';
import { useWorkspaceStore } from '@/stores/workspaceStore';
import { activityTriggerNames } from './automationActivityRunPresentation';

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

const dayMs = 86_400_000;

function activityWindow(end = Date.now()) {
  return {
    fired_after: new Date(end - dayMs).toISOString(),
    fired_before: new Date(end).toISOString(),
  };
}

function getTimeFilterDate(value: string) {
  if (!value.endsWith('d')) return undefined;
  const date = new Date();
  date.setDate(date.getDate() - Number.parseInt(value, 10));
  return date.toISOString().split('T')[0];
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
  if (!search.fired_after) return undefined;
  if (search.fired_before) {
    return Date.parse(search.fired_before) - Date.parse(search.fired_after) === dayMs ? '24h' : undefined;
  }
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

function attentionDescription(rows: AutomationTriggerExecutionListItem[], total?: number) {
  if (!total) return 'No runs need your attention';
  if (rows.length !== total) return 'Review runs that need your attention';
  const reasons = [
    ['human_input', 'need input'],
    ['human_approval', 'need approval'],
    ['authentication', 'need sign-in'],
    ['manual', 'paused'],
  ];
  return reasons.flatMap(([reason, label]) => {
    const count = rows.filter(row => row.pause_reason === reason).length;
    if (!count) return [];
    return [count + ' ' + (count === 1 ? label.replace('need ', 'needs ') : label)];
  }).join(' · ') || 'Review runs that need your attention';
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
  const { data: access } = useWorkspaceAccess(workspaceId);
  const permissions = usePermissions(access);

  const [openedRunId, openRun] = useState<string | null>(null);
  const selectedRunId = trimFilterValue(search.run_id) ?? openedRunId;
  const [resumingRunId, setResumingRunId] = useState<string | null>(null);
  const [selectedActivityTab, setActiveTab] = useState<'timeline' | 'needs_you'>('timeline');
  const columnSettings = useActivityColumns();
  const [addedFilterKeys, setAddedFilterKeys] = useState<ActivityFilterKey[]>([]);

  const openFlow = useCallback((href: string) => {
    void navigate({ to: href });
  }, [navigate]);

  const { data: agents } = useAgents(workspaceId);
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
  const selectedActivity = executions.find(item => item.run_id === selectedRunId);
  // Read the same paginated totals and time bounds as the two shortcuts.
  const dayQuery = useQuery({
    queryKey: [...queryKeys.automation.activityRoot(workspaceId), 'last-24h'],
    queryFn: async () => {
      const window = activityWindow();
      const totals = await Promise.all([undefined, 'failed'].map(async status => {
        const response = unwrap(await automationService.listActivity(workspaceId, {
          ...window, status, per_page: 1,
        }));
        return response.total;
      }));
      return { window, total: totals[0], failed: totals[1] };
    },
    enabled: !!workspaceId && permissions.canManageSettings,
    staleTime: 15_000,
    refetchInterval: 30_000,
  });
  const day = dayQuery.data;
  const isRefreshing = dayQuery.isFetching || attentionQuery.isFetching || executionsQuery.isFetching || overviewQuery.isFetching;

  const agentList = useMemo(() => Array.isArray(agents) ? agents : [], [agents]);
  const agentById = useMemo(() => new Map(agentList.map((agent) => [agent.id, agent])), [agentList]);
  const rawItems = overviewQuery.data?.items;
  const items = useMemo(() => Array.isArray(rawItems) ? rawItems : [], [rawItems]);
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
      { key: 'status', label: 'Run status', options: STATUS_FILTER_OPTIONS },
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

  const visibleActivityFilterKeys = Array.from(new Set([...addedFilterKeys, ...activeActivityFilterKeys]));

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
      ...(value === '24h' ? day?.window ?? activityWindow() : {
        fired_after: value ? getTimeFilterDate(value) : undefined,
        fired_before: undefined,
      }),
      execution_id: undefined,
      run_id: undefined,
      page: undefined,
    });
  }, [onSearchChange, day]);

  const handleActivityFilterAdd = useCallback((key: ActivityFilterKey) => {
    setAddedFilterKeys((current) => current.includes(key) ? current : [...current, key]);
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
    setAddedFilterKeys((current) => current.filter((item) => item !== key));
    if (key === 'date') {
      setDateFilter([]);
      return;
    }
    setMultiFilter(key, []);
  }, [setDateFilter, setMultiFilter]);

  const attentionRows = attentionQuery.data?.pages[0]?.data ?? [];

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
    setAddedFilterKeys([]);
    handleClearFilters();
  }, [handleClearFilters]);

  const applyActivityShortcut = useCallback((updates: Partial<AutomationActivitySearch>, visibleKeys: ActivityFilterKey[]) => {
    setActiveTab('timeline');
    setAddedFilterKeys(visibleKeys);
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
    setAddedFilterKeys([]);
    handleClearFilters();
  }, [handleClearFilters]);

  const handleResumeRun = useCallback(async (runId: string, chatId?: string) => {
    if (!workspaceId) return;
    setResumingRunId(runId);
    try {
      unwrap(chatId
        ? await dockChatService.resumeChatRun(workspaceId, chatId, runId)
        : await dockChatService.resumeRun(workspaceId, runId));
      toast.success('Resume requested');
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: queryKeys.automation.activityRoot(workspaceId) }),
        queryClient.invalidateQueries({ queryKey: queryKeys.automation.runsRoot(workspaceId) }),
        queryClient.invalidateQueries({ queryKey: queryKeys.dock.root(workspaceId) }),
        queryClient.invalidateQueries({ queryKey: queryKeys.automation.runAttentionCount(workspaceId) }),
      ]);
    } catch (error) {
      toast.error('Failed to resume run', { description: error instanceof Error ? error.message : undefined });
    } finally {
      setResumingRunId(null);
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
      description="See what agents and flows did and what needs your attention."
      actions={(
        <QuietTextAction
          className="gap-1.5"
          disabled={isRefreshing}
          onClick={() => void Promise.all([dayQuery.refetch(), executionsQuery.refetch(), attentionQuery.refetch(), overviewQuery.refetch()])}
        >
          {isRefreshing
            ? <Loading01Icon className="mr-1.5 h-3.5 w-3.5 animate-spin" />
            : <ArrowReloadHorizontalIcon className="mr-1.5 h-3.5 w-3.5" />}
          Refresh
        </QuietTextAction>
      )}
    >
      <div className="space-y-5">
        <QuietMetricGrid className="activity-metrics md:grid-cols-3 xl:grid-cols-3">
          <QuietMetricBlock
            label="Needs you"
            value={attentionTotal?.toLocaleString() ?? '—'}
            description={attentionQuery.isError ? 'Could not refresh queue' : attentionTotal === undefined
              ? 'Loading…' : attentionDescription(attentionRows, attentionTotal)}
            tone={attentionTotal ? 'warning' : 'neutral'}
            onClick={openNeedsYouShortcut}
          />
          <QuietMetricBlock
            label="Activity · 24h"
            value={day?.total.toLocaleString() ?? '—'}
            description={dayQuery.isError ? 'Could not refresh activity' : day ? 'Agent and flow activity' : 'Loading…'}
            onClick={day ? () => applyActivityShortcut(day.window, ['date']) : undefined}
          />
          <QuietMetricBlock
            label="Failed · 24h"
            value={day?.failed.toLocaleString() ?? '—'}
            description={dayQuery.isError ? 'Could not refresh failures' : !day ? 'Loading…' :
              day.failed ? 'Review failed activity' : 'No recent failures'}
            tone={day?.failed ? 'danger' : 'neutral'}
            onClick={day ? () => applyActivityShortcut({ ...day.window, status: 'failed' }, ['status', 'date']) : undefined}
          />
        </QuietMetricGrid>

        <Tabs value={selectedActivityTab} onValueChange={(value) => setActiveTab(value as 'timeline' | 'needs_you')} className="space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
            <TabsList variant="quiet">
              <TabsTrigger value="timeline">
                All activity
              </TabsTrigger>
              <TabsTrigger value="needs_you">
                Needs you
                {attentionTotal ? (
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
                onResume={handleResumeRun} resumingRunId={resumingRunId}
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
                  {pageQuery.hasPreviousPage && <Button variant="outline" size="sm" disabled={pageQuery.isFetching} onClick={() => void pageQuery.fetchPreviousPage()}>Load newer activity</Button>}
                  {pageQuery.hasNextPage && <Button variant="outline" size="sm" disabled={pageQuery.isFetching} onClick={() => void pageQuery.fetchNextPage()}>
                    {pageQuery.isFetchingNextPage ? 'Loading…' : 'Load older activity'}
                  </Button>}
                </div>
              </div>
            )}
          </TabsContent>
        </Tabs>
      </div>

      <CodingSessionDrawer
        sessionId={selectedRunId}
        results={selectedActivity && <ActivityRunResults item={selectedActivity} slug={workspace?.slug} />}
        open={!!selectedRunId}
        onOpenChange={(open) => {
          if (open) return;
          openRun(null);
          if (search.run_id) {
            onSearchChange({ run_id: undefined }, { preserveScroll: true });
          }
        }}
        title="Agent Run"
        description="Interactive transcript, approvals, artifacts, and session details."
      />
    </AutomationShell>
  );
}
