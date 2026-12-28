import { useMemo, type ComponentPropsWithRef, type ReactNode } from 'react';
import { differenceInDays, format, isBefore, parseISO, startOfDay } from 'date-fns';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { Calendar03Icon } from '@/lib/icons';
import { cn } from '@/lib/utils';

type BoardCardProps = ComponentPropsWithRef<'article'> & { dragActive: boolean };

// Keep the sortable ref, listeners and transforms on the article itself.
export function BoardCard({ dragActive, className, ...props }: BoardCardProps) {
  return (
    <article
      {...props}
      className={cn(
        'flex min-w-0 flex-col gap-2 border bg-card px-3.5 py-3 tracking-normal text-quiet-text-primary focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring',
        dragActive
          ? 'rounded-lg border-border/60 shadow-sm transition-all hover:border-border hover:shadow-md'
          : [
              'rounded-[9px] border-[color-mix(in_srgb,var(--quiet-text-tertiary)_23%,var(--card))] transition-colors',
              'hover:border-[color-mix(in_srgb,var(--quiet-text-tertiary)_42%,var(--quiet-surface))] hover:bg-[color-mix(in_srgb,var(--card)_76%,var(--quiet-hover))]',
            ],
        className,
      )}
    />
  );
}

interface BoardCardHeadingProps {
  title: string;
  icon?: ReactNode;
  identifier?: string | number;
  badge?: ReactNode;
  /** Set false to skip mounting the tooltip, for example until the card is hovered on a large board. */
  showTooltip?: boolean;
}

export function BoardCardHeading({ title, icon, identifier, badge, showTooltip = true }: BoardCardHeadingProps) {
  const heading = (
    <h4 className="m-0 line-clamp-3 wrap-anywhere text-[0.84375rem] font-medium leading-[19px] tracking-normal text-pretty text-foreground">
      {title}
    </h4>
  );

  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      {(icon || identifier != null || badge) && (
        <div className="flex min-h-[17px] min-w-0 items-center gap-[7px] text-xs font-medium leading-4 text-quiet-text-tertiary pointer-coarse:min-h-5">
          {icon}
          {identifier != null && <span className="truncate font-mono">{identifier}</span>}
          {badge}
        </div>
      )}
      {showTooltip && title.length > 60 ? (
        <Tooltip>
          <TooltipTrigger asChild>{heading}</TooltipTrigger>
          <TooltipContent side="bottom" className="max-w-[300px] wrap-anywhere">{title}</TooltipContent>
        </Tooltip>
      ) : heading}
    </div>
  );
}

export function BoardCardFooter({ className, ...props }: ComponentPropsWithRef<'div'>) {
  return (
    <div
      {...props}
      className={cn('flex min-h-[26px] flex-wrap items-center justify-between gap-x-[7px] gap-y-1 empty:hidden', className)}
    />
  );
}

const dateKinds = {
  due: { label: 'Due date', warning: 'Due soon', warningDays: 3 },
  close: { label: 'Close date', warning: 'Closing soon', warningDays: 7 },
};

interface BoardCardDateProps {
  value: string;
  kind: keyof typeof dateKinds;
  active: boolean;
  /** Set false to skip mounting the tooltip, for example until the card is hovered on a large board. */
  showTooltip?: boolean;
}

export function BoardCardDate({ value, kind, active, showTooltip = true }: BoardCardDateProps) {
  const config = dateKinds[kind];
  const { label, overdue, approaching } = useMemo(() => {
    const date = parseISO(value);
    const today = startOfDay(new Date());
    const overdue = active && isBefore(date, today);
    return {
      label: format(date, 'MMM d'),
      overdue,
      approaching: active && !overdue && differenceInDays(date, today) <= config.warningDays,
    };
  }, [value, config.warningDays, active]);

  const status = overdue ? 'Overdue' : approaching ? config.warning : config.label;
  const description = `${status}: ${label}`;

  const badge = (
    <time
      dateTime={value}
      aria-label={description}
      className={cn(
        'inline-flex h-6 shrink-0 items-center gap-[5px] rounded-[5px] border px-1.5 text-xs font-medium leading-4 whitespace-nowrap tabular-nums pointer-coarse:min-h-[26px]',
        overdue
          ? 'border-red-300 bg-red-50 text-red-700 dark:border-red-800 dark:bg-red-950/50 dark:text-red-300'
          : approaching
            ? 'border-amber-300 bg-amber-50 text-amber-700 dark:border-amber-800 dark:bg-amber-950/50 dark:text-amber-300'
            : 'border-border bg-muted/50 text-quiet-text-secondary',
      )}
    >
      <Calendar03Icon className="size-3.5" aria-hidden="true" />
      {label}
    </time>
  );
  if (!showTooltip) return badge;

  return (
    <Tooltip>
      <TooltipTrigger asChild>{badge}</TooltipTrigger>
      <TooltipContent side="top">{description}</TooltipContent>
    </Tooltip>
  );
}
