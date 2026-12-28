import { useId, useRef, useState, type ComponentProps } from 'react';
import { Delete01Icon } from '@/lib/icons';
import { cn } from '@/lib/utils';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { QuickTooltip } from '@/components/ui/quick-tooltip';
import { FormPrimaryAction, FormSecondaryAction } from './form-actions';
import { QuietIconAction } from './quiet';

/** Mark the owning row with data-removable-row. Keep existing deletion dialogs on the caller. */
export function RowRemoveButton({ className, children, ...props }: ComponentProps<typeof QuietIconAction>) {
  return (
    <QuietIconAction
      type="button"
      data-row-remove=""
      className={cn(
        'shrink-0 pointer-coarse:size-8 hover:bg-quiet-danger-action/10 hover:text-quiet-danger-action',
        'focus-visible:bg-quiet-danger-action/10 focus-visible:text-quiet-danger-action focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-quiet-danger-action',
        'aria-expanded:bg-quiet-danger-action/10 aria-expanded:text-quiet-danger-action',
        className,
      )}
      {...props}
    >
      {children ?? <Delete01Icon aria-hidden="true" className="size-3.5" />}
    </QuietIconAction>
  );
}

/** Confirm in place without closing a parent form. Empty draft rows need no prompt. */
export function RowRemoveAction({ label, question, onRemove, disabled }: {
  label: string;
  question: string | null;
  onRemove: () => void;
  disabled?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const questionId = useId();
  const trigger = useRef<HTMLButtonElement>(null);

  function remove() {
    if (disabled) return;
    const row = trigger.current?.closest('[data-removable-row]');
    const list = row?.parentElement;
    const index = row && list ? Array.from(list.children).indexOf(row) : -1;
    setOpen(false);
    onRemove();
    if (!list || index < 0) return;
    requestAnimationFrame(() => {
      if (!list.isConnected) return;
      const next = list.children[index] ?? list.lastElementChild;
      const target = next?.querySelector<HTMLElement>('input:enabled, button:enabled, a[href]')
        ?? list.parentElement?.querySelector<HTMLElement>('[data-add-row]:enabled');
      target?.focus({ preventScroll: true });
    });
  }

  const button = (
    <RowRemoveButton ref={trigger} aria-label={label} disabled={disabled} onClick={question ? undefined : remove} />
  );
  if (!question) return <QuickTooltip label={label}>{button}</QuickTooltip>;
  return (
    <Popover open={open && !disabled} onOpenChange={setOpen}>
      <QuickTooltip label={label} hideContent={open} collisionPadding={12}>
        <PopoverTrigger asChild>{button}</PopoverTrigger>
      </QuickTooltip>
      <PopoverContent
        aria-labelledby={questionId}
        align="end"
        collisionPadding={12}
        className="z-[150] w-64 max-w-[calc(100vw-1.5rem)] gap-3 p-3.5"
      >
        <p id={questionId} className="text-sm leading-5 font-medium wrap-anywhere">{question}</p>
        <div className="flex items-center justify-end gap-3">
          <FormSecondaryAction onClick={() => setOpen(false)}>Cancel</FormSecondaryAction>
          <FormPrimaryAction destructive onClick={remove} pendingLabel="Removing…">Remove</FormPrimaryAction>
        </div>
      </PopoverContent>
    </Popover>
  );
}
