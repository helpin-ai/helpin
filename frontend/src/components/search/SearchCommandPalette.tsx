import { reloadToUpdate, useAppUpdate } from '@/lib/appUpdates';
import { useCallback, useEffect, useRef, useState } from 'react';
import { useNavigate } from '@tanstack/react-router';
import {
  ArrowReloadHorizontalIcon,
  BookOpen01Icon,
  Briefcase01Icon,
  File01Icon,
  FolderKanbanIcon,
  Loading01Icon,
  Message01Icon,
  RecordIcon,
  Target01Icon,
  Target02Icon,
  UserIcon,
} from '@/lib/icons';
import {
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command';
import { useWorkspaceStore } from '@/stores/workspaceStore';
import { getSettingsSidebarGroups } from '@/lib/settingsSections';
import { usePermissions, useWorkspaceAccess } from '@/hooks/queries';
import {
  searchService,
  type SearchResponse,
  type SearchResult,
} from '@/lib/services/searchService';
import {
  buildSearchCommandValue,
  buildTaskCommandValue,
} from '@/components/search/searchCommandPaletteModel';

const EMPTY: SearchResponse = {
  tasks: [],
  epics: [],
  sprints: [],
  objectives: [],
  members: [],
  documents: [],
};

export function SearchCommandPalette({
  open,
  onOpenChange,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const updateAvailable = useAppUpdate(state => state.available);
  const navigate = useNavigate();
  const workspace = useWorkspaceStore((s) => s.currentWorkspace);
  const { data: access } = useWorkspaceAccess(workspace?.id ?? '');
  const permissions = usePermissions(access);
  const [query, setQuery] = useState('');
  const [results, setResults] = useState<SearchResponse>(EMPTY);
  const [searching, setSearching] = useState(false);
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const abortRef = useRef<AbortController | null>(null);

  // Reset state when dialog closes
  useEffect(() => {
    if (!open) {
      setQuery('');
      setResults(EMPTY);
      setSearching(false);
    }
  }, [open]);

  // Debounced search
  useEffect(() => {
    if (!workspace?.id || !query.trim()) {
      setResults(EMPTY);
      setSearching(false);
      return;
    }

    setSearching(true);
    clearTimeout(timerRef.current ?? undefined);
    abortRef.current?.abort();

    timerRef.current = setTimeout(async () => {
      const controller = new AbortController();
      abortRef.current = controller;
      const { data, error } = await searchService.search(workspace.id, query.trim(), {
        signal: controller.signal,
      });
      if (controller.signal.aborted) return;
      if (error || !data) {
        setResults(EMPTY);
      } else {
        setResults(data);
      }
      setSearching(false);
    }, 400);

    return () => {
      clearTimeout(timerRef.current ?? undefined);
      abortRef.current?.abort();
    };
  }, [query, workspace?.id]);

  const slug = workspace?.slug ?? '';
  const taskResults = results.tasks;

  const quickNavItems = [
    { label: 'Projects', icon: FolderKanbanIcon, path: `/w/${slug}/pm/my-work` },
    { label: 'CRM', icon: Briefcase01Icon, path: `/w/${slug}/crm/contacts` },
    { label: 'Support', icon: Message01Icon, path: `/w/${slug}/support` },
    { label: 'Docs', icon: File01Icon, path: `/w/${slug}/docs` },
  ];

  const settingsNavItems = getSettingsSidebarGroups(
    permissions.canManageSettings, permissions.permissionSet, permissions.modules,
  ).flatMap(group => group.sections).map((s) => ({
    label: s.label,
    icon: s.icon,
    path: `/w/${slug}/settings/${s.id}`,
  }));

  type EntityType = 'task' | 'epic' | 'sprint' | 'objective' | 'member' | 'document';

  const handleSelect = useCallback(
    (type: EntityType, item: SearchResult) => {
      onOpenChange(false);
      switch (type) {
        case 'task':
          window.location.assign(`/w/${slug}/pm/tasks?task=${item.task_key || item.display_id}`);
          break;
        case 'epic':
          navigate({ to: '/w/$slug/pm/epics/$epicId', params: { slug, epicId: item.id } });
          break;
        case 'sprint':
          navigate({ to: '/w/$slug/pm/sprints/$sprintId', params: { slug, sprintId: item.id } });
          break;
        case 'objective':
          navigate({
            to: '/w/$slug/pm/objectives/$objectiveId',
            params: { slug, objectiveId: item.id },
          });
          break;
        case 'member':
          navigate({ to: '/w/$slug/settings/$section', params: { slug, section: 'members' } });
          break;
        case 'document':
          navigate({ to: '/w/$slug/docs/documents/$docId', params: { slug, docId: item.id } });
          break;
      }
    },
    [navigate, slug, onOpenChange],
  );

  return (
    <CommandDialog
      open={open}
      onOpenChange={onOpenChange}
      title="Search"
      description={`Search across ${workspace?.name ?? 'workspace'}`}
      className="self-start justify-self-center border-border/70 shadow-xl sm:mt-[12vh] sm:max-w-2xl"
      showCloseButton={false}
    >
      <CommandInput
        placeholder="Search tasks, epics, docs, people…"
        value={query}
        onValueChange={setQuery}
      />
      <CommandList>
        {searching && (
          <div className="flex items-center justify-center gap-2 py-6 text-sm text-muted-foreground">
            <Loading01Icon className="h-4 w-4 animate-spin" />
            Searching...
          </div>
        )}

        {!searching && <CommandEmpty>No results found.</CommandEmpty>}

        {updateAvailable && (
          <CommandGroup heading="Helpin">
            <CommandItem value="Reload to update Helpin refresh" onSelect={() => {
              onOpenChange(false);
              void reloadToUpdate();
            }}>
              <ArrowReloadHorizontalIcon className="h-4 w-4 text-muted-foreground" />
              Reload to update
            </CommandItem>
          </CommandGroup>
        )}
        <CommandGroup heading="Go to">
          {quickNavItems.map((item) => (
            <CommandItem
              key={item.label}
              value={`nav-${item.label}`}
              onSelect={() => {
                onOpenChange(false);
                navigate({ to: item.path });
              }}
              className="cursor-pointer"
            >
              <item.icon className="h-4 w-4 text-muted-foreground" />
              <span>{item.label}</span>
            </CommandItem>
          ))}
        </CommandGroup>
        <CommandGroup heading="Settings">
          {settingsNavItems.map((item) => (
            <CommandItem
              key={item.label}
              value={`settings-${item.label}`}
              onSelect={() => {
                onOpenChange(false);
                navigate({ to: item.path });
              }}
              className="cursor-pointer"
            >
              <item.icon className="h-4 w-4 text-muted-foreground" />
              <span>{item.label}</span>
            </CommandItem>
          ))}
        </CommandGroup>

        {taskResults.length > 0 && (
          <CommandGroup heading="Tasks">
            {taskResults.map((item) => (
              <CommandItem
                key={item.id}
                value={buildTaskCommandValue(item)}
                onSelect={() => handleSelect('task', item)}
                className="cursor-pointer"
              >
                <RecordIcon className="h-4 w-4 text-blue-500" />
                <span className="mr-1 shrink-0 whitespace-nowrap text-xs font-mono text-muted-foreground">
                  {item.task_key || `#${item.display_id}`}
                </span>
                <span className="truncate">{item.name}</span>
              </CommandItem>
            ))}
          </CommandGroup>
        )}

        {results.epics.length > 0 && (
          <CommandGroup heading="Epics">
            {results.epics.map((item) => (
              <CommandItem
                key={item.id}
                value={buildSearchCommandValue('epic', item)}
                onSelect={() => handleSelect('epic', item)}
                className="cursor-pointer"
              >
                <BookOpen01Icon className="h-4 w-4 text-purple-500" />
                <span className="truncate">{item.name}</span>
              </CommandItem>
            ))}
          </CommandGroup>
        )}

        {results.sprints.length > 0 && (
          <CommandGroup heading="Sprints">
            {results.sprints.map((item) => (
              <CommandItem
                key={item.id}
                value={buildSearchCommandValue('sprint', item)}
                onSelect={() => handleSelect('sprint', item)}
                className="cursor-pointer"
              >
                <Target02Icon className="h-4 w-4 text-green-500" />
                <span className="truncate">{item.name}</span>
              </CommandItem>
            ))}
          </CommandGroup>
        )}

        {results.objectives.length > 0 && (
          <CommandGroup heading="Objectives">
            {results.objectives.map((item) => (
              <CommandItem
                key={item.id}
                value={buildSearchCommandValue('objective', item)}
                onSelect={() => handleSelect('objective', item)}
                className="cursor-pointer"
              >
                <Target01Icon className="h-4 w-4 text-orange-500" />
                <span className="truncate">{item.name}</span>
              </CommandItem>
            ))}
          </CommandGroup>
        )}

        {(results.documents?.length ?? 0) > 0 && (
          <CommandGroup heading="Documents">
            {results.documents.map((item) => (
              <CommandItem
                key={item.id}
                value={buildSearchCommandValue('document', item)}
                onSelect={() => handleSelect('document', item)}
                className="cursor-pointer"
              >
                <File01Icon className="h-4 w-4 text-blue-400" />
                <span className="truncate">{item.name}</span>
              </CommandItem>
            ))}
          </CommandGroup>
        )}

        {results.members.length > 0 && (
          <CommandGroup heading="Members">
            {results.members.map((item) => (
              <CommandItem
                key={item.id}
                value={buildSearchCommandValue('member', item)}
                onSelect={() => handleSelect('member', item)}
                className="cursor-pointer"
              >
                <UserIcon className="h-4 w-4 text-cyan-500" />
                <span className="truncate">{item.name}</span>
                {item.team_name && (
                  <span className="ml-auto text-xs text-muted-foreground truncate">
                    {item.team_name}
                  </span>
                )}
              </CommandItem>
            ))}
          </CommandGroup>
        )}
      </CommandList>

      <div className="border-t px-3 py-2 text-xs text-muted-foreground flex items-center gap-3">
        <span>
          <kbd className="rounded border bg-muted px-1.5 py-0.5 text-[10px] font-mono">↑↓</kbd>{' '}
          Navigate
        </span>
        <span>
          <kbd className="rounded border bg-muted px-1.5 py-0.5 text-[10px] font-mono">↵</kbd>{' '}
          Open
        </span>
        <span>
          <kbd className="rounded border bg-muted px-1.5 py-0.5 text-[10px] font-mono">Esc</kbd>{' '}
          Close
        </span>
      </div>
    </CommandDialog>
  );
}
