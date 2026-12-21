import type { ComponentProps } from 'react';
import { DialogFooter } from '@/components/ui/dialog';
import { Loading01Icon } from '@/lib/icons';
import { cn } from '@/lib/utils';
import { QuietPrimaryAction, QuietTextAction } from './quiet';

type PrimaryActionProps = Pick<ComponentProps<'button'>, 'type' | 'onClick' | 'disabled'> & {
  children: string;
  pending?: boolean;
  pendingLabel?: string;
  spinnerOnly?: boolean;
  destructive?: boolean;
};

export function FormPrimaryAction({
  type = 'button',
  disabled,
  pending = false,
  destructive = false,
  pendingLabel = destructive ? 'Deleting…' : 'Creating…',
  spinnerOnly = false,
  children,
  onClick,
}: PrimaryActionProps) {
  return (
    <QuietPrimaryAction
      data-form-action=""
      type={type}
      onClick={onClick}
      disabled={disabled || pending}
      aria-busy={pending}
      aria-label={pending ? pendingLabel : undefined}
      className={cn(
        'relative inline-grid place-items-center gap-0 aria-busy:disabled:opacity-80',
        destructive && 'bg-quiet-danger-action text-quiet-danger-ink hover:bg-quiet-danger-hover focus-visible:bg-quiet-danger-hover',
      )}
    >
      {/* Stack both labels in one grid cell so the button stays put during a request. */}
      <span className={cn('col-start-1 row-start-1', pending && 'invisible')}>{children}</span>
      <span
        aria-hidden="true"
        data-label={spinnerOnly ? undefined : pendingLabel}
        className={cn(
          'col-start-1 row-start-1 inline-flex items-center gap-1 text-xs data-[label]:after:content-[attr(data-label)]',
          !pending && 'invisible',
        )}
      >
        {pending
          ? <Loading01Icon className={cn('motion-safe:animate-spin', spinnerOnly ? 'size-4' : 'size-3')} />
          : <span className="size-3" />}
      </span>
    </QuietPrimaryAction>
  );
}

export function FormSecondaryAction({ children, onClick, disabled }: Pick<ComponentProps<'button'>, 'children' | 'onClick' | 'disabled'>) {
  return (
    <QuietTextAction
      data-form-action=""
      type="button"
      onClick={onClick}
      disabled={disabled}
      className="relative h-8 self-center rounded-[4px] hover:underline hover:underline-offset-[3px] dark:hover:bg-transparent"
    >
      {children}
    </QuietTextAction>
  );
}

export function FormActions({
  onCancel,
  className,
  ...action
}: PrimaryActionProps & { onCancel?: () => void; className?: string }) {
  return (
    <DialogFooter data-form-footer="" className={cn('gap-3', className)}>
      {onCancel && <FormSecondaryAction onClick={onCancel} disabled={action.pending}>Cancel</FormSecondaryAction>}
      <FormPrimaryAction {...action} />
    </DialogFooter>
  );
}
