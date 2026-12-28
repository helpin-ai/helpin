import { useQuietDropdownFocusReturn } from '@/components/design-system/use-quiet-dropdown-focus-return';
import { useState } from 'react';
import { QuietDropdown } from '@/components/design-system/quiet-dropdown';
import type { Epic, Task } from '@/lib/pmTypes';
import { cn } from '@/lib/utils';
import { EpicBadge } from './EpicBadge';
import { EpicColorSwatch } from './EpicColorSwatch';
import { EPIC_PICKER_WIDTH, groupEpicsByLifecycle } from './epicPickerGroups';
import { isEpicSelectableForTaskTeam } from './task-detail/taskPlanningScope';

export function InlineEpicCell({
  task,
  epicMap,
  onUpdate,
  triggerClassName,
  variant = 'default',
}: {
  task: Task;
  epicMap: ReadonlyMap<string, Epic>;
  triggerClassName?: string;
  variant?: 'default' | 'board';
  onUpdate: (taskId: string, patch: Partial<Task>) => Promise<void>;
}) {
  const [open, setOpen] = useState(false);
  const triggerRef = useQuietDropdownFocusReturn(open);
  const linkedEpic = task.epic_id ? epicMap.get(task.epic_id) : undefined;
  const epicName = task.epic_id
    ? (linkedEpic?.name ?? task.epic_name ?? 'Unknown')
    : null;
  const epicColor = linkedEpic?.color;

  const trigger = (
    <button
      ref={triggerRef}
      type="button"
      className={cn(
        'flex min-w-0 max-w-full items-center gap-1.5 rounded-md px-1.5 py-0.5 text-table transition-colors hover:bg-accent cursor-pointer',
        variant === 'board' && '-my-px -ml-[3px] w-fit px-[3px] py-px text-xs whitespace-nowrap text-quiet-text-tertiary hover:bg-quiet-hover hover:text-quiet-text-primary focus-visible:text-quiet-text-primary data-[state=open]:text-quiet-text-primary pointer-coarse:min-h-[22px]',
        triggerClassName,
      )}
      onClick={(event) => {
        event.stopPropagation();
        setOpen(true);
      }}
    >
      {epicName ? (
        <EpicBadge name={epicName} color={epicColor} variant={variant} />
      ) : variant === 'board' ? (
        <>
          <svg aria-hidden="true" className="size-[13px] shrink-0" viewBox="0 0 13 13" fill="none">
            <path
              d="M6.5 1H9.5Q12 1 12 3.5V9.5Q12 12 9.5 12H3.5Q1 12 1 9.5V3.5Q1 1 3.5 1Z"
              pathLength="16"
              stroke="currentColor"
              strokeWidth="1.85"
              strokeLinecap="round"
              strokeDasharray=".01 .99"
            />
          </svg>
          No Epic
        </>
      ) : (
        <span className="text-muted-foreground">No Epic</span>
      )}
    </button>
  );
  if (!open) return trigger;
  return (
    <QuietDropdown
      label="Epic"
      trigger={trigger}
      open={open}
      onOpenChange={setOpen}
      selected={[task.epic_id || '__none__']}
      searchPlaceholder="Search epics..."
      contentClassName={EPIC_PICKER_WIDTH}
      empty="No epics found"
      onSelect={(value) => {
        void onUpdate(task.id, {
          epic_id: value === '__none__' || value === task.epic_id ? '' : value,
        });
      }}
      groups={[
        { id: 'none', options: [{ value: '__none__', label: 'None' }] },
        ...groupEpicsByLifecycle(
          Array.from(epicMap.values()).filter((epic) => isEpicSelectableForTaskTeam(epic.team_id, task.team_id)),
        ).map((group) => ({
          id: group.label,
          label: group.label,
          options: group.epics.map((epic) => ({
            value: epic.id,
            label: epic.name,
            leading: <EpicColorSwatch color={epic.color} />,
          })),
        })),
      ]}
    />
  );
}
