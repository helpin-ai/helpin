import { defaultStageColor } from '@/lib/crmStageColors';
import { useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import {
  closestCenter,
  DndContext,
  KeyboardSensor,
  PointerSensor,
  useSensor,
  useSensors,
  type Modifier,
} from "@dnd-kit/core";
import {
  arrayMove,
  SortableContext,
  sortableKeyboardCoordinates,
  useSortable,
  verticalListSortingStrategy,
} from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import {
  QuietTextAction,
  QuietUnderlineInput,
  QuietUnderlineTextarea,
} from "@/components/design-system/quiet";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/design-system/quiet-dropdown-select";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import { StageTypeIcon } from "@/lib/crmConstants";
import { DragDropVerticalIcon, PlusSignIcon } from "@/lib/icons";
import { PipelineActions } from "./PipelineActions";
import { cn } from "@/lib/utils";
import type { CRMPipelineStage, PipelineStageType } from "@/lib/crmTypes";
import {
  deletionBlock,
  STAGE_LABELS,
  STAGE_TYPES,
  sortStages,
} from "./pipelineSettingsUtils";

const restrictToVerticalAxis: Modifier = ({ transform }) => ({
  ...transform,
  x: 0,
});

const PROBABILITY_HELP =
  "Win probability estimates the chance of closing a deal. A deal’s own probability takes priority.";
const POSITION_HELP =
  "Drag a handle or choose a position to reorder stages within their outcome. Won and lost outcomes stay at the end.";

// Share extra width across the data columns while keeping the menu compact.
const stageColumns =
  "@min-[40rem]:grid-cols-[minmax(4.5rem,1.1fr)_minmax(10.5rem,3.2fr)_minmax(5.5rem,1.85fr)_minmax(7.5rem,2fr)_minmax(3rem,1.25fr)_2rem] @min-[40rem]:gap-x-[clamp(0.75rem,1.6cqi,1.25rem)]";

type Props = {
  stages: CRMPipelineStage[];
  editable: boolean;
  pending: boolean;
  editVersions: Record<string, number>;
  onReorder: (stages: CRMPipelineStage[]) => Promise<void>;
  onUpdate: (
    stage: CRMPipelineStage,
    changes: Partial<Pick<CRMPipelineStage, "name" | "probability">>,
  ) => Promise<boolean>;
  onEdit: (stage: CRMPipelineStage) => void;
  onDelete: (stage: CRMPipelineStage) => void;
  onAdd: (type: PipelineStageType) => void;
};

export function PipelineStageTable(props: Props) {
  const [optimisticOrder, setOptimisticOrder] = useState<
    CRMPipelineStage[] | null
  >(null);
  const stages = optimisticOrder ?? sortStages(props.stages);
  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 6 } }),
    useSensor(KeyboardSensor, {
      coordinateGetter: sortableKeyboardCoordinates,
    }),
  );
  const move = async (stageId: string, targetId: string) => {
    if (props.pending || optimisticOrder || stageId === targetId) return;
    const from = stages.findIndex((stage) => stage.id === stageId);
    const to = stages.findIndex((stage) => stage.id === targetId);
    if (from < 0 || to < 0 || stages[from].stage_type !== stages[to].stage_type)
      return;
    const next = arrayMove(stages, from, to).map((stage, position) => ({
      ...stage,
      position,
    }));
    setOptimisticOrder(next);
    try {
      await props.onReorder(next);
    } finally {
      setOptimisticOrder(null);
    }
  };
  const disabled = props.pending || !!optimisticOrder;

  return (
    <div className="@container">
      <div className={cn(
        "hidden items-center gap-3 border-b border-quiet-divider-strong bg-muted/30 px-4 py-2 text-xs font-medium text-quiet-text-secondary @min-[40rem]:grid",
        stageColumns,
      )}>
        <StageHelp label="Position" description={POSITION_HELP} />
        <span>Stage</span>
        <span>Outcome</span>
        <StageHelp label="Win probability" description={PROBABILITY_HELP} />
        <span className="text-center">Deals</span>
        <span className="sr-only">Actions</span>
      </div>
      {STAGE_TYPES.map((type) => {
        const group = stages.filter((stage) => stage.stage_type === type);
        const offset = stages.findIndex((stage) => stage.stage_type === type);
        return (
          <section key={type} aria-label={`${STAGE_LABELS[type]} stages`}>
            <DndContext
              sensors={sensors}
              collisionDetection={closestCenter}
              modifiers={[restrictToVerticalAxis]}
              accessibility={{
                announcements: {
                  onDragStart: ({ active }) =>
                    `Picked up ${group.find((stage) => stage.id === active.id)?.name}.`,
                  onDragOver: ({ active, over }) =>
                    over
                      ? `${group.find((stage) => stage.id === active.id)?.name} is over position ${group.findIndex((stage) => stage.id === over.id) + 1} of ${group.length}.`
                      : undefined,
                  onDragEnd: ({ active, over }) =>
                    over
                      ? `${group.find((stage) => stage.id === active.id)?.name} dropped at position ${group.findIndex((stage) => stage.id === over.id) + 1} of ${group.length}.`
                      : "Reordering cancelled.",
                  onDragCancel: () => "Reordering cancelled.",
                },
              }}
              onDragEnd={({ active, over }) => {
                if (over) void move(String(active.id), String(over.id));
              }}
            >
              <SortableContext
                items={group.map((stage) => stage.id)}
                strategy={verticalListSortingStrategy}
              >
                {group.map((stage, index) => (
                  <StageRow
                    key={`${stage.id}-${props.editVersions[stage.id] ?? 0}`}
                    stage={stage}
                    group={group}
                    index={index}
                    offset={offset}
                    disabled={disabled}
                    editable={props.editable}
                    blockReason={deletionBlock(stages, stage)}
                    onMove={(targetId) => void move(stage.id, targetId)}
                    onEdit={() => props.onEdit(stage)}
                    onUpdate={(changes) => props.onUpdate(stage, changes)}
                    onDelete={() => props.onDelete(stage)}
                  />
                ))}
              </SortableContext>
            </DndContext>
            {group.length === 0 && (
              <p className="border-b px-4 py-4 text-sm text-quiet-text-tertiary">
                No {STAGE_LABELS[type].toLowerCase()} stages yet.
              </p>
            )}
          </section>
        );
      })}
      {props.editable && (
        <div className="px-4 py-2">
          <QuietTextAction className="h-8" disabled={disabled} onClick={() => props.onAdd("open")}>
            <PlusSignIcon className="size-4" />
            Add stage
          </QuietTextAction>
        </div>
      )}
    </div>
  );
}

function StageRow({
  stage,
  group,
  index,
  offset,
  editable,
  disabled,
  blockReason,
  onMove,
  onEdit,
  onUpdate,
  onDelete,
}: {
  stage: CRMPipelineStage;
  group: CRMPipelineStage[];
  index: number;
  offset: number;
  editable: boolean;
  disabled: boolean;
  blockReason: string | null;
  onMove: (id: string) => void;
  onEdit: () => void;
  onUpdate: (
    changes: Partial<Pick<CRMPipelineStage, "name" | "probability">>,
  ) => Promise<boolean>;
  onDelete: () => void;
}) {
  const movable = editable && group.length > 1;
  const {
    attributes,
    listeners,
    setNodeRef,
    transform,
    transition,
    isDragging,
  } = useSortable({
    id: stage.id,
    disabled: !movable || disabled,
  });
  return (
    <div
      ref={setNodeRef}
      style={{ transform: CSS.Transform.toString(transform), transition }}
      className={cn(
        "relative grid grid-cols-[64px_minmax(0,1fr)_32px] items-center gap-x-2 gap-y-1 border-b border-quiet-divider-light bg-quiet-surface px-3 py-2.5 hover:bg-quiet-row-hover @min-[40rem]:px-4",
        stageColumns,
        !editable && "grid-cols-[24px_minmax(0,1fr)]",
        isDragging && "z-10 bg-quiet-hover outline outline-quiet-field",
      )}
    >
      <div className="flex items-center">
        {movable && (
          <button
            type="button"
            {...attributes}
            {...listeners}
            aria-label={`Drag ${stage.name}`}
            disabled={disabled}
            className="touch-none rounded p-1 text-quiet-text-tertiary hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-30"
            title="Drag to reorder. With a keyboard, press Space, use arrow keys, then Space to drop."
          >
            <DragDropVerticalIcon className="size-4" />
          </button>
        )}
        {movable ? (
          <Select
            value={stage.id}
            disabled={disabled}
            onValueChange={onMove}
            size="sm"
          >
            <SelectTrigger
              variant="ghost"
              aria-label={`Position of ${stage.name}`}
              className="w-10 px-1 text-xs tabular-nums"
              title="Move directly to a position in this group"
            >
              <SelectValue>{offset + index + 1}</SelectValue>
            </SelectTrigger>
            <SelectContent>
              {group.map((candidate, position) => (
                <SelectItem key={candidate.id} value={candidate.id}>
                  {offset + position + 1} · {candidate.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : (
          <span className={cn("text-xs tabular-nums text-quiet-text-tertiary", editable && "ml-7")}>
            {offset + index + 1}
          </span>
        )}
      </div>
      <div className="flex min-w-0 items-center gap-2 text-sm font-medium wrap-anywhere">
        <span className="size-3.5 shrink-0 rounded-full border border-border/50" style={{backgroundColor: stage.color || defaultStageColor(stage.stage_type, stage.position)}} />
        {editable ? (
          <InlineStageField
            label={`Stage name: ${stage.name}`}
            value={stage.name}
            disabled={disabled}
            onSave={(name) => onUpdate({ name })}
          />
        ) : (
          stage.name
        )}
      </div>
      <div className="col-span-full row-start-2 flex flex-wrap items-center justify-between gap-x-3 text-xs text-quiet-text-secondary @min-[40rem]:contents">
        <StageHelp label={`${STAGE_LABELS[stage.stage_type]} outcomes`} description={POSITION_HELP}>
          <span className="inline-flex items-center gap-1.5">
            <StageTypeIcon stageType={stage.stage_type} className="size-3.5" />
            {STAGE_LABELS[stage.stage_type]}
          </span>
        </StageHelp>
        <div className="flex items-center gap-2">
          <StageHelp
            label={`Win probability for ${stage.name}`}
            description={PROBABILITY_HELP}
          >
            <span
              className="block h-1 w-10 overflow-hidden rounded-full bg-muted"
              aria-hidden="true"
            >
              <span
                className={cn(
                  "block h-full rounded-full bg-quiet-text-secondary",
                  stage.stage_type === "won" && "bg-quiet-positive",
                  stage.stage_type === "lost" && "bg-muted-foreground",
                )}
                style={{ width: `${stage.probability}%` }}
              />
            </span>
          </StageHelp>
          {editable && stage.stage_type === "open" ? (
            <div className="flex min-w-0 items-center text-xs text-quiet-text-secondary">
              <InlineStageField
                label={`Win probability: ${stage.name}`}
                value={String(stage.probability)}
                numeric
                disabled={disabled}
                onSave={(probability) =>
                  onUpdate({ probability: Number(probability) })
                }
              />
              <span>%</span>
            </div>
          ) : (
            <span className="flex items-center text-xs tabular-nums text-quiet-text-secondary">
              <span className="w-8 px-0.5 text-right">{stage.probability}</span>%
            </span>
          )}
        </div>
        <span className="text-right tabular-nums @min-[40rem]:text-center @min-[40rem]:text-sm">
          {stage.deal_count ?? 0}
          <span className="@min-[40rem]:hidden">{stage.deal_count === 1 ? " deal" : " deals"}</span>
        </span>
      </div>
      {editable && (
        <PipelineActions
          kind="stage"
          name={stage.name}
          disabled={disabled}
          deleteBlock={blockReason}
          onEdit={onEdit}
          onDelete={onDelete}
        />
      )}
    </div>
  );
}

function StageHelp({
  label,
  description,
  children,
}: {
  label: string;
  description: string;
  children?: ReactNode;
}) {
  const [open, setOpen] = useState(false);
  return (
    <Tooltip open={open} onOpenChange={setOpen}>
      <TooltipTrigger asChild>
        <button
          type="button"
          aria-label={`About ${label.toLowerCase()}`}
          onClick={() => setOpen(!open)}
          className={cn(
            "w-fit shrink-0 text-left focus-visible:outline-2 focus-visible:outline-ring",
            !children && "border-b border-dotted border-quiet-field",
            children && "flex min-h-6 items-center",
          )}
        >
          {children ?? label}
        </button>
      </TooltipTrigger>
      <TooltipContent>{description}</TooltipContent>
    </Tooltip>
  );
}

function InlineStageField({
  label,
  value,
  numeric,
  disabled,
  onSave,
}: {
  label: string;
  value: string;
  numeric?: boolean;
  disabled: boolean;
  onSave: (value: string) => Promise<boolean>;
}) {
  const [draft, setDraft] = useState<string | null>(null);
  const [invalid, setInvalid] = useState(false);
  const saving = useRef(false);
  const cancelled = useRef(false);
  const commit = async () => {
    if (cancelled.current) {
      cancelled.current = false;
      return;
    }
    if (disabled || saving.current || draft === null) return;
    const next = draft.trim();
    if (
      !next ||
      (numeric &&
        (!Number.isInteger(Number(next)) ||
          Number(next) < 0 ||
          Number(next) > 100))
    ) {
      setInvalid(true);
      return;
    }
    if (next === value) {
      setDraft(null);
      return;
    }
    saving.current = true;
    try {
      if (await onSave(next)) setDraft(null);
    } finally {
      saving.current = false;
    }
  };
  const field = {
    "aria-label": label,
    "aria-invalid": invalid,
    title: invalid
      ? numeric
        ? "Enter a whole number from 0 to 100."
        : "Enter a stage name."
      : undefined,
    value: draft ?? value,
    disabled,
    onBlur: () => void commit(),
    onKeyDown: (event: KeyboardEvent<HTMLInputElement | HTMLTextAreaElement>) => {
      if (event.nativeEvent.isComposing) return;
      if (event.key === "Enter") {
        event.preventDefault();
        event.currentTarget.blur();
      } else if (event.key === "Escape") {
        event.preventDefault();
        cancelled.current = true;
        setDraft(null);
        setInvalid(false);
        event.currentTarget.blur();
      }
    },
  };
  return numeric ? (
    <QuietUnderlineInput
      {...field}
      type="number"
      min={0}
      max={100}
      step={1}
      className="min-w-0 w-8 border-b-transparent py-0.5 text-right text-xs tabular-nums [appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none"
      onChange={(event) => {
        setDraft(event.target.value);
        setInvalid(false);
      }}
    />
  ) : (
    <QuietUnderlineTextarea
      {...field}
      maxLength={200}
      className="min-w-0 border-b-transparent py-0.5 font-medium wrap-anywhere focus-visible:pb-px"
      onChange={(event) => {
        setDraft(event.target.value.replace(/[\r\n]+/g, " "));
        setInvalid(false);
      }}
    />
  );
}
