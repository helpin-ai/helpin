import { useTableSurface } from '@/hooks/useTableSurface';
import { memo, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import {
  useReactTable,
  getCoreRowModel,
  getGroupedRowModel,
  getExpandedRowModel,
  getSortedRowModel,
  flexRender,
  createColumnHelper,
  type GroupingState,
  type ExpandedState,
  type Row,
  type RowSelectionState,
  type SortingState,
  type ColumnSizingState,
  type OnChangeFn,
  type VisibilityState,
} from '@tanstack/react-table';
import { useVirtualizer } from '@tanstack/react-virtual';
import {
  ArrowDown01Icon,
  ArrowRight01Icon,
  Briefcase01Icon,
  Building03Icon,
  Calendar01Icon,
  Delete01Icon,
  DollarCircleIcon,
  Globe02Icon,
  LinkSquare01Icon,
  Loading01Icon,
  MoreHorizontalIcon,
  PlusSignIcon,
  Tag01Icon,
  UserAdd01Icon,
  UserGroupIcon,
  UserIcon,
} from '@/lib/icons';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Favicon } from '@/components/ui/favicon';
import { format, parseISO } from 'date-fns';
import { crmCompanyService } from '@/lib/services/crmService';
import { MemberPickerPopover } from '@/components/pm/MemberPickerPopover';
import { UserAvatar } from '@/components/pm/UserAvatar';
import { findAssignableMember } from '@/lib/assignableMembers';
import {
  TABLE_CONTAINER,
  TABLE_HEADER,
  TABLE_HEADER_CELL,
  TABLE_HEADER_CELL_SELECT,
  TABLE_ROW,
  TABLE_CELL,
  TABLE_CELL_SELECT,
  TABLE_NAME_TEXT,
  TABLE_GROUP_ROW,
  TABLE_GROUP_ROW_INNER,
  TABLE_HEADER_CELL_SORTABLE,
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
  ACTIONS_COL_SIZE,
  CHECKBOX_COL_SIZE,
  computeAutoFitColumnWidth,
  dynamicCellStyle,
  pinnedStyle,
  resolveColumnRuntimeSize,
  virtualRowStyle,
} from '@/lib/tableStyles';
import {
  TableAddFieldHeaderCell,
  TableCellCopyAction,
  TableColumnHeader,
  TablePill,
  TableSummaryFooter,
  type TableSummaryColumnSpec,
} from '@/components/ui/data-table-primitives';
import type { CRMCompany } from '@/lib/crmTypes';
import { shouldFetchNextContactPage } from '@/lib/contactInfiniteScroll';
import type { AssignableMember } from '@/lib/types';
import { ColumnVisibilityPopover } from '@/components/crm/ColumnVisibilityPopover';
import { customPropertyLabel, formatCustomPropertyValue } from '@/lib/crmCustomProperties';
import {
  customPropertyColumnId,
  effectiveCompanyColumnVisibility,
  readCompanyColumnVisibility,
  writeCompanyColumnVisibility,
} from '@/lib/crmCompanyFilters';

export type CompanyGroupByOption = 'none' | 'industry' | 'owner';

const GROUP_COLUMN_MAP: Record<CompanyGroupByOption, string | null> = {
  none: null,
  industry: 'industryName',
  owner: 'ownerName',
};

const COMPANY_COLUMN_ICONS: Record<string, ReactNode> = {
  name: <Building03Icon />,
  domain: <Globe02Icon />,
  industryName: <Briefcase01Icon />,
  employeeCount: <UserGroupIcon />,
  annualRevenue: <DollarCircleIcon />,
  ownerName: <UserIcon />,
  createdAt: <Calendar01Icon />,
};

const LOCKED_COMPANY_COLUMNS = new Set(['name']);

const columnHelper = createColumnHelper<CRMCompany>();

interface CompaniesTableProps {
  companies: CRMCompany[];
  workspaceId: string;
  assignableMembers: AssignableMember[];
  ownerNameMap: Map<string, string>;
  groupBy: CompanyGroupByOption;
  isLoading: boolean;
  hasNextPage?: boolean;
  isFetchingNextPage?: boolean;
  onFetchNextPage?: () => void;
  onRowClick: (id: string) => void;
  onCreateClick?: () => void;
  onCompanyUpdated?: () => void;
  onCompanyDeleted?: () => void;
  toolbarContainer?: HTMLElement | null;
  /** Custom property keys in use; each becomes a column, hidden until shown. */
  customPropertyKeys?: string[];
  /**
   * Actions for selected companies. When given, rows can be selected and the
   * actions float over the table while a selection exists.
   */
  renderBulkActions?: (selectedIds: string[], clearSelection: () => void) => React.ReactNode;
}

const NO_CUSTOM_PROPERTY_KEYS: string[] = [];

export function CompaniesTable({
  companies,
  workspaceId,
  assignableMembers,
  ownerNameMap,
  groupBy,
  isLoading,
  hasNextPage,
  isFetchingNextPage,
  onFetchNextPage,
  onRowClick,
  onCreateClick,
  onCompanyUpdated,
  onCompanyDeleted,
  toolbarContainer,
  customPropertyKeys = NO_CUSTOM_PROPERTY_KEYS,
  renderBulkActions,
}: CompaniesTableProps) {
  const selectable = Boolean(renderBulkActions);
  const [localCompanies, setLocalCompanies] = useState<CRMCompany[]>(companies);
  const [expanded, setExpanded] = useState<ExpandedState>(true);
  const [rowSelection, setRowSelection] = useState<RowSelectionState>({});
  const [sorting, setSorting] = useState<SortingState>([]);
  const [columnSizing, setColumnSizing] = useState<ColumnSizingState>(() => {
    try {
      const raw = localStorage.getItem(`teampulse:table-sizing:${workspaceId}:crm-companies`);
      return raw ? JSON.parse(raw) : {};
    } catch {
      return {};
    }
  });
  useEffect(() => {
    const t = setTimeout(() => {
      try {
        localStorage.setItem(`teampulse:table-sizing:${workspaceId}:crm-companies`, JSON.stringify(columnSizing));
      } catch {
        // ignore storage errors
      }
    }, 300);
    return () => clearTimeout(t);
  }, [workspaceId, columnSizing]);

  const resetColumnSize = useCallback((columnId: string) => {
    setColumnSizing((prev) => {
      const next = { ...prev };
      delete next[columnId];
      return next;
    });
  }, []);

  // Saved per workspace; the page keys this table by workspace so it re-reads on switch.
  const [savedColumnVisibility, setSavedColumnVisibility] = useState<VisibilityState>(
    () => readCompanyColumnVisibility(workspaceId),
  );
  const customColumnIds = useMemo(
    () => customPropertyKeys.map(customPropertyColumnId),
    [customPropertyKeys],
  );
  const columnVisibility = useMemo(
    () => effectiveCompanyColumnVisibility(savedColumnVisibility, customColumnIds),
    [savedColumnVisibility, customColumnIds],
  );
  const setColumnVisibility: OnChangeFn<VisibilityState> = useCallback((updater) => {
    setSavedColumnVisibility((current) => {
      const base = effectiveCompanyColumnVisibility(current, customColumnIds);
      return typeof updater === 'function' ? updater(base) : updater;
    });
  }, [customColumnIds]);
  useEffect(() => {
    writeCompanyColumnVisibility(workspaceId, savedColumnVisibility);
  }, [workspaceId, savedColumnVisibility]);
  const nameColumnSize = useMemo(
    () =>
      computeAutoFitColumnWidth(
        localCompanies.map((c) => c.name),
        { minWidth: 180, maxWidth: 380, extraPx: 62 },
      ),
    [localCompanies],
  );
  const columnSizingVersion = useMemo(() => `${nameColumnSize}:${JSON.stringify(columnSizing)}`, [nameColumnSize, columnSizing]);
  const columnVisibilityVersion = useMemo(
    () => JSON.stringify(columnVisibility),
    [columnVisibility],
  );
  const parentRef = useRef<HTMLDivElement>(null);
  const tableSurfaceRef = useTableSurface(parentRef);

  useEffect(() => { setLocalCompanies(companies); }, [companies]);

  // Escape clears active row selection (Clarify keyboard ergonomics)
  useEffect(() => {
    if (Object.keys(rowSelection).length === 0) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setRowSelection({});
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [rowSelection]);

  const updateCompanyField = useCallback(
    async (companyId: string, patch: Partial<CRMCompany>) => {
      let snapshot: CRMCompany[] = [];
      setLocalCompanies((current) => {
        snapshot = current;
        return current.map((c) => (c.id === companyId ? { ...c, ...patch } : c));
      });

      const { display_id: _did, workspace_id: _wid, custom_properties: _cp, created_at: _ca, updated_at: _ua, id: _id, ...apiSafe } = patch as Record<string, unknown>;
      const { error } = await crmCompanyService.update(workspaceId, companyId, apiSafe);
      if (error) setLocalCompanies(snapshot);
      else onCompanyUpdated?.();
    },
    [workspaceId, onCompanyUpdated],
  );

  const handleDelete = useCallback(async (companyId: string) => {
    const { error } = await crmCompanyService.remove(workspaceId, companyId);
    if (!error) {
      setLocalCompanies((current) => current.filter((c) => c.id !== companyId));
      onCompanyDeleted?.();
    }
  }, [workspaceId, onCompanyDeleted]);

  const tableColumns = useMemo(
    () => [
      ...(selectable ? [columnHelper.display({
        id: 'select',
        size: CHECKBOX_COL_SIZE,
        enableGrouping: false,
        enableSorting: false,
        enableResizing: false,
        enableHiding: false,
        header: ({ table }) => (
          <Checkbox
            checked={table.getIsAllRowsSelected() ? true : table.getIsSomeRowsSelected() ? 'indeterminate' : false}
            onCheckedChange={(value) => table.toggleAllRowsSelected(value === true)}
            aria-label="Select all companies"
          />
        ),
        // DataRow renders the row checkbox from its isSelected prop.
        cell: () => null,
      })] : []),
      columnHelper.accessor('name', {
        id: 'name',
        header: 'Company',
        size: nameColumnSize,
        minSize: 150,
        enableGrouping: false,
        enableHiding: false,
        cell: (info) => {
          const name = info.getValue();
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
                <Favicon
                  src={info.row.original.logo_url}
                  url={info.row.original.domain}
                  name={name}
                  size={20}
                  className="size-5 shrink-0 rounded-[4px]"
                  fallbackClassName="text-[10px] rounded-[4px]"
                />
                <span className="min-w-0 truncate">{name}</span>
              </button>
              <TableCellCopyAction value={name} label="Copy company name" />
            </>
          );
        },
      }),
      columnHelper.accessor('domain', {
        id: 'domain',
        header: 'Domain',
        size: 200,
        enableGrouping: false,
        cell: (info) => {
          const domain = info.getValue();
          if (!domain) return null;
          const href = domain.startsWith('http') ? domain : `https://${domain}`;
          return (
            <>
              <TablePill href={href}>{domain}</TablePill>
              <TableCellCopyAction value={domain} label="Copy domain" />
            </>
          );
        },
      }),
      columnHelper.accessor(
        (row) => row.industry ?? 'Unknown',
        {
          id: 'industryName',
          header: 'Industry',
          size: 165,
          cell: (info) => {
            const industry = info.row.original.industry;
            if (!industry) return null;
            return <span className="min-w-0 truncate text-ui text-foreground/80">{industry}</span>;
          },
        }
      ),
      columnHelper.accessor('employee_count', {
        id: 'employeeCount',
        header: 'Employees',
        size: 120,
        enableGrouping: false,
        cell: (info) => {
          const val = info.getValue();
          if (val == null) return null;
          return (
            <span className="truncate text-ui tabular-nums text-foreground/80">
              {new Intl.NumberFormat().format(val)}
            </span>
          );
        },
      }),
      columnHelper.accessor('annual_revenue', {
        id: 'annualRevenue',
        header: 'Revenue',
        size: 140,
        enableGrouping: false,
        cell: (info) => {
          const val = info.getValue();
          if (val == null) return null;
          return (
            <span className="truncate text-ui tabular-nums text-foreground/80">
              {`$${new Intl.NumberFormat().format(val)}`}
            </span>
          );
        },
      }),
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
              company={info.row.original}
              assignableMembers={assignableMembers}
              ownerNameMap={ownerNameMap}
              onUpdate={updateCompanyField}
            />
          ),
        }
      ),
      ...customPropertyKeys.map((key) =>
        columnHelper.accessor(
          (row) => formatCustomPropertyValue(row.custom_properties?.[key]) ?? '',
          {
            id: customPropertyColumnId(key),
            header: customPropertyLabel(key),
            size: 165,
            enableGrouping: false,
            cell: (info) => {
              const value = info.getValue();
              if (!value) return null;
              return (
                <>
                  <span className="min-w-0 truncate text-ui text-foreground/80" title={value}>{value}</span>
                  <TableCellCopyAction value={value} />
                </>
              );
            },
          },
        ),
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
            company={info.row.original}
            onOpen={onRowClick}
            onDelete={handleDelete}
          />
        ),
      }),
    ],
    [selectable, nameColumnSize, ownerNameMap, assignableMembers, onRowClick, updateCompanyField, handleDelete, customPropertyKeys],
  );

  const grouping: GroupingState = useMemo(() => {
    const colId = GROUP_COLUMN_MAP[groupBy];
    return colId ? [colId] : [];
  }, [groupBy]);

  const table = useReactTable({
    data: localCompanies,
    columns: tableColumns,
    state: {
      grouping,
      expanded,
      rowSelection,
      sorting,
      columnSizing,
      columnVisibility,
    },
    onExpandedChange: setExpanded,
    onRowSelectionChange: setRowSelection,
    onSortingChange: setSorting,
    onColumnSizingChange: setColumnSizing,
    onColumnVisibilityChange: setColumnVisibility,
    enableRowSelection: true,
    enableColumnResizing: true,
    columnResizeMode: 'onChange',
    autoResetExpanded: false,
    getRowId: (row) => row.id,
    getExpandedRowModel: getExpandedRowModel(),
    getGroupedRowModel: getGroupedRowModel(),
    getSortedRowModel: getSortedRowModel(),
    getCoreRowModel: getCoreRowModel(),
  });

  const { rows } = table.getRowModel();
  const toolbarPortal = toolbarContainer
    ? createPortal(
        <ColumnVisibilityPopover
          table={table}
          visibilityState={columnVisibility}
          lockedColumnIds={LOCKED_COMPANY_COLUMNS}
        />,
        toolbarContainer,
      )
    : null;

  const estimateSize = useCallback(
    (index: number) => rows[index]?.getIsGrouped() ? GROUP_ROW_HEIGHT : ROW_HEIGHT,
    [rows],
  );

  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => parentRef.current,
    estimateSize,
    overscan: 20,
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

  const namePinnedOffset = selectable ? CHECKBOX_COL_SIZE : 0;

  const summaryColumns = useMemo<TableSummaryColumnSpec<CRMCompany>[]>(() => {
    const visibleHeaders = table.getHeaderGroups()[0]?.headers ?? [];
    return visibleHeaders
      .filter((h) => !h.column.getIsGrouped())
      .map((header) => {
        const colId = header.column.id;
        const { defSize, runtimeSize, isResized } = resolveColumnRuntimeSize(header.column, columnSizing);
        const valueType =
          colId === 'employeeCount'
            ? 'number'
            : colId === 'annualRevenue'
              ? 'currency'
              : 'text';
        const getValue = (c: CRMCompany): unknown => {
          switch (colId) {
            case 'name': return c.name;
            case 'domain': return c.domain;
            case 'industryName': return c.industry;
            case 'employeeCount': return c.employee_count;
            case 'annualRevenue': return c.annual_revenue;
            case 'ownerName': return c.owner_member_id;
            case 'createdAt': return c.created_at;
            default: {
              const key = customPropertyKeys.find((k) => customPropertyColumnId(k) === colId);
              return key ? formatCustomPropertyValue(c.custom_properties?.[key]) : undefined;
            }
          }
        };
        return {
          id: colId,
          defSize,
          runtimeSize,
          isResized,
          minFlexWidth: 200,
          pinnedLeftOffset:
            colId === 'select' ? 0 : colId === 'name' ? namePinnedOffset : undefined,
          isPinnedLeftEdge: colId === 'name',
          isPinnedRight: colId === 'actions',
          isSelect: colId === 'select',
          isActions: colId === 'actions',
          valueType,
          getValue,
        };
      });
  }, [table, columnSizing, columnVisibilityVersion, namePinnedOffset, customPropertyKeys]);

  if (isLoading) {
    return (
      <>
        {toolbarPortal}
        <div className="flex flex-1 items-center justify-center text-sm text-muted-foreground">
          <Loading01Icon className="mr-2 h-4 w-4 animate-spin" />
          Loading companies...
        </div>
      </>
    );
  }

  if (companies.length === 0) {
    return (
      <>
        {toolbarPortal}
        <div className="flex flex-col items-center justify-center py-16 text-center">
          <div className="flex h-16 w-16 items-center justify-center rounded-full bg-muted">
            <Building03Icon className="h-8 w-8 text-muted-foreground/50" />
          </div>
          <h3 className="mt-4 text-base font-medium">No companies yet</h3>
          <p className="mt-1 max-w-sm text-sm text-muted-foreground">
            Add your first company to track organizations
          </p>
          {onCreateClick && (
            <Button size="sm" className="mt-4" onClick={onCreateClick}>
              <PlusSignIcon className="mr-1 h-4 w-4" />
              Create Company
            </Button>
          )}
        </div>
      </>
    );
  }

  const selectedIds = Object.keys(rowSelection).filter((id) => rowSelection[id] && localCompanies.some((company) => company.id === id));
  const bulkActions = renderBulkActions && selectedIds.length > 0 ? (
    // Sits above the floating Ask Agent dock & sticky footer.
    <div className="pointer-events-none absolute inset-x-0 bottom-16 z-30 flex justify-center px-3">
      {renderBulkActions(selectedIds, () => setRowSelection({}))}
    </div>
  ) : null;

  return (
    <div className="relative flex h-full min-h-0 flex-1 flex-col gap-2">
      {toolbarPortal}
      {bulkActions}
      {/* Table */}
      <div ref={tableSurfaceRef} className={TABLE_CONTAINER}>
        <div className="flex min-h-full min-w-fit flex-col">
          {/* Header */}
          <div className={TABLE_HEADER}>
            {table.getHeaderGroups().map((headerGroup) => (
              <div key={headerGroup.id} className="flex items-center">
                {headerGroup.headers.map((header) => {
                  if (header.column.getIsGrouped()) return null;
                  const defSize = header.column.columnDef.size ?? 150;
                  const runtimeSize = header.getSize();
                  const isResized = !!columnSizing[header.column.id];
                  const canSort = header.column.getCanSort();
                  const colId = header.column.id;
                  const pinnedClass =
                    colId === 'select'
                      ? TABLE_PINNED_HEADER_LEFT
                      : colId === 'name'
                        ? TABLE_PINNED_HEADER_LEFT_NAME
                        : '';
                  const pinnedSt =
                    colId === 'select'
                      ? pinnedStyle('left', 0)
                      : colId === 'name'
                        ? pinnedStyle('left', namePinnedOffset)
                        : colId === 'actions'
                          ? pinnedStyle('right', 0)
                          : {};
                  if (colId === 'actions') {
                    return (
                      <TableAddFieldHeaderCell
                        key={header.id}
                        table={table}
                        lockedColumnIds={LOCKED_COMPANY_COLUMNS}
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
                        {header.isPlaceholder ? null : flexRender(header.column.columnDef.header, header.getContext())}
                      </div>
                    );
                  }
                  const icon = COMPANY_COLUMN_ICONS[colId] ?? <Tag01Icon />;
                  return (
                    <div
                      key={header.id}
                      className={`${TABLE_HEADER_CELL} ${canSort ? TABLE_HEADER_CELL_SORTABLE : ''} ${pinnedClass}`}
                      style={{ ...dynamicCellStyle(defSize, runtimeSize, isResized, 200), ...pinnedSt }}
                    >
                      <TableColumnHeader
                        header={header}
                        icon={icon}
                        canHide={!LOCKED_COMPANY_COLUMNS.has(colId)}
                        onResetWidth={resetColumnSize}
                        label={
                          header.isPlaceholder
                            ? null
                            : flexRender(header.column.columnDef.header, header.getContext())
                        }
                      />
                    </div>
                  );
                })}
              </div>
            ))}
          </div>

          {/* Virtualized body */}
          <div
            className="flex-1"
            style={{ height: `${virtualizer.getTotalSize()}px`, minHeight: `${virtualizer.getTotalSize()}px`, position: 'relative', width: '100%' }}
          >
            {virtualItems.map((virtualRow) => {
              const row = rows[virtualRow.index] as Row<CRMCompany>;
              const isGrouped = row.getIsGrouped();

              return (
                <div
                  key={row.id}
                  data-index={virtualRow.index}
                  style={{ ...virtualRowStyle(virtualRow.start), contain: 'paint', willChange: 'transform' }}
                >
                  {isGrouped ? (
                    <MemoGroupHeaderRow row={row} />
                  ) : (
                    <MemoDataRow
                      key={`${row.id}:${columnVisibilityVersion}`}
                      row={row}
                      isSelected={row.getIsSelected()}
                      namePinnedOffset={namePinnedOffset}
                      columnSizing={columnSizing}
                      columnSizingVersion={columnSizingVersion}
                      columnVisibilityVersion={columnVisibilityVersion}
                    />
                  )}
                </div>
              );
            })}
          </div>

          {isFetchingNextPage && (
            <div className="flex items-center justify-center py-3">
              <Loading01Icon className="h-4 w-4 animate-spin text-muted-foreground" />
              <span className="ml-2 text-xs text-muted-foreground">Loading more...</span>
            </div>
          )}

          {/* Clarify-style sticky summary footer */}
          <TableSummaryFooter
            columns={summaryColumns}
            rows={localCompanies}
            defaultAggregations={{ name: 'filled' }}
            storageKey={`${workspaceId}:crm-companies`}
          />
        </div>
      </div>
    </div>
  );
}

// ── Group Header Row ──────────────────────────────────────────────

const MemoGroupHeaderRow = memo(function GroupHeaderRow({ row }: { row: Row<CRMCompany> }) {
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
        <span>{groupValue}</span>
        <span className="ml-2 text-xs font-normal tabular-nums text-muted-foreground">
          {count} {count === 1 ? 'company' : 'companies'}
        </span>
      </span>
    </div>
  );
});

// ── Data Row ──────────────────────────────────────────────────────

interface CompanyDataRowProps {
  row: Row<CRMCompany>;
  isSelected: boolean;
  namePinnedOffset: number;
  columnSizing: Record<string, number>;
  columnSizingVersion: string;
  columnVisibilityVersion: string;
}

function areCompanyDataRowPropsEqual(prev: CompanyDataRowProps, next: CompanyDataRowProps): boolean {
  return (
    prev.row.id === next.row.id &&
    prev.row.original === next.row.original &&
    prev.isSelected === next.isSelected &&
    prev.namePinnedOffset === next.namePinnedOffset &&
    prev.columnSizingVersion === next.columnSizingVersion &&
    prev.columnVisibilityVersion === next.columnVisibilityVersion
  );
}

const MemoDataRow = memo(function DataRow({
  row,
  isSelected,
  namePinnedOffset,
  columnSizing,
  columnSizingVersion,
  columnVisibilityVersion,
}: CompanyDataRowProps) {
  void columnSizingVersion;
  void columnVisibilityVersion;
  return (
    <div
      className={TABLE_ROW}
      data-state={isSelected ? 'selected' : undefined}
      data-column-sizing={columnSizingVersion}
    >
      {row.getVisibleCells().map((cell) => {
        if (cell.column.getIsGrouped()) return null;
        const { defSize, runtimeSize, isResized } = resolveColumnRuntimeSize(cell.column, columnSizing);
        const colId = cell.column.id;
        const pinnedClass =
          colId === 'select'
            ? TABLE_PINNED_LEFT
            : colId === 'name'
              ? TABLE_PINNED_LEFT_NAME
              : colId === 'actions'
                ? TABLE_PINNED_RIGHT
                : '';
        const pinnedSt =
          colId === 'select'
            ? pinnedStyle('left', 0)
            : colId === 'name'
              ? pinnedStyle('left', namePinnedOffset)
              : colId === 'actions'
                ? pinnedStyle('right', 0)
                : {};
        const isEditableCol = colId === 'ownerName';
        return (
          <div
            key={cell.id}
            className={`${colId === 'select' ? TABLE_CELL_SELECT : TABLE_CELL} ${colId === 'actions' ? 'justify-center px-0' : ''} ${isEditableCol ? 'px-0' : ''} ${pinnedClass}`}
            style={{ ...dynamicCellStyle(defSize, runtimeSize, isResized, 200), ...pinnedSt }}
          >
            {colId === 'select' ? (
              // The checkbox reads isSelected so a memoized row redraws it.
              <Checkbox
                checked={isSelected}
                onCheckedChange={(value) => row.toggleSelected(value === true)}
                onClick={(e) => e.stopPropagation()}
                className={TABLE_CHECKBOX_HOVER}
                aria-label={`Select ${row.original.name}`}
              />
            ) : flexRender(cell.column.columnDef.cell, cell.getContext())}
          </div>
        );
      })}
    </div>
  );
}, areCompanyDataRowPropsEqual);

// ── Inline Editing Cells ──────────────────────────────────────────

function InlineOwnerCell({
  company,
  assignableMembers,
  ownerNameMap,
  onUpdate,
}: {
  company: CRMCompany;
  assignableMembers: AssignableMember[];
  ownerNameMap: Map<string, string>;
  onUpdate: (id: string, patch: Partial<CRMCompany>) => void;
}) {
  const ownerName = company.owner_member_id ? ownerNameMap.get(company.owner_member_id) ?? 'Unknown' : null;

  return (
    <MemberPickerPopover
      value={company.owner_member_id || '__none__'}
      members={assignableMembers}
      noneLabel="Unassigned"
      onChange={(value) => {
        onUpdate(company.id, { owner_member_id: value === '__none__' ? '' : value });
      }}
      triggerClassName={`${TABLE_EDITABLE_CELL} gap-2 truncate px-2.5 text-ui`}
      contentClassName="w-[220px]"
      renderTrigger={() => {
        const selectedMember = findAssignableMember(assignableMembers, company.owner_member_id);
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
}

function InlineActionsCell({
  company,
  onOpen,
  onDelete,
}: {
  company: CRMCompany;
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
        <DropdownMenuItem onClick={() => onOpen(company.id)}>
          <LinkSquare01Icon className="mr-2 h-3.5 w-3.5" />
          Open
        </DropdownMenuItem>
        <DropdownMenuItem
          className="text-destructive focus:text-destructive"
          onClick={() => onDelete(company.id)}
        >
          <Delete01Icon className="mr-2 h-3.5 w-3.5" />
          Delete
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
