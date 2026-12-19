import { forwardRef, type ComponentPropsWithoutRef, type ReactNode } from 'react';
import { MoreHorizontalIcon } from '@/lib/icons';
import { cn } from '@/lib/utils';
import { DropdownMenu, DropdownMenuContent, DropdownMenuTrigger } from './dropdown-menu';
import './row-actions.css';

/** Overlay the action on hover. On touch screens the action stays beside the content. */
export function RowActionArea({
  actions, children, className, contentClassName, ...props
}: ComponentPropsWithoutRef<'div'> & { actions?: ReactNode; contentClassName?: string }) {
  return (
    <div className={cn('row-action-area relative flex min-w-0 items-center', className)} {...props}>
      <div className={cn('flex min-w-0 flex-1 items-center', actions && 'row-action-content', contentClassName)}>
        {children}
      </div>
      {actions && <div className="row-action-controls flex shrink-0 items-center">{actions}</div>}
    </div>
  );
}

export const RowActionButton = forwardRef<HTMLButtonElement, ComponentPropsWithoutRef<'button'>>(
  function RowActionButton({ className, ...props }, ref) {
    return (
      <button
        ref={ref}
        type="button"
        className={cn('inline-flex size-6 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/40', className)}
        {...props}
      >
        <MoreHorizontalIcon className="size-3.5" />
      </button>
    );
  },
);

export function RowActionMenu({ label, children }: { label: string; children: ReactNode }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <RowActionButton aria-label={label} />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-max max-w-[calc(100vw-2rem)] [&_[role=menuitem]]:text-[13px]">
        {children}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
