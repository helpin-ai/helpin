import { useTableSurface } from '@/hooks/useTableSurface';
import { memo, startTransition, useCallback, useDeferredValue, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { useTableSettings } from '@/hooks/useTableSettings';
import {
  useReactTable,
  getCoreRowModel,
  getGroupedRowModel,
  getExpandedRowModel,
  getSortedRowModel,
  flexRender,
  createColumnHelper,
  type GroupingState,
  type Header,
  type ExpandedState,
  type Row,
  type RowSelectionState,
  type SortingState,
  type Table as TanStackTable,
} from '@tanstack/react-table';
import { useVirtualizer } from '@tanstack/react-virtual';
import { DndContext, closestCenter, type DragEndEvent, PointerSensor, useSensor, useSensors } from '@dnd-kit/core';
import { SortableContext, horizontalListSortingStrategy, arrayMove } from '@dnd-kit/sortable';
import {
  ArrowDown01Icon,
  ArrowRight01Icon,
  Briefcase01Icon,
  Calendar01Icon,
  CheckmarkCircle02Icon,
  Delete01Icon,
  DragDropVerticalIcon,
  HashtagIcon,
  Link01Icon,
  LinkSquare01Icon,
  Loading01Icon,
  Mail01Icon,
  MoreHorizontalIcon,
  PlusSignIcon,
  Search01Icon,
  Tag01Icon,
  TelephoneIcon,
  UserAdd01Icon,
  UserCheck01Icon,
  UserGroupIcon,
  UserIcon,
} from '@/lib/icons';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Badge } from '@/components/ui/badge';
import { Checkbox } from '@/components/ui/checkbox';
import { Button } from '@/components/ui/button';
import { format, parseISO } from 'date-fns';
import { crmContactService } from '@/lib/services/crmService';
import { MemberPickerPopover } from '@/components/pm/MemberPickerPopover';
import { UserAvatar } from '@/components/pm/UserAvatar';
import { findAssignableMember } from '@/lib/assignableMembers';
import {
  TABLE_CONTAINER,
  TABLE_HEADER,
  TABLE_GROUP_HEADER_REPEAT,
  TABLE_HEADER_CELL,
  TABLE_HEADER_CELL_SELECT,
  TABLE_HEADER_CELL_SORTABLE,
  TABLE_ROW,
  TABLE_CELL,
  TABLE_CELL_SELECT,
  TABLE_NAME_TEXT,
  TABLE_GROUP_ROW,
  TABLE_PINNED_LEFT,
  TABLE_PINNED_LEFT_NAME,
  TABLE_PINNED_RIGHT,
  TABLE_PINNED_HEADER_LEFT,
  TABLE_PINNED_HEADER_LEFT_NAME,
  TABLE_CHECKBOX_HOVER,
  TABLE_ROW_ACTION_HOVER,
  TABLE_EDITABLE_CELL,
  ROW_HEIGHT,
  GROUP_ROW_HEIGHT,
  HEADER_HEIGHT,
  CHECKBOX_COL_SIZE,
  computeAutoFitColumnWidth,
  dynamicCellStyle,
  pinnedStyle,
  resolveColumnRuntimeSize,
  virtualRowStyle,
  TABLE_HEADER_CELL_ACTIONS,
  TABLE_GROUP_ROW_INNER,
  getGroupSelectionState as resolveGroupSelectionState,
  toggleGroupSelection as computeGroupSelectionToggle,
  ACTIONS_COL_SIZE,
} from '@/lib/tableStyles';
import {
  TableAddFieldHeaderCell,
  TableCellCopyAction,
  TableColumnHeader,
  TablePill,
  TableSummaryFooter,
  type TableSummaryColumnSpec,
} from '@/components/ui/data-table-primitives';
import { ColumnVisibilityPopover } from '@/components/crm/ColumnVisibilityPopover';
import { ContactsTableSkeleton } from '@/components/crm/ContactsTableSkeleton';
import { SortableTableHeader } from '@/components/crm/SortableTableHeader';
import { BulkActionsBar } from '@/components/crm/BulkActionsBar';
import type { CRMContact, LifecycleStage, LeadStatus } from '@/lib/crmTypes';
import { shouldFetchNextContactPage } from '@/lib/contactInfiniteScroll';
import type { AssignableMember } from '@/lib/types';
import { LEAD_STATUS_OPTIONS, LIFECYCLE_BADGE_CLASSNAMES, LIFECYCLE_STAGE_OPTIONS } from '@/lib/crmLifecycle';

type GroupByOption = 'none' | 'lifecycle_stage' | 'lead_status' | 'owner';

const GROUP_BY_OPTIONS: { value: GroupByOption; label: string }[] = [
  { value: 'none', label: 'None' },
  { value: 'lifecycle_stage', label: 'Lifecycle Stage' },
  { value: 'lead_status', label: 'Lead Status' },
  { value: 'owner', label: 'Owner' },
];

const GROUP_COLUMN_MAP: Record<GroupByOption, string | null> = {
  none: null,
  lifecycle_stage: 'lifecycleStageName',
  lead_status: 'leadStatusName',
  owner: 'ownerName',
};

const CONTACT_COLUMN_ICONS: Record<string, ReactNode> = {
  contactId: <HashtagIcon />,
  name: <UserIcon />,
  email: <Mail01Icon />,
  phone: <TelephoneIcon />,
  jobTitle: <Briefcase01Icon />,
  source: <Link01Icon />,
  lifecycleStageName: <Tag01Icon />,
  leadStatusName: <CheckmarkCircle02Icon />,
  ownerName: <UserCheck01Icon />,
  createdAt: <Calendar01Icon />,
  updatedAt: <Calendar01Icon />,
};

const LOCKED_CONTACT_COLUMNS = new Set(['email']);
const EDITABLE_CONTACT_COLUMNS = new Set(['lifecycleStageName', 'leadStatusName', 'ownerName']);

const columnHelper = createColumnHelper<CRMContact>();

interface ContactsTableProps {
  contacts: CRMContact[];
  workspaceId: string;
  assignableMembers: AssignableMember[];
  ownerNameMap: Map<string, string>;
  toolbarContainer?: HTMLElement | null;
  isLoading: boolean;
  hasActiveFilters?: boolean;
  hasNextPage?: boolean;
  isFetchingNextPage?: boolean;
  onFetchNextPage?: () => void;
  onRowClick: (id: string) => void;
  onCreateClick?: () => void;
  onClearFilters?: () => void;
  onContactUpdated?: () => void;
  onContactDeleted?: () => void;
}

export function ContactsTable({
  contacts,
  workspaceId,
  assignableMembers,
  ownerNameMap,
  toolbarContainer,
  isLoading,
  hasActiveFilters,
  hasNextPage,
  isFetchingNextPage,
  onFetchNextPage,
  onRowClick,
  onCreateClick,
  onClearFilters,
  onContactUpdated,
  onContactDeleted,
}: ContactsTableProps) {
  const [optimisticPatches, setOptimisticPatches] = useState<Record<string, Partial<CRMContact>>>({});
  const [optimisticRemovals, setOptimisticRemovals] = useState<Record<string, true>>({});
  const [groupBy, setGroupBy] = useState<GroupByOption>('none');
  const [expanded, setExpanded] = useState<ExpandedState>(true);
  const [rowSelection, setRowSelection] = useState<RowSelectionState>({});
  const [sorting, setSorting] = useState<SortingState>([]);
  const [isReorderMode, setIsReorderMode] = useState(false);

  const allColumnIds = useMemo(
    () => ['select', 'email', 'contactId', 'name', 'phone', 'jobTitle', 'source', 'lifecycleStageName', 'leadStatusName', 'ownerName', 'createdAt', 'updatedAt', 'actions'],
    [],
  );

  const {
    columnVisibility,
    setColumnVisibility,
    columnSizing,
    setColumnSizing,
    columnOrder,
    setColumnOrder,
    resetColumnSize,
  } = useTableSettings(`${workspaceId}:crm-contacts`, {
    columnVisibility: {
      contactId: false,
      phone: false,
      jobTitle: false,
      source: false,
      updatedAt: false,
    },
  }, allColumnIds);

  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 8 } }),
  );

  const columnSizingVersion = useMemo(() => JSON.stringify(columnSizing), [columnSizing]);
  const columnOrderVersion = useMemo(() => JSON.stringify(columnOrder), [columnOrder]);
  const columnVisibilityVersion = useMemo(() => JSON.stringify(columnVisibility), [columnVisibility]);
  const parentRef = useRef<HTMLDivElement>(null);
  const tableSurfaceRef = useTableSurface(parentRef);

  // Escape clears selection (Clarify ergonomics)
  useEffect(() => {
    if (Object.keys(rowSelection).length === 0) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setRowSelection({});
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [rowSelection]);

  useEffect(() => {
    const contactIds = new Set(contacts.map((contact) => contact.id));
    setOptimisticPatches((current) => {
      const next = Object.fromEntries(Object.entries(current).filter(([id]) => contactIds.has(id)));
      return Object.keys(next).length === Object.keys(current).length ? current : next;
    });
    setOptimisticRemovals((current) => {
      const next = Object.fromEntries(Object.entries(current).filter(([id]) => contactIds.has(id))) as Record<string, true>;
      return Object.keys(next).length === Object.keys(current).length ? current : next;
    });
  }, [contacts]);

  const mergedContacts = useMemo(() => {
    if (Object.keys(optimisticPatches).length === 0 && Object.keys(optimisticRemovals).length === 0) {
      return contacts;
    }
    return contacts.flatMap((contact) => {
      if (optimisticRemovals[contact.id]) {
        return [];
      }
      const patch = optimisticPatches[contact.id];
      return patch ? [{ ...contact, ...patch }] : [contact];
    });
  }, [contacts, optimisticPatches, optimisticRemovals]);
  const deferredContacts = useDeferredValue(mergedContacts);

  const personColumnSize = useMemo(
    () =>
      computeAutoFitColumnWidth(
        deferredContacts.map((c) => `${c.first_name} ${c.last_name ?? ''}`.trim()),
        { minWidth: 170, maxWidth: 340, extraPx: 62 },
      ),
    [deferredContacts],
  );
  const emailColumnSize = useMemo(
    () =>
      computeAutoFitColumnWidth(
        deferredContacts.map((c) => c.email),
        { minWidth: 200, maxWidth: 340, extraPx: 76 },
      ),
    [deferredContacts],
  );
  const effectiveColumnSizingVersion = useMemo(
    () => `${personColumnSize}:${emailColumnSize}:${columnSizingVersion}`,
    [personColumnSize, emailColumnSize, columnSizingVersion],
  );

  const updateContactField = useCallback(
    async (contactId: string, patch: Partial<CRMContact>) => {
      const previousPatch = optimisticPatches[contactId];
      setOptimisticPatches((current) => {
        return { ...current, [contactId]: { ...current[contactId], ...patch } };
      });

      const { display_id: _did, workspace_id: _wid, custom_properties: _cp, created_at: _ca, updated_at: _ua, id: _id, ...apiSafe } = patch as Record<string, unknown>;
      const { error } = await crmContactService.update(workspaceId, contactId, apiSafe);
      setOptimisticPatches((current) => {
        const next = { ...current };
        if (error && previousPatch) {
          next[contactId] = previousPatch;
          return next;
        }
        if (error) {
          delete next[contactId];
          return next;
        }
        delete next[contactId];
        return next;
      });
      if (!error) onContactUpdated?.();
    },
    [workspaceId, onContactUpdated, optimisticPatches],
  );

  const handleDelete = useCallback(async (contactId: string) => {
    setOptimisticRemovals((current) => ({ ...current, [contactId]: true }));
    const { error } = await crmContactService.remove(workspaceId, contactId);
    if (error) {
      setOptimisticRemovals((current) => {
        const next = { ...current };
        delete next[contactId];
        return next;
      });
    } else {
      onContactDeleted?.();
    }
  }, [workspaceId, onContactDeleted]);

  const tableColumns = useMemo(
    () => [
      columnHelper.display({
        id: 'select',
        size: CHECKBOX_COL_SIZE,
        enableGrouping: false,
        enableSorting: false,
        enableResizing: false,
        enableHiding: false,
        header: ({ table }) => {
          const isAll = table.getIsAllPageRowsSelected();
          const isSome = table.getIsSomePageRowsSelected();
          return (
            <Checkbox
              checked={isAll ? true : isSome ? 'indeterminate' : false}
              onCheckedChange={(value) => table.toggleAllPageRowsSelected(value === true)}
              aria-label="Select all"
            />
          );
        },
        cell: ({ row }) => (
          <Checkbox
            checked={row.getIsSelected()}
            onCheckedChange={(value) => row.toggleSelected(value === true)}
            onClick={(e) => e.stopPropagation()}
            className={TABLE_CHECKBOX_HOVER}
            aria-label="Select row"
          />
        ),
      }),
      columnHelper.accessor('id', {
        id: 'contactId',
        header: 'ID',
        size: 130,
        cell: (info) => {
          const id = info.getValue();
          return (
            <>
              <span className="min-w-0 truncate font-mono text-xs text-muted-foreground">{id}</span>
              <TableCellCopyAction value={id} label="Copy contact ID" />
            </>
          );
        },
      }),
      columnHelper.accessor(
        (row) => `${row.first_name} ${row.last_name ?? ''}`.trim(),
        {
          id: 'name',
          header: 'Person',
          size: personColumnSize,
          enableGrouping: false,
          cell: (info) => {
            const fullName = info.getValue();
            if (!fullName) return null;
            return (
              <>
                <button
                  type="button"
                  className={`flex min-w-0 max-w-full cursor-pointer items-center gap-2 rounded-md px-1 py-0.5 -ml-1 text-left ${TABLE_NAME_TEXT} transition-colors hover:bg-muted/80`}
                  onClick={(e) => {
                    e.stopPropagation();
                    onRowClick(info.row.original.id);
                  }}
                >
                  <UserAvatar
                    name={fullName}
                    email={info.row.original.email}
                    avatarUrl={info.row.original.avatar_url}
                    className="size-5 shrink-0"
                  />
                  <span className="min-w-0 truncate">{fullName}</span>
                </button>
                <TableCellCopyAction value={fullName} label="Copy name" />
              </>
            );
          },
        }
      ),
      columnHelper.accessor('email', {
        id: 'email',
        header: 'Email',
        size: emailColumnSize,
        minSize: 150,
        enableGrouping: false,
        enableHiding: false,
        cell: (info) => {
          const email = info.getValue();
          const fullName = `${info.row.original.first_name} ${info.row.original.last_name ?? ''}`.trim();
          return (
            <>
              <button
                type="button"
                className="flex min-w-0 max-w-full cursor-pointer items-center gap-2 rounded-md px-1 py-0.5 -ml-1 text-left text-ui transition-colors hover:bg-muted/80"
                onClick={(e) => {
                  e.stopPropagation();
                  onRowClick(info.row.original.id);
                }}
              >
                <UserAvatar
                  name={fullName || email || '?'}
                  email={email}
                  avatarUrl={info.row.original.avatar_url}
                  className="size-5 shrink-0"
                />
                {email ? (
                  <TablePill>{email}</TablePill>
                ) : (
                  <span className={`min-w-0 truncate ${TABLE_NAME_TEXT}`}>{fullName}</span>
                )}
              </button>
              <TableCellCopyAction value={email} label="Copy email" />
            </>
          );
        },
      }),
      columnHelper.accessor('phone', {
        id: 'phone',
        header: 'Phone',
        size: 150,
        enableGrouping: false,
        cell: (info) => {
          const phone = info.getValue();
          if (!phone) return null;
          return (
            <>
              <span className="min-w-0 truncate text-ui tabular-nums text-foreground/80">{phone}</span>
              <TableCellCopyAction value={phone} label="Copy phone" />
            </>
          );
        },
      }),
      columnHelper.accessor('job_title', {
        id: 'jobTitle',
        header: 'Job title',
        size: 185,
        enableGrouping: false,
        cell: (info) => {
          const title = info.getValue();
          if (!title) return null;
          return <span className="min-w-0 truncate text-ui text-foreground/80">{title}</span>;
        },
      }),
      columnHelper.accessor('source', {
        id: 'source',
        header: 'Source',
        size: 130,
        enableGrouping: false,
        cell: (info) => {
          const val = info.getValue();
          if (!val) return null;
          return (
            <TablePill className="capitalize">{val.replace(/_/g, ' ')}</TablePill>
          );
        },
      }),
      columnHelper.accessor(
        (row) => row.lifecycle_stage.replace(/_/g, ' '),
        {
          id: 'lifecycleStageName',
          header: 'Stage',
          size: 160,
          cell: (info) => (
            <InlineLifecycleCell
              contact={info.row.original}
              onUpdate={updateContactField}
            />
          ),
        }
      ),
      columnHelper.accessor(
        (row) => row.lead_status.replace(/_/g, ' '),
        {
          id: 'leadStatusName',
          header: 'Status',
          size: 145,
          cell: (info) => (
            <InlineLeadStatusCell
              contact={info.row.original}
              onUpdate={updateContactField}
            />
          ),
        }
      ),
      columnHelper.accessor(
        (row) => {
          const ownerKey = row.owner_member_id;
          return ownerKey ? ownerNameMap.get(ownerKey) ?? 'Unknown' : 'Unassigned';
        },
        {
          id: 'ownerName',
          header: 'Owner',
          size: 185,
          cell: (info) => (
            <InlineOwnerCell
              contact={info.row.original}
              assignableMembers={assignableMembers}
              ownerNameMap={ownerNameMap}
              onUpdate={updateContactField}
            />
          ),
        }
      ),
      columnHelper.accessor('created_at', {
        id: 'createdAt',
        header: 'Created',
        size: 185,
        enableGrouping: false,
        cell: (info) => {
          const val = info.getValue();
          if (!val) return null;
          return (
            <span className="truncate text-ui tabular-nums text-muted-foreground whitespace-nowrap">
              {format(parseISO(val), 'MMM d, yyyy, h:mm a')}
            </span>
          );
        },
      }),
      columnHelper.accessor('updated_at', {
        id: 'updatedAt',
        header: 'Updated',
        size: 185,
        enableGrouping: false,
        cell: (info) => {
          const val = info.getValue();
          if (!val) return null;
          return (
            <span className="truncate text-ui tabular-nums text-muted-foreground whitespace-nowrap">
              {format(parseISO(val), 'MMM d, yyyy, h:mm a')}
            </span>
          );
        },
      }),
      columnHelper.display({
        id: 'actions',
        header: '',
        size: ACTIONS_COL_SIZE,
        enableGrouping: false,
        enableSorting: false,
        enableResizing: false,
        enableHiding: false,
        cell: (info) => (
          <InlineActionsCell
            contact={info.row.original}
            onOpen={onRowClick}
            onDelete={handleDelete}
          />
        ),
      }),
    ],
    [personColumnSize, emailColumnSize, ownerNameMap, assignableMembers, onRowClick, updateContactField, handleDelete],
  );

  const grouping: GroupingState = useMemo(() => {
    const colId = GROUP_COLUMN_MAP[groupBy];
    return colId ? [colId] : [];
  }, [groupBy]);
  const hasGrouping = grouping.length > 0;
  const hasSorting = sorting.length > 0;

  const table = useReactTable({
    data: deferredContacts,
    columns: tableColumns,
    state: {
      grouping,
      expanded,
      rowSelection,
      sorting,
      columnSizing,
      columnVisibility,
      columnOrder: columnOrder.length > 0 ? columnOrder : undefined,
    },
    onExpandedChange: (updater) => startTransition(() => setExpanded(updater)),
    onRowSelectionChange: setRowSelection,
    onSortingChange: (updater) => startTransition(() => setSorting(updater)),
    onColumnSizingChange: setColumnSizing,
    onColumnVisibilityChange: setColumnVisibility,
    onColumnOrderChange: setColumnOrder,
    enableRowSelection: true,
    enableColumnResizing: true,
    columnResizeMode: 'onChange',
    autoResetExpanded: false,
    getRowId: (row) => row.id,
    getExpandedRowModel: hasGrouping ? getExpandedRowModel() : undefined,
    getGroupedRowModel: hasGrouping ? getGroupedRowModel() : undefined,
    getSortedRowModel: hasSorting ? getSortedRowModel() : undefined,
    getCoreRowModel: getCoreRowModel(),
  });

  const handleDragEnd = useCallback(
    (event: DragEndEvent) => {
      const { active, over } = event;
      if (!over || active.id === over.id) return;
      const headers = table.getLeafHeaders().map((h) => h.id);
      const oldIndex = headers.indexOf(active.id as string);
      const newIndex = headers.indexOf(over.id as string);
      if (oldIndex === -1 || newIndex === -1) return;
      setColumnOrder(arrayMove(headers, oldIndex, newIndex));
    },
    [table, setColumnOrder],
  );

  const { rows } = table.getRowModel();

  const estimateSize = useCallback(
    (index: number) => {
      const row = rows[index];
      if (!row) return ROW_HEIGHT;
      if (row.getIsGrouped()) {
        return GROUP_ROW_HEIGHT + (row.getIsExpanded() ? HEADER_HEIGHT : 0);
      }
      return ROW_HEIGHT;
    },
    [rows],
  );

  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => parentRef.current,
    estimateSize,
    overscan: 6,
  });
  const virtualItems = virtualizer.getVirtualItems();

  useEffect(() => {
    if (!onFetchNextPage) return;
    const lastVisibleIndex = virtualItems[virtualItems.length - 1]?.index ?? null;
    if (shouldFetchNextContactPage({
      hasNextPage,
      isFetchingNextPage,
      loadedCount: rows.length,
      lastVisibleIndex,
    })) {
      onFetchNextPage();
    }
  }, [hasNextPage, isFetchingNextPage, onFetchNextPage, rows.length, virtualItems]);

  const selectedIds = useMemo(
    () => Object.keys(rowSelection).filter((id) => rowSelection[id]),
    [rowSelection],
  );

  const getGroupSelectionState = useCallback(
    (groupRow: Row<CRMContact>): boolean | 'indeterminate' =>
      resolveGroupSelectionState(groupRow, rowSelection),
    [rowSelection],
  );

  const toggleGroupSelection = useCallback(
    (groupRow: Row<CRMContact>, checked: boolean) => {
      setRowSelection((current) => computeGroupSelectionToggle(groupRow, current, checked));
    },
    [],
  );

  const selectedContacts = useMemo(() => {
    if (selectedIds.length === 0) return [];
    const byId = new Map(contacts.map((contact) => [contact.id, contact]));
    return selectedIds
      .map((id) => byId.get(id))
      .filter((contact): contact is CRMContact => !!contact);
  }, [contacts, selectedIds]);

  const summaryColumns = useMemo<TableSummaryColumnSpec<CRMContact>[]>(() => {
    const visibleHeaders = table.getHeaderGroups()[0]?.headers ?? [];
    return visibleHeaders
      .filter((h) => !h.column.getIsGrouped())
      .map((header) => {
        const colId = header.column.id;
        const { defSize, runtimeSize, isResized } = resolveColumnRuntimeSize(header.column, columnSizing);
        const getValue = (c: CRMContact): unknown => {
          switch (colId) {
            case 'contactId': return c.id;
            case 'name': return `${c.first_name} ${c.last_name ?? ''}`.trim();
            case 'email': return c.email;
            case 'phone': return c.phone;
            case 'jobTitle': return c.job_title;
            case 'source': return c.source;
            case 'lifecycleStageName': return c.lifecycle_stage;
            case 'leadStatusName': return c.lead_status;
            case 'ownerName': return c.owner_member_id;
            case 'createdAt': return c.created_at;
            case 'updatedAt': return c.updated_at;
            default: return undefined;
          }
        };
        return {
          id: colId,
          defSize,
          runtimeSize,
          isResized,
          minFlexWidth: 200,
          pinnedLeftOffset:
            colId === 'select' ? 0 : colId === 'email' ? CHECKBOX_COL_SIZE : undefined,
          isPinnedLeftEdge: colId === 'email',
          isPinnedRight: colId === 'actions',
          isSelect: colId === 'select',
          isActions: colId === 'actions',
          valueType: 'text',
          getValue,
        };
      });
  }, [table, columnSizing, columnOrderVersion, columnVisibilityVersion]);

  const selectionBar = selectedContacts.length > 0 ? (
    <div className="pointer-events-none absolute inset-x-0 bottom-[68px] z-30 flex justify-center px-3">
      <BulkActionsBar
        selectedContacts={selectedContacts}
        workspaceId={workspaceId}
        assignableMembers={assignableMembers}
        onComplete={() => onContactUpdated?.()}
        onClearSelection={() => setRowSelection({})}
      />
    </div>
  ) : null;

  const tableToolbar = (
    <>
      <Button
        type="button"
        size="sm"
        variant={isReorderMode ? 'default' : 'outline'}
        className="h-7 text-xs"
        onClick={() => setIsReorderMode((current) => !current)}
      >
        <DragDropVerticalIcon className="mr-1 h-3.5 w-3.5" />
        {isReorderMode ? 'Done' : 'Reorder'}
      </Button>
      <Select value={groupBy} onValueChange={(value) => startTransition(() => setGroupBy(value as GroupByOption))}>
        <SelectTrigger className="h-7 w-auto min-w-[150px] max-w-[190px] gap-1 border-0 bg-transparent px-1.5 text-xs shadow-none hover:bg-accent focus-visible:ring-0 focus-visible:border-transparent">
          <span className="shrink-0 text-muted-foreground">Group by:</span>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {GROUP_BY_OPTIONS.map((option) => (
            <SelectItem key={option.value} value={option.value}>
              {option.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <ColumnVisibilityPopover
        table={table}
        visibilityState={columnVisibility}
        lockedColumnIds={LOCKED_CONTACT_COLUMNS}
      />
    </>
  );
  const toolbarPortal = toolbarContainer ? createPortal(tableToolbar, toolbarContainer) : null;

  if (isLoading) {
    return <>{toolbarPortal}<ContactsTableSkeleton /></>;
  }

  if (deferredContacts.length === 0 && hasActiveFilters) {
    return (
      <>
        {toolbarPortal}
        <div className="flex flex-col items-center justify-center py-16 text-center">
          <div className="flex h-16 w-16 items-center justify-center rounded-full bg-muted">
            <Search01Icon className="h-8 w-8 text-muted-foreground/50" />
          </div>
          <h3 className="mt-4 text-base font-medium">No results found</h3>
          <p className="mt-1 max-w-sm text-sm text-muted-foreground">
            Try adjusting your search or filters
          </p>
          {onClearFilters && (
            <Button variant="outline" size="sm" className="mt-4" onClick={onClearFilters}>
              Clear filters
            </Button>
          )}
        </div>
      </>
    );
  }

  if (deferredContacts.length === 0) {
    return (
      <>
        {toolbarPortal}
        <div className="flex flex-col items-center justify-center py-16 text-center">
          <div className="flex h-16 w-16 items-center justify-center rounded-full bg-muted">
            <UserGroupIcon className="h-8 w-8 text-muted-foreground/50" />
          </div>
          <h3 className="mt-4 text-base font-medium">No contacts yet</h3>
          <p className="mt-1 max-w-sm text-sm text-muted-foreground">
            Add your first contact to start building relationships
          </p>
          {onCreateClick && (
            <Button size="sm" className="mt-4" onClick={onCreateClick}>
              <PlusSignIcon className="mr-1 h-4 w-4" />
              Create Contact
            </Button>
          )}
        </div>
      </>
    );
  }

  return (
    <div className="relative flex h-full min-h-0 flex-col gap-2">
      {toolbarPortal ?? (
        <div className="flex items-center justify-end gap-2 px-1">{tableToolbar}</div>
      )}

      {/* Table */}
      <div ref={tableSurfaceRef} className={TABLE_CONTAINER}>
        <div className="flex min-h-full min-w-fit flex-col">
          {/* Header */}
          {isReorderMode ? (
            <DndContext id="contacts-table-dnd" sensors={sensors} collisionDetection={closestCenter} onDragEnd={handleDragEnd}>
              <div className={TABLE_HEADER}>
                {table.getHeaderGroups().map((headerGroup) => (
                  <SortableContext
                    key={headerGroup.id}
                    items={headerGroup.headers.map((h) => h.id)}
                    strategy={horizontalListSortingStrategy}
                  >
                    <div className="flex items-center">
                      {headerGroup.headers.map((header) => renderHeaderCell(header, table, columnSizing, resetColumnSize, true))}
                    </div>
                  </SortableContext>
                ))}
              </div>
            </DndContext>
          ) : (
            <div className={TABLE_HEADER}>
              {table.getHeaderGroups().map((headerGroup) => (
                <div key={headerGroup.id} className="flex items-center">
                  {headerGroup.headers.map((header) => renderHeaderCell(header, table, columnSizing, resetColumnSize, false))}
                </div>
              ))}
            </div>
          )}

          {/* Virtualized body */}
          <div
            className="flex-1"
            style={{ height: `${virtualizer.getTotalSize()}px`, minHeight: `${virtualizer.getTotalSize()}px`, position: 'relative', width: '100%' }}
          >
            {virtualItems.map((virtualRow) => {
              const row = rows[virtualRow.index] as Row<CRMContact>;
              const isGrouped = row.getIsGrouped();

              return (
                <div
                  key={row.id}
                  data-index={virtualRow.index}
                  style={virtualRowStyle(virtualRow.start)}
                >
                  {isGrouped ? (
                    <>
                      <MemoGroupHeaderRow row={row} />
                      {row.getIsExpanded() ? (
                        <div className={TABLE_GROUP_HEADER_REPEAT}>
                          {table.getHeaderGroups().map((headerGroup) => (
                            <div key={`${headerGroup.id}-${row.id}`} className="flex items-center">
                              {headerGroup.headers.map((header) =>
                                renderHeaderCell(header, table, columnSizing, resetColumnSize, false, {
                                  groupRow: row,
                                  groupSelectionState: getGroupSelectionState(row),
                                  onToggleGroupSelection: toggleGroupSelection,
                                }),
                              )}
                            </div>
                          ))}
                        </div>
                      ) : null}
                    </>
                  ) : (
                    <MemoDataRow
                      key={`${row.id}:${columnVisibilityVersion}`}
                      row={row}
                      isSelected={row.getIsSelected()}
                      columnSizing={columnSizing}
                      columnSizingVersion={effectiveColumnSizingVersion}
                      columnOrderVersion={columnOrderVersion}
                      columnVisibilityVersion={columnVisibilityVersion}
                    />
                  )}
                </div>
              );
            })}
          </div>

          {/* Infinite scroll loading indicator */}
          {isFetchingNextPage && (
            <div className="flex items-center justify-center py-3">
              <Loading01Icon className="h-4 w-4 animate-spin text-muted-foreground" />
              <span className="ml-2 text-xs text-muted-foreground">Loading more...</span>
            </div>
          )}

          {/* Clarify-style sticky summary footer */}
          <TableSummaryFooter
            columns={summaryColumns}
            rows={deferredContacts}
            defaultAggregations={{ email: 'filled' }}
            storageKey={`${workspaceId}:crm-contacts`}
          />
        </div>
      </div>

      {selectionBar}
    </div>
  );
}

interface GroupContext {
  groupRow: Row<CRMContact>;
  groupSelectionState: boolean | 'indeterminate';
  onToggleGroupSelection: (groupRow: Row<CRMContact>, checked: boolean) => void;
}

function renderHeaderCell(
  header: Header<CRMContact, unknown>,
  table: TanStackTable<CRMContact>,
  columnSizing: Record<string, number>,
  resetColumnSize: (columnId: string) => void,
  isReorderMode: boolean,
  groupContext?: GroupContext,
) {
  if (header.column.getIsGrouped()) return null;

  const defSize = header.column.columnDef.size ?? 150;
  const runtimeSize = header.getSize();
  const isResized = !!columnSizing[header.column.id];
  const canSort = !groupContext && header.column.getCanSort();
  const colId = header.column.id;
  const pinnedClass =
    colId === 'select'
      ? TABLE_PINNED_HEADER_LEFT
      : colId === 'email'
        ? TABLE_PINNED_HEADER_LEFT_NAME
        : '';
  const pinnedSt =
    colId === 'select'
      ? pinnedStyle('left', 0)
      : colId === 'email'
        ? pinnedStyle('left', CHECKBOX_COL_SIZE)
        : colId === 'actions'
          ? pinnedStyle('right', 0)
          : {};

  if (colId === 'actions') {
    if (groupContext) {
      return (
        <div
          key={header.id}
          className={TABLE_HEADER_CELL_ACTIONS}
          style={{ ...dynamicCellStyle(defSize, runtimeSize, isResized, 200), ...pinnedSt }}
          aria-hidden="true"
        />
      );
    }
    return (
      <TableAddFieldHeaderCell
        key={header.id}
        table={table}
        lockedColumnIds={LOCKED_CONTACT_COLUMNS}
        style={{ ...dynamicCellStyle(defSize, runtimeSize, isResized, 200), ...pinnedSt }}
      />
    );
  }

  if (colId === 'select') {
    return (
      <div
        key={header.id}
        className={`${TABLE_HEADER_CELL_SELECT} ${pinnedClass}`}
        style={{ ...dynamicCellStyle(defSize, runtimeSize, isResized, 200), ...pinnedSt }}
      >
        {groupContext ? (
          <div className="flex items-center" onClick={(event) => event.stopPropagation()}>
            <Checkbox
              checked={groupContext.groupSelectionState}
              onCheckedChange={(value) =>
                groupContext.onToggleGroupSelection(groupContext.groupRow, value === true)
              }
              aria-label="Select all in group"
            />
          </div>
        ) : (
          header.isPlaceholder ? null : flexRender(header.column.columnDef.header, header.getContext())
        )}
      </div>
    );
  }

  const icon = CONTACT_COLUMN_ICONS[colId];
  const label = header.isPlaceholder ? null : flexRender(header.column.columnDef.header, header.getContext());

  return (
    <div
      key={header.id}
      className={`${TABLE_HEADER_CELL} ${canSort ? TABLE_HEADER_CELL_SORTABLE : ''} ${pinnedClass}`}
      style={{ ...dynamicCellStyle(defSize, runtimeSize, isResized, 200), ...pinnedSt }}
    >
      {isReorderMode ? (
        <SortableTableHeader headerId={header.id} columnId={colId}>
          <TableColumnHeader
            header={header}
            icon={icon}
            label={label}
            disableMenu
            onResetWidth={resetColumnSize}
          />
        </SortableTableHeader>
      ) : (
        <TableColumnHeader
          header={header}
          icon={icon}
          label={label}
          canHide={!LOCKED_CONTACT_COLUMNS.has(colId)}
          disableMenu={Boolean(groupContext)}
          onResetWidth={resetColumnSize}
        />
      )}
    </div>
  );
}

// ── Group Header Row ──────────────────────────────────────────────

interface GroupHeaderRowProps {
  row: Row<CRMContact>;
}

function areGroupHeaderRowPropsEqual(prev: GroupHeaderRowProps, next: GroupHeaderRowProps): boolean {
  return (
    prev.row.id === next.row.id &&
    prev.row.getIsExpanded() === next.row.getIsExpanded() &&
    prev.row.subRows.length === next.row.subRows.length
  );
}

const MemoGroupHeaderRow = memo(function GroupHeaderRow({ row }: GroupHeaderRowProps) {
  const subRows = row.subRows;
  const count = subRows.length;
  const groupValue = row.groupingValue as string;

  return (
    <div
      className={TABLE_GROUP_ROW}
      onClick={() => row.toggleExpanded()}
    >
      <span className={TABLE_GROUP_ROW_INNER}>
        {row.getIsExpanded() ? (
          <ArrowDown01Icon className="h-3.5 w-3.5 text-muted-foreground" />
        ) : (
          <ArrowRight01Icon className="h-3.5 w-3.5 text-muted-foreground" />
        )}
        <span className="capitalize">{groupValue}</span>
        <span className="ml-2 text-xs font-normal tabular-nums text-muted-foreground">
          {count} {count === 1 ? 'contact' : 'contacts'}
        </span>
      </span>
    </div>
  );
}, areGroupHeaderRowPropsEqual);

// ── Data Row ──────────────────────────────────────────────────────

interface DataRowProps {
  row: Row<CRMContact>;
  isSelected: boolean;
  columnSizing: Record<string, number>;
  columnSizingVersion: string;
  columnOrderVersion: string;
  columnVisibilityVersion: string;
}

function areDataRowPropsEqual(prev: DataRowProps, next: DataRowProps): boolean {
  return (
    prev.row.id === next.row.id &&
    prev.row.original === next.row.original &&
    prev.isSelected === next.isSelected &&
    prev.columnSizingVersion === next.columnSizingVersion &&
    prev.columnOrderVersion === next.columnOrderVersion &&
    prev.columnVisibilityVersion === next.columnVisibilityVersion
  );
}

const MemoDataRow = memo(function DataRow({
  row,
  isSelected,
  columnSizing,
  columnSizingVersion,
  columnOrderVersion,
  columnVisibilityVersion,
}: DataRowProps) {
  void columnSizingVersion; void columnOrderVersion; void columnVisibilityVersion;
  return (
    <div className={TABLE_ROW} data-state={isSelected ? 'selected' : undefined}>
      {row.getVisibleCells().map((cell) => {
        if (cell.column.getIsGrouped()) return null;
        const { defSize, runtimeSize, isResized } = resolveColumnRuntimeSize(cell.column, columnSizing);
        const colId = cell.column.id;
        const pinnedClass =
          colId === 'select'
            ? TABLE_PINNED_LEFT
            : colId === 'email'
              ? TABLE_PINNED_LEFT_NAME
              : colId === 'actions'
                ? TABLE_PINNED_RIGHT
                : '';
        const pinnedSt =
          colId === 'select'
            ? pinnedStyle('left', 0)
            : colId === 'email'
              ? pinnedStyle('left', CHECKBOX_COL_SIZE)
              : colId === 'actions'
                ? pinnedStyle('right', 0)
                : {};
        const isEditableCol = EDITABLE_CONTACT_COLUMNS.has(colId);
        return (
          <div
            key={cell.id}
            className={`${colId === 'select' ? TABLE_CELL_SELECT : TABLE_CELL} ${colId === 'actions' ? 'justify-center px-0' : ''} ${isEditableCol ? 'px-0' : ''} ${pinnedClass}`}
            style={{ ...dynamicCellStyle(defSize, runtimeSize, isResized, 200), ...pinnedSt }}
          >
            {colId === 'select' ? (
              <Checkbox
                checked={isSelected}
                onCheckedChange={(value) => row.toggleSelected(value === true)}
                onClick={(e) => e.stopPropagation()}
                className={TABLE_CHECKBOX_HOVER}
                aria-label="Select row"
              />
            ) : (
              flexRender(cell.column.columnDef.cell, cell.getContext())
            )}
          </div>
        );
      })}
    </div>
  );
}, areDataRowPropsEqual);

// ── Inline Editing Cells ──────────────────────────────────────────

const InlineLifecycleCell = memo(function InlineLifecycleCell({
  contact,
  onUpdate,
}: {
  contact: CRMContact;
  onUpdate: (id: string, patch: Partial<CRMContact>) => void;
}) {
  const [isEditing, setIsEditing] = useState(false);

  if (isEditing) {
    return (
      <div className="flex size-full items-center px-1.5">
        <select
          autoFocus
          className="h-7 w-full rounded-md border border-border bg-background px-2 text-xs outline-none"
          value={contact.lifecycle_stage}
          onBlur={() => setIsEditing(false)}
          onClick={(e) => e.stopPropagation()}
          onChange={(e) => {
            const value = e.target.value as LifecycleStage;
            setIsEditing(false);
            if (value !== contact.lifecycle_stage) {
              onUpdate(contact.id, { lifecycle_stage: value });
            }
          }}
        >
          {LIFECYCLE_STAGE_OPTIONS.map((s) => (
            <option key={s.value} value={s.value}>
              {s.label}
            </option>
          ))}
        </select>
      </div>
    );
  }

  return (
    <button
      type="button"
      className={`${TABLE_EDITABLE_CELL} px-2.5 text-left`}
      onClick={(e) => {
        e.stopPropagation();
        setIsEditing(true);
      }}
    >
      <Badge variant="outline" className={`h-5 rounded-full px-2 text-xs font-medium capitalize ${LIFECYCLE_BADGE_CLASSNAMES[contact.lifecycle_stage] ?? ''}`}>
        {contact.lifecycle_stage.replace(/_/g, ' ')}
      </Badge>
    </button>
  );
});

const InlineLeadStatusCell = memo(function InlineLeadStatusCell({
  contact,
  onUpdate,
}: {
  contact: CRMContact;
  onUpdate: (id: string, patch: Partial<CRMContact>) => void;
}) {
  const [isEditing, setIsEditing] = useState(false);

  if (isEditing) {
    return (
      <div className="flex size-full items-center px-1.5">
        <select
          autoFocus
          className="h-7 w-full rounded-md border border-border bg-background px-2 text-xs outline-none"
          value={contact.lead_status}
          onBlur={() => setIsEditing(false)}
          onClick={(e) => e.stopPropagation()}
          onChange={(e) => {
            const value = e.target.value as LeadStatus;
            setIsEditing(false);
            if (value !== contact.lead_status) {
              onUpdate(contact.id, { lead_status: value });
            }
          }}
        >
          {LEAD_STATUS_OPTIONS.map((s) => (
            <option key={s.value} value={s.value}>
              {s.label}
            </option>
          ))}
        </select>
      </div>
    );
  }

  return (
    <button
      type="button"
      className={`${TABLE_EDITABLE_CELL} px-2.5 text-left text-ui text-foreground/85`}
      onClick={(e) => {
        e.stopPropagation();
        setIsEditing(true);
      }}
    >
      <span className="truncate capitalize">{contact.lead_status.replace(/_/g, ' ')}</span>
    </button>
  );
});

const InlineOwnerCell = memo(function InlineOwnerCell({
  contact,
  assignableMembers,
  ownerNameMap,
  onUpdate,
}: {
  contact: CRMContact;
  assignableMembers: AssignableMember[];
  ownerNameMap: Map<string, string>;
  onUpdate: (id: string, patch: Partial<CRMContact>) => void;
}) {
  const ownerName = contact.owner_member_id ? ownerNameMap.get(contact.owner_member_id) ?? 'Unknown' : null;

  return (
    <MemberPickerPopover
      value={contact.owner_member_id || '__none__'}
      members={assignableMembers}
      noneLabel="Unassigned"
      onChange={(value) => {
        onUpdate(contact.id, { owner_member_id: value === '__none__' ? '' : value });
      }}
      triggerClassName={`${TABLE_EDITABLE_CELL} gap-2 truncate px-2.5 text-ui`}
      contentClassName="w-[220px]"
      renderTrigger={() => {
        const selectedMember = findAssignableMember(assignableMembers, contact.owner_member_id);
        return selectedMember ? (
          <>
            <UserAvatar
              name={selectedMember.display_name || selectedMember.email}
              avatarUrl={selectedMember.avatar_url}
              avatarStyle={selectedMember.avatar_style}
              avatarSeed={selectedMember.avatar_seed}
              avatarBackgroundMode={selectedMember.avatar_background_mode}
              avatarBackgroundColor={selectedMember.avatar_background_color}
              className="size-5 shrink-0"
            />
            <span className="min-w-0 truncate text-foreground/90">{ownerName}</span>
          </>
        ) : (
          <span className="flex items-center gap-1.5 text-xs text-muted-foreground opacity-0 transition-opacity group-hover/tablecell:opacity-100">
            <UserAdd01Icon className="size-3.5" /> Assign
          </span>
        );
      }}
    />
  );
});

const InlineActionsCell = memo(function InlineActionsCell({
  contact,
  onOpen,
  onDelete,
}: {
  contact: CRMContact;
  onOpen: (id: string) => void;
  onDelete: (id: string) => void;
}) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button
          type="button"
          aria-label="Row actions"
          className={`grid size-[36px] cursor-pointer place-items-center text-muted-foreground transition-colors hover:bg-muted/80 hover:text-foreground ${TABLE_ROW_ACTION_HOVER}`}
          onClick={(e) => e.stopPropagation()}
        >
          <MoreHorizontalIcon className="size-4" />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-[140px]">
        <DropdownMenuItem onClick={() => onOpen(contact.id)}>
          <LinkSquare01Icon className="mr-2 h-3.5 w-3.5" />
          Open
        </DropdownMenuItem>
        <DropdownMenuItem
          className="text-destructive focus:text-destructive"
          onClick={() => onDelete(contact.id)}
        >
          <Delete01Icon className="mr-2 h-3.5 w-3.5" />
          Delete
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
});
