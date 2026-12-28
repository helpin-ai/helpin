import type { ReactElement } from 'react';
import { InformationCircleIcon } from '@/lib/icons';
import { cn } from '@/lib/utils';
import { QuickTooltip } from '@/components/ui/quick-tooltip';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';

/** Secondary action help. The touch target is separate so reading it never runs the action. */
export function ActionHint({ label, hint, children, className }: {
  label: string;
  hint: string;
  children: ReactElement;
  className?: string;
}) {
  return (
    <span className={cn('inline-flex min-w-0 items-center gap-1', className)}>
      <QuickTooltip label={hint} collisionPadding={12} contentClassName="max-w-64 text-balance leading-5">
        {children}
      </QuickTooltip>
      <Popover>
        <PopoverTrigger asChild>
          <button type="button" aria-label={`About ${label}`} data-touch-hint=""
            className="inline-flex size-8 shrink-0 items-center justify-center rounded-md text-quiet-text-tertiary hover:bg-quiet-hover focus-visible:outline-2 focus-visible:outline-ring">
            <InformationCircleIcon className="size-4" aria-hidden="true" />
          </button>
        </PopoverTrigger>
        <PopoverContent aria-label={`About ${label}`} align="end" collisionPadding={12}
          className="w-64 max-w-[calc(100vw-1.5rem)] text-sm leading-5">
          {hint}
        </PopoverContent>
      </Popover>
    </span>
  );
}
