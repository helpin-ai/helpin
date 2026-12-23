import { cn } from '@/lib/utils';
import { resolveEpicColor } from './epicColor';

export function EpicColorSwatch({ color, className }: { color?: string | null; className?: string }) {
  return (
    <span
      aria-hidden="true"
      className={cn('block size-4 shrink-0 rounded-[4px] border border-foreground/10', className)}
      style={{ backgroundColor: resolveEpicColor(color) }}
    />
  );
}
