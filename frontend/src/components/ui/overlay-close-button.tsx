import type { ComponentProps } from 'react';
import { Cancel01Icon } from '@/lib/icons';
import { cn } from '@/lib/utils';
import { Button } from './button';

export function OverlayCloseButton({ className, ...props }: ComponentProps<'button'>) {
  return (
    <Button
      type="button"
      variant="ghost"
      size="icon-sm"
      data-form-action=""
      className={cn(
        'relative rounded-[6px] border-0 text-muted-foreground hover:bg-quiet-hover hover:text-foreground dark:hover:bg-quiet-hover',
        className,
      )}
      {...props}
    >
      <Cancel01Icon className="size-4" />
      <span className="sr-only">Close</span>
    </Button>
  );
}
