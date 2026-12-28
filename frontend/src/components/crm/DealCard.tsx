import { defaultStageColor } from '@/lib/crmStageColors';
import { revenueSuffix } from './dealCreationDefaults';
import { useMemo } from 'react';
import { useSortable } from '@dnd-kit/sortable';
import { CSS } from '@dnd-kit/utilities';
import { UserAdd01Icon } from '@/lib/icons';
import { BoardCard, BoardCardDate, BoardCardFooter, BoardCardHeading } from '@/components/design-system/board-card';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { cn } from '@/lib/utils';
import { MemberPickerPopover } from '@/components/pm/MemberPickerPopover';
import { UserAvatar } from '@/components/pm/UserAvatar';
import { findAssignableMember } from '@/lib/assignableMembers';
import { useDealDisplayStore } from '@/stores/dealDisplayStore';
import type { CRMDeal } from '@/lib/crmTypes';
import type { AssignableMember } from '@/lib/types';

interface DealCardProps {
  deal: CRMDeal;
  onOpen: (deal: CRMDeal) => void;
  workspaceId: string;
  assignableMembers?: AssignableMember[];
  ownerNameMap?: Map<string, string>;
  onOwnerChange?: (id: string, ownerId: string) => void;
  isOverlay?: boolean;
  pending?: boolean;
}

export function DealCard({
  deal,
  onOpen,
  workspaceId,
  assignableMembers,
  ownerNameMap,
  onOwnerChange,
  isOverlay = false,
  pending = false,
}: DealCardProps) {
  const {
    attributes,
    listeners,
    setNodeRef,
    transform,
    transition,
    isDragging,
  } = useSortable({
    // The overlay must not replace the source card in dnd-kit's node registry.
    id: isOverlay ? `deal-overlay:${deal.id}` : deal.id,
    disabled: pending || isOverlay,
  });

  const style = {
    transform: CSS.Transform.toString(transform),
    transition,
  };

  const displayProps = useDealDisplayStore((s) => s.properties);

  const currentOwnerName = useMemo(() => {
    const ownerKey = deal.owner_member_id;
    if (!ownerKey) return null;
    return ownerNameMap?.get(ownerKey) ?? null;
  }, [deal.owner_member_id, ownerNameMap]);

  return (
    <BoardCard
      dragActive={isOverlay || isDragging}
      ref={setNodeRef}
      data-deal-id={deal.id}
      aria-label={deal.name}
      aria-busy={pending}
      inert={pending || isOverlay}
      style={style}
      {...attributes}
      {...listeners}
      role="button"
      tabIndex={0}
      onClick={() => onOpen(deal)}
      onKeyDown={(event) => {
        if (event.key === 'Enter' && !isDragging) {
          event.preventDefault();
          onOpen(deal);
        } else { listeners?.onKeyDown?.(event); }
      }}
      className={cn(
        'group cursor-pointer',
        isDragging && 'opacity-30',
        isOverlay && 'rotate-2 shadow-lg',
      )}
    >
      <BoardCardHeading
        title={deal.name}
        identifier={deal.display_id}
        icon={deal.stage && (
          <span
            title={deal.stage.name}
            className="mx-0.5 size-2.5 shrink-0 rounded-full"
            style={{ backgroundColor: deal.stage.color || defaultStageColor(deal.stage.stage_type, deal.stage.position) }}
          />
        )}
      />

      <div className="flex flex-wrap items-center justify-between gap-x-2 gap-y-1 empty:hidden">
        {displayProps.amount && deal.amount != null && (
          <span className="min-w-0 wrap-anywhere text-sm font-[610] tracking-[-0.012em] text-quiet-positive tabular-nums">
            {deal.currency} {new Intl.NumberFormat().format(deal.amount)}{revenueSuffix(deal.revenue_type)}
          </span>
        )}
        {displayProps.probability && deal.probability != null && (
          <div
            className="flex h-[22px] items-center gap-[7px] text-xs font-medium text-quiet-text-secondary tabular-nums"
            title="Win probability"
          >
            <div className="h-1 w-[58px] overflow-hidden rounded-full bg-quiet-icon-well" aria-hidden="true">
              <div className="h-full rounded-full bg-quiet-positive" style={{ width: `${deal.probability}%` }} />
            </div>
            <span><span className="sr-only">Win probability </span>{deal.probability}%</span>
          </div>
        )}
      </div>

      <BoardCardFooter>
        {displayProps.close_date && deal.close_date && (
          <BoardCardDate kind="close" value={deal.close_date} active={deal.stage?.stage_type === 'open'} />
        )}

        {/* Owner avatar / assign button */}
        {displayProps.owner && (assignableMembers && workspaceId && onOwnerChange ? (
          <MemberPickerPopover
            value={deal.owner_member_id || '__none__'}
            members={assignableMembers}
            noneLabel="Unassigned"
            triggerLabel="Owner"
            onChange={(value) => {
              onOwnerChange(deal.id, value === '__none__' ? '' : value);
            }}
            align="end"
            triggerClassName="ml-auto shrink-0 rounded-full p-0 transition-opacity hover:bg-transparent hover:opacity-80"
            contentClassName="w-[220px]"
            renderTrigger={() => {
              const selectedMember = findAssignableMember(assignableMembers, deal.owner_member_id);
              return selectedMember ? (
                <UserAvatar
                  name={selectedMember.display_name || selectedMember.email}
                  avatarUrl={selectedMember.avatar_url}
                  avatarStyle={selectedMember.avatar_style}
                  avatarSeed={selectedMember.avatar_seed}
                  avatarBackgroundMode={selectedMember.avatar_background_mode}
                  avatarBackgroundColor={selectedMember.avatar_background_color}
                  className="size-[26px]"
                />
              ) : (
                <span className="flex size-[26px] items-center justify-center rounded-full border border-dashed border-border bg-muted/40 text-muted-foreground transition-colors hover:border-primary/40 hover:text-primary">
                  <UserAdd01Icon className="h-3.5 w-3.5" />
                </span>
              );
            }}
          />
        ) : currentOwnerName ? (
          <Tooltip>
            <TooltipTrigger asChild>
              <span className="ml-auto shrink-0">
                <UserAvatar name={currentOwnerName} className="size-[26px]" />
              </span>
            </TooltipTrigger>
            <TooltipContent side="top">{currentOwnerName}</TooltipContent>
          </Tooltip>
        ) : null)}
      </BoardCardFooter>
    </BoardCard>
  );
}
