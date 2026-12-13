import { useDealEdits } from './useDealEdits';
import { DealStageSelect, DealStageContent } from './DealStageSelect';
import { comparableDealTotal, revenueSuffix } from './dealCreationDefaults';
import { useTableSurface } from '@/hooks/useTableSurface';
import { memo, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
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
} from '@tanstack/react-table';
import { useVirtualizer } from '@tanstack/react-virtual';
import {
  ArrowDown01Icon,
  ArrowRight01Icon,
  Calendar01Icon,
  Calendar03Icon,
  ChartIncreaseIcon,
  Delete01Icon,
  DollarCircleIcon,
  HashtagIcon,
  LinkSquare01Icon,
  Loading01Icon,
  MoreHorizontalIcon,
  PlusSignIcon,
  Tag01Icon,
  UserAdd01Icon,
  UserIcon,
} from '@/lib/icons';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Calendar } from '@/components/ui/calendar';
import { format, parseISO } from 'date-fns';
import { crmDealService } from '@/lib/services/crmService';
import { StageTypeIcon, STAGE_TYPE_CONFIG } from '@/lib/crmConstants';
import { UserAvatar } from '@/components/pm/UserAvatar';
import { Button } from '@/components/ui/button';
import { useDealDisplayStore } from '@/stores/dealDisplayStore';
import { MemberPickerPopover } from '@/components/pm/MemberPickerPopover';
import { findAssignableMember } from '@/lib/assignableMembers';
import {
  TABLE_CONTAINER,
  TABLE_HEADER,
  TABLE_HEADER_CELL,
  TABLE_ROW,
  TABLE_CELL,
  TABLE_NAME_TEXT,
  TABLE_GROUP_ROW,
  TABLE_GROUP_ROW_INNER,
  TABLE_HEADER_CELL_SORTABLE,
  TABLE_PINNED_LEFT,
  TABLE_PINNED_LEFT_NAME,
  TABLE_PINNED_RIGHT,
  TABLE_PINNED_HEADER_LEFT,
  TABLE_PINNED_HEADER_LEFT_NAME,
  TABLE_ROW_ACTION_HOVER,
  TABLE_EDITABLE_CELL,
  ROW_HEIGHT,
  GROUP_ROW_HEIGHT,
  computeAutoFitColumnWidth,
  dynamicCellStyle,
  pinnedStyle,
  resolveColumnRuntimeSize,
  virtualRowStyle,
  TABLE_HEADER_CELL_ACTIONS,
  ACTIONS_COL_SIZE,
} from '@/lib/tableStyles';
import {
  TableCellCopyAction,
  TableColumnHeader,
  TableMonogram,
  TableSummaryFooter,
  type TableSummaryColumnSpec,
} from '@/components/ui/data-table-primitives';
import type { CRMDeal, CRMPipeline, CRMPipelineStage } from '@/lib/crmTypes';
import type { AssignableMember } from '@/lib/types';

type GroupByOption = 'none' | 'stage' | 'owner' | 'stage_type';

const GROUP_BY_OPTIONS: { value: GroupByOption; label: string }[] = [
  { value: 'none', label: 'None' },
  { value: 'stage', label: 'Stage' },
  { value: 'owner', label: 'Owner' },
  { value: 'stage_type', label: 'Stage Type' },
];

const GROUP_COLUMN_MAP: Record<GroupByOption, string | null> = {
  none: null,
  stage: 'stageName',
  owner: 'ownerName',
  stage_type: 'stageTypeName',
};

const DEAL_COLUMN_ICONS: Record<string, ReactNode> = {
  displayId: <HashtagIcon />,
  name: <DollarCircleIcon />,
  stageName: <Tag01Icon />,
  amount: <DollarCircleIcon />,
  ownerName: <UserIcon />,
  probability: <ChartIncreaseIcon />,
  closeDate: <Calendar03Icon />,
  createdAt: <Calendar01Icon />,
};

const HIDDEN_GROUP_COLUMNS = ['stageTypeName'];
const EDITABLE_DEAL_COLUMNS = new Set(['stageName', 'amount', 'ownerName', 'probability', 'closeDate']);

const columnHelper = createColumnHelper<CRMDeal>();

interface DealsTableProps {
  deals: CRMDeal[];
  pipeline?: CRMPipeline;
  workspaceId: string;
  assignableMembers: AssignableMember[];
  ownerNameMap: Map<string, string>;
  isLoading: boolean;
  onDealClick: (id: string) => void;
  onCreateClick?: () => void;
  onDealUpdated?: (deal: CRMDeal) => void;
  onDealDeleted?: (dealId: string) => void;
}

export function DealsTable({
  deals,
  pipeline,
  workspaceId,
  assignableMembers,
  ownerNameMap,
  isLoading,
  onDealClick,
  onCreateClick,
  onDealUpdated,
  onDealDeleted,
}: DealsTableProps) {
  const displayProps = useDealDisplayStore((s) => s.properties);
  const [groupBy, setGroupBy] = useState<GroupByOption>('none');
  const [expanded, setExpanded] = useState<ExpandedState>(true);
  const [rowSelection, setRowSelection] = useState<RowSelectionState>({});
  const [sorting, setSorting] = useState<SortingState>([]);
  const [columnSizing, setColumnSizing] = useState<ColumnSizingState>(() => {
    try {
      const raw = localStorage.getItem(`teampulse:table-sizing:${workspaceId}:crm-deals`);
      return raw ? JSON.parse(raw) : {};
    } catch {
      return {};
    }
  });
  useEffect(() => {
    const t = setTimeout(() => {
      try {
        localStorage.setItem(`teampulse:table-sizing:${workspaceId}:crm-deals`, JSON.stringify(columnSizing));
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

  const columnSizingVersion = useMemo(() => JSON.stringify(columnSizing), [columnSizing]);
  const parentRef = useRef<HTMLDivElement>(null);
  const tableSurfaceRef = useTableSurface(parentRef);

  const stages = useMemo(() => {
    if (!pipeline?.stages) return [];
    return [...pipeline.stages].sort((a, b) => a.position - b.position);
  }, [pipeline]);

  const stageMap = useMemo(() => {
    const map = new Map<string, CRMPipelineStage>();
    for (const s of stages) map.set(s.id, s);
    return map;
  }, [stages]);

  const { localDeals, updateDealField, isPending } = useDealEdits(workspaceId, pipeline?.id, deals, stages, onDealUpdated);

  const nameColumnSize = useMemo(
    () =>
      computeAutoFitColumnWidth(
        localDeals.map((d) => d.name),
        { minWidth: 190, maxWidth: 400, extraPx: 62 },
      ),
    [localDeals],
  );
  const effectiveColumnSizingVersion = useMemo(
    () => `${nameColumnSize}:${columnSizingVersion}`,
    [nameColumnSize, columnSizingVersion],
  );

  const handleDelete = useCallback(async (dealId: string) => {
    const { error } = await crmDealService.remove(workspaceId, dealId);
    if (!error) {
      onDealDeleted?.(dealId);
    }
  }, [workspaceId, onDealDeleted]);

  const tableColumns = useMemo(
    () => [
      columnHelper.accessor('display_id', {
        id: 'displayId',
        header: 'ID',
        size: 92,
        enableHiding: false,
        cell: (info) => {
          const val = info.getValue();
          return (
            <>
              <span className="truncate font-mono text-xs text-muted-foreground">{val}</span>
              <TableCellCopyAction value={val} label="Copy deal ID" />
            </>
          );
        },
      }),
      columnHelper.accessor('name', {
        id: 'name',
        header: 'Deal',
        size: nameColumnSize,
        minSize: 160,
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
                  onDealClick(info.row.original.id);
                }}
              >
                <TableMonogram name={name} shape="square" />
                <span className="min-w-0 truncate">{name}</span>
              </button>
              <TableCellCopyAction value={name} label="Copy deal name" />
            </>
          );
        },
      }),
      columnHelper.accessor(
        (row) => stageMap.get(row.stage_id)?.name ?? 'Unknown',
        {
          id: 'stageName',
          header: 'Stage',
          size: 170,
          cell: (info) => (
            <InlineStageCell
              deal={info.row.original}
              stages={stages}
              onUpdate={updateDealField}
            />
          ),
        }
      ),
      columnHelper.accessor('amount', {
        id: 'amount',
        header: 'Amount',
        size: 145,
        enableGrouping: false,
        cell: (info) => (
          <InlineAmountCell
            deal={info.row.original}
            onUpdate={updateDealField}
          />
        ),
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
              deal={info.row.original}
              assignableMembers={assignableMembers}
              ownerNameMap={ownerNameMap}
              onUpdate={updateDealField}
            />
          ),
        }
      ),
      columnHelper.accessor('probability', {
        id: 'probability',
        header: 'Prob.',
        size: 115,
        enableGrouping: false,
        cell: (info) => (
          <InlineProbabilityCell
            deal={info.row.original}
            onUpdate={updateDealField}
          />
        ),
      }),
      columnHelper.accessor('close_date', {
        id: 'closeDate',
        header: 'Close date',
        size: 150,
        enableGrouping: false,
        cell: (info) => (
          <InlineCloseDateCell
            deal={info.row.original}
            onUpdate={updateDealField}
          />
        ),
      }),
      columnHelper.accessor('created_at', {
        id: 'createdAt',
        header: 'Created',
        size: 185,
        enableGrouping: false,
        cell: (info) => {
          const val = info.getValue();
          if (!val) return null;
          return (
            <span className="truncate text-table tabular-nums text-muted-foreground whitespace-nowrap">
              {format(parseISO(val), 'MMM d, yyyy, h:mm a')}
            </span>
          );
        },
      }),
      columnHelper.accessor(
        (row) => {
          const stage = stageMap.get(row.stage_id);
          return stage ? STAGE_TYPE_CONFIG[stage.stage_type].label : 'Unknown';
        },
        {
          id: 'stageTypeName',
          header: 'Stage Type',
          size: 0,
          enableHiding: true,
          cell: () => null,
        }
      ),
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
            deal={info.row.original}
            onOpen={onDealClick}
            onDelete={handleDelete}
          />
        ),
      }),
    ],
    [nameColumnSize, stageMap, stages, ownerNameMap, assignableMembers, onDealClick, updateDealField, handleDelete],
  );

  const columnVisibility = useMemo(() => {
    const vis: Record<string, boolean> = {};
    for (const c of HIDDEN_GROUP_COLUMNS) vis[c] = false;
    if (!displayProps.amount) vis['amount'] = false;
    if (!displayProps.probability) vis['probability'] = false;
    if (!displayProps.close_date) vis['closeDate'] = false;
    if (!displayProps.owner) vis['ownerName'] = false;
    if (!displayProps.created_at) vis['createdAt'] = false;
    return vis;
  }, [displayProps]);
  const columnVisibilityVersion = useMemo(
    () => JSON.stringify(columnVisibility),
    [columnVisibility],
  );

  const grouping: GroupingState = useMemo(() => {
    const colId = GROUP_COLUMN_MAP[groupBy];
    return colId ? [colId] : [];
  }, [groupBy]);

  const table = useReactTable({
    data: localDeals,
    columns: tableColumns,
    state: {
      grouping,
      expanded,
      columnVisibility,
      rowSelection,
      sorting,
      columnSizing,
    },
    onExpandedChange: setExpanded,
    onRowSelectionChange: setRowSelection,
    onSortingChange: setSorting,
    onColumnSizingChange: setColumnSizing,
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

  const displayIdWidth = columnSizing['displayId'] ?? table.getColumn('displayId')?.getSize() ?? 92;

  const summaryColumns = useMemo<TableSummaryColumnSpec<CRMDeal>[]>(() => {
    const visibleHeaders = table.getHeaderGroups()[0]?.headers ?? [];
    return visibleHeaders
      .filter((h) => !h.column.getIsGrouped())
      .map((header) => {
        const colId = header.column.id;
        const { defSize, runtimeSize, isResized } = resolveColumnRuntimeSize(header.column, columnSizing);
        const valueType =
          colId === 'amount'
            ? 'currency'
            : colId === 'probability'
              ? 'percent'
              : 'text';
        const getValue = (d: CRMDeal): unknown => {
          switch (colId) {
            case 'displayId': return d.display_id;
            case 'name': return d.name;
            case 'stageName': return stageMap.get(d.stage_id)?.name;
            case 'amount': return d.amount;
            case 'ownerName': return d.owner_member_id;
            case 'probability': return d.probability;
            case 'closeDate': return d.close_date;
            case 'createdAt': return d.created_at;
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
            colId === 'displayId' ? 0 : colId === 'name' ? displayIdWidth : undefined,
          isPinnedLeftEdge: colId === 'name',
          isPinnedRight: colId === 'actions',
          isActions: colId === 'actions',
          valueType,
          getValue,
        };
      });
  }, [table, columnSizing, columnVisibilityVersion, displayIdWidth, stageMap]);

  if (isLoading) {
    return (
      <div className="flex flex-1 items-center justify-center text-sm text-muted-foreground">
        <Loading01Icon className="mr-2 h-4 w-4 animate-spin" />
        Loading deals...
      </div>
    );
  }

  if (deals.length === 0) {
    return (
      <div className="flex flex-col items-center justify-center py-16 text-center">
        <div className="flex h-16 w-16 items-center justify-center rounded-full bg-muted">
          <DollarCircleIcon className="h-8 w-8 text-muted-foreground/50" />
        </div>
        <h3 className="mt-4 text-base font-medium">No deals yet</h3>
        <p className="mt-1 max-w-sm text-sm text-muted-foreground">
          Create your first deal to start tracking revenue
        </p>
        {onCreateClick && (
          <Button size="sm" className="mt-4" onClick={onCreateClick}>
            <PlusSignIcon className="mr-1 h-4 w-4" />
            Create Deal
          </Button>
        )}
      </div>
    );
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2">
      {/* Group By control */}
      <div className="flex items-center gap-2 px-3">
        <Select value={groupBy} onValueChange={(v) => setGroupBy(v as GroupByOption)}>
          <SelectTrigger className="h-7 w-auto min-w-[130px] max-w-[170px] gap-1 border-0 bg-transparent px-1.5 text-xs shadow-none hover:bg-accent focus-visible:border-transparent focus-visible:ring-0">
            <span className="shrink-0 text-muted-foreground">Group by:</span>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {GROUP_BY_OPTIONS.map((opt) => (
              <SelectItem key={opt.value} value={opt.value}>
                {opt.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <span className="text-xs tabular-nums text-muted-foreground">
          {localDeals.length} {localDeals.length === 1 ? 'deal' : 'deals'}
        </span>
      </div>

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
                    colId === 'displayId'
                      ? TABLE_PINNED_HEADER_LEFT
                      : colId === 'name'
                        ? TABLE_PINNED_HEADER_LEFT_NAME
                        : '';
                  const pinnedSt =
                    colId === 'displayId'
                      ? pinnedStyle('left', 0)
                      : colId === 'name'
                        ? pinnedStyle('left', displayIdWidth)
                        : colId === 'actions'
                          ? pinnedStyle('right', 0)
                          : {};
                  if (colId === 'actions') {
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
                    <div
                      key={header.id}
                      className={`${TABLE_HEADER_CELL} ${canSort ? TABLE_HEADER_CELL_SORTABLE : ''} ${pinnedClass}`}
                      style={{ ...dynamicCellStyle(defSize, runtimeSize, isResized, 200), ...pinnedSt }}
                    >
                      <TableColumnHeader
                        header={header}
                        icon={DEAL_COLUMN_ICONS[colId]}
                        canHide={false}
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
            {virtualizer.getVirtualItems().map((virtualRow) => {
              const row = rows[virtualRow.index] as Row<CRMDeal>;
              const isGrouped = row.getIsGrouped();

              return (
                <div
                  key={row.id}
                  data-index={virtualRow.index}
                  style={{ ...virtualRowStyle(virtualRow.start), contain: 'paint', willChange: 'transform' }}
                >
                  {isGrouped ? (
                    <MemoGroupHeaderRow row={row} stageMap={stageMap} groupBy={groupBy} />
                  ) : (
                    <MemoDataRow
                      pending={isPending(row.original.id)}
                      key={`${row.id}:${columnVisibilityVersion}`}
                      row={row}
                      displayIdWidth={displayIdWidth}
                      columnSizing={columnSizing}
                      columnSizingVersion={effectiveColumnSizingVersion}
                      columnVisibilityVersion={columnVisibilityVersion}
                    />
                  )}
                </div>
              );
            })}
          </div>

          {/* Sticky summary footer */}
          <TableSummaryFooter
            columns={summaryColumns}
            rows={localDeals}
            defaultAggregations={{ name: 'filled', amount: 'sum' }}
            storageKey={`${workspaceId}:crm-deals`}
          />
        </div>
      </div>
    </div>
  );
}

// ── Group Header Row ──────────────────────────────────────────────

const MemoGroupHeaderRow = memo(function GroupHeaderRow({
  row,
  stageMap,
  groupBy,
}: {
  row: Row<CRMDeal>;
  stageMap: Map<string, CRMPipelineStage>;
  groupBy: GroupByOption;
}) {
  const subRows = row.subRows;
  const dealCount = subRows.length;
  const totalAmount = comparableDealTotal(subRows.map((r) => r.original));
  const groupValue = row.groupingValue as string;

  let icon = null;
  if (groupBy === 'stage') {
    const stage = stageMap.get(row.original?.stage_id ?? '');
    if (stage) icon = <DealStageContent stage={stage} />;
  } else if (groupBy === 'stage_type') {
    const stageType = Object.entries(STAGE_TYPE_CONFIG).find(([, v]) => v.label === groupValue);
    if (stageType) icon = <StageTypeIcon stageType={stageType[0] as 'open' | 'won' | 'lost'} className="h-4 w-4" />;
  }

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
        {icon}
        {groupBy !== 'stage' && <span>{groupValue}</span>}
        <span className="ml-2 text-xs font-normal tabular-nums text-muted-foreground">
          {dealCount} {dealCount === 1 ? 'deal' : 'deals'}
          {totalAmount && ` \u00B7 ${totalAmount}`}
        </span>
      </span>
    </div>
  );
});

// ── Data Row ──────────────────────────────────────────────────────

interface DealDataRowProps {
  pending: boolean;
  row: Row<CRMDeal>;
  displayIdWidth: number;
  columnSizing: Record<string, number>;
  columnSizingVersion: string;
  columnVisibilityVersion: string;
}

function areDealDataRowPropsEqual(prev: DealDataRowProps, next: DealDataRowProps): boolean {
  return (
    prev.pending === next.pending &&
    prev.row.id === next.row.id &&
    prev.row.original === next.row.original &&
    prev.displayIdWidth === next.displayIdWidth &&
    prev.columnSizingVersion === next.columnSizingVersion &&
    prev.columnVisibilityVersion === next.columnVisibilityVersion
  );
}

const MemoDataRow = memo(function DataRow({
  pending,
  row,
  displayIdWidth,
  columnSizing,
  columnSizingVersion,
  columnVisibilityVersion,
}: DealDataRowProps) {
  void columnSizingVersion;
  void columnVisibilityVersion;
  return (
    <div className={TABLE_ROW} data-column-sizing={columnSizingVersion} data-deal-id={row.original.id} inert={pending} aria-busy={pending}>
      {row.getVisibleCells().map((cell) => {
        if (cell.column.getIsGrouped()) return null;
        const { defSize, runtimeSize, isResized } = resolveColumnRuntimeSize(cell.column, columnSizing);
        const colId = cell.column.id;
        const pinnedClass =
          colId === 'displayId'
            ? TABLE_PINNED_LEFT
            : colId === 'name'
              ? TABLE_PINNED_LEFT_NAME
              : colId === 'actions'
                ? TABLE_PINNED_RIGHT
                : '';
        const pinnedSt =
          colId === 'displayId'
            ? pinnedStyle('left', 0)
            : colId === 'name'
              ? pinnedStyle('left', displayIdWidth)
              : colId === 'actions'
                ? pinnedStyle('right', 0)
                : {};
        const isEditableCol = EDITABLE_DEAL_COLUMNS.has(colId);
        return (
          <div
            key={cell.id}
            className={`${TABLE_CELL} ${colId === 'actions' ? 'justify-center px-0' : ''} ${isEditableCol ? 'px-0' : ''} ${pinnedClass}`}
            style={{ ...dynamicCellStyle(defSize, runtimeSize, isResized, 200), ...pinnedSt }}
          >
            {flexRender(cell.column.columnDef.cell, cell.getContext())}
          </div>
        );
      })}
    </div>
  );
}, areDealDataRowPropsEqual);

// ── Inline Editing Cells ──────────────────────────────────────────

function InlineStageCell({
  deal,
  stages,
  onUpdate,
}: {
  deal: CRMDeal;
  stages: CRMPipelineStage[];
  onUpdate: (id: string, patch: Partial<CRMDeal>) => void;
}) {
  return (
    <div className={`${TABLE_EDITABLE_CELL} px-2`}>
      <DealStageSelect value={deal.stage_id} stages={stages} onChange={(value) => onUpdate(deal.id, { stage_id: value })} />
    </div>
  );
}

function InlineAmountCell({
  deal,
  onUpdate,
}: {
  deal: CRMDeal;
  onUpdate: (id: string, patch: Partial<CRMDeal>) => void;
}) {
  const [editing, setEditing] = useState(false);
  const [value, setValue] = useState(String(deal.amount ?? ''));
  const inputRef = useRef<HTMLInputElement>(null);

  if (!editing) {
    return (
      <button
        type="button"
        className={`${TABLE_EDITABLE_CELL} px-2.5 text-left text-table tabular-nums text-foreground/90`}
        onClick={(e) => { e.stopPropagation(); setValue(String(deal.amount ?? '')); setEditing(true); }}
      >
        {deal.amount != null ? (
          <span className="truncate">
            {`${deal.currency} ${new Intl.NumberFormat().format(deal.amount)}${revenueSuffix(deal.revenue_type)}`}
          </span>
        ) : (
          <span className="text-xs text-muted-foreground opacity-0 transition-opacity group-hover/tablecell:opacity-100">
            Add amount
          </span>
        )}
      </button>
    );
  }

  const commit = () => {
    setEditing(false);
    const num = parseFloat(value);
    if (!isNaN(num) && num !== deal.amount) {
      onUpdate(deal.id, { amount: num });
    }
  };

  return (
    <div className="flex size-full items-center px-1.5">
      <input
        ref={inputRef}
        autoFocus
        onFocus={(event) => event.currentTarget.select()}
        className="h-7 w-full rounded border border-[var(--brand-500)]/60 bg-background px-2 text-left text-table tabular-nums outline-none"
        value={value}
        onChange={(e) => setValue(e.target.value)}
        onBlur={commit}
        onKeyDown={(e) => {
          if (e.key === 'Enter') commit();
          if (e.key === 'Escape') setEditing(false);
          e.stopPropagation();
        }}
        onClick={(e) => e.stopPropagation()}
      />
    </div>
  );
}

function InlineOwnerCell({
  deal,
  assignableMembers,
  ownerNameMap,
  onUpdate,
}: {
  deal: CRMDeal;
  assignableMembers: AssignableMember[];
  ownerNameMap: Map<string, string>;
  onUpdate: (id: string, patch: Partial<CRMDeal>) => void;
}) {
  const ownerName = deal.owner_member_id ? ownerNameMap.get(deal.owner_member_id) ?? 'Unknown' : null;

  return (
    <MemberPickerPopover
      value={deal.owner_member_id || '__none__'}
      members={assignableMembers}
      noneLabel="Unassigned"
      onChange={(value) => {
        onUpdate(deal.id, { owner_member_id: value === '__none__' ? '' : value });
      }}
      triggerClassName={`${TABLE_EDITABLE_CELL} gap-2 truncate px-2.5 text-table`}
      contentClassName="w-[220px]"
      renderTrigger={() => {
        const selectedMember = findAssignableMember(assignableMembers, deal.owner_member_id);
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

function InlineProbabilityCell({
  deal,
  onUpdate,
}: {
  deal: CRMDeal;
  onUpdate: (id: string, patch: Partial<CRMDeal>) => void;
}) {
  const [editing, setEditing] = useState(false);
  const [value, setValue] = useState(String(deal.probability ?? ''));
  const inputRef = useRef<HTMLInputElement>(null);

  if (!editing) {
    return (
      <button
        type="button"
        className={`${TABLE_EDITABLE_CELL} gap-1.5 px-2.5 text-table tabular-nums text-foreground/85`}
        onClick={(e) => { e.stopPropagation(); setValue(String(deal.probability ?? '')); setEditing(true); }}
      >
        {deal.probability != null ? (
          <>
            <div className="h-1 w-8 shrink-0 overflow-hidden rounded-full bg-muted">
              <div className="h-full rounded-full bg-[var(--brand-500)]/75" style={{ width: `${deal.probability}%` }} />
            </div>
            <span>{deal.probability}%</span>
          </>
        ) : (
          <span className="text-xs text-muted-foreground opacity-0 transition-opacity group-hover/tablecell:opacity-100">
            Set %
          </span>
        )}
      </button>
    );
  }

  const commit = () => {
    setEditing(false);
    const num = parseInt(value, 10);
    if (!isNaN(num) && num >= 0 && num <= 100 && num !== deal.probability) {
      onUpdate(deal.id, { probability: num });
    }
  };

  return (
    <div className="flex size-full items-center px-1.5">
      <input
        ref={inputRef}
        autoFocus
        onFocus={(event) => event.currentTarget.select()}
        className="h-7 w-full rounded border border-[var(--brand-500)]/60 bg-background px-2 text-left text-table tabular-nums outline-none"
        value={value}
        onChange={(e) => setValue(e.target.value)}
        onBlur={commit}
        onKeyDown={(e) => {
          if (e.key === 'Enter') commit();
          if (e.key === 'Escape') setEditing(false);
          e.stopPropagation();
        }}
        onClick={(e) => e.stopPropagation()}
      />
    </div>
  );
}

function InlineCloseDateCell({
  deal,
  onUpdate,
}: {
  deal: CRMDeal;
  onUpdate: (id: string, patch: Partial<CRMDeal>) => void;
}) {
  const [open, setOpen] = useState(false);
  const dateValue = deal.close_date ? parseISO(deal.close_date) : undefined;

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button
          type="button"
          className={`${TABLE_EDITABLE_CELL} gap-1.5 px-2.5 text-table tabular-nums text-muted-foreground`}
          onClick={(e) => { e.stopPropagation(); setOpen(true); }}
        >
          {dateValue ? (
            <span className="truncate text-foreground/85">{format(dateValue, 'MMM d, yyyy')}</span>
          ) : (
            <span className="flex items-center gap-1 text-xs text-muted-foreground opacity-0 transition-opacity group-hover/tablecell:opacity-100">
              <Calendar03Icon className="size-3 shrink-0" />
              Set date
            </span>
          )}
        </button>
      </PopoverTrigger>
      {open && (
        <PopoverContent
          className="w-auto p-0"
          align="start"
          onClick={(e) => e.stopPropagation()}
        >
          <Calendar
            mode="single"
            selected={dateValue}
            onSelect={(date) => {
              if (date) {
                const iso = format(date, 'yyyy-MM-dd');
                onUpdate(deal.id, { close_date: iso });
              }
              setOpen(false);
            }}
          />
        </PopoverContent>
      )}
    </Popover>
  );
}

function InlineActionsCell({
  deal,
  onOpen,
  onDelete,
}: {
  deal: CRMDeal;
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
        <DropdownMenuItem onClick={() => onOpen(deal.id)}>
          <LinkSquare01Icon className="mr-2 h-3.5 w-3.5" />
          Open
        </DropdownMenuItem>
        <DropdownMenuItem
          className="text-destructive focus:text-destructive"
          onClick={() => onDelete(deal.id)}
        >
          <Delete01Icon className="mr-2 h-3.5 w-3.5" />
          Delete
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
