import { cn } from '@/lib/utils';
import { EpicColorSwatch } from './EpicColorSwatch';

interface EpicBadgeProps {
  name: string;
  color?: string | null;
  className?: string;
  variant?: 'default' | 'board';
}

export function EpicBadge({ name, color, className, variant }: EpicBadgeProps) {
  return (
    <span
      title={name}
      className={cn(
        'inline-flex min-w-0 max-w-full items-center gap-1.5 text-xs text-muted-foreground',
        variant === 'board' && 'whitespace-nowrap text-quiet-text-secondary',
        className,
      )}
    >
      <EpicColorSwatch color={color} className={variant === 'board' ? 'size-[13px] rounded-[3px]' : undefined} />
      <span className="truncate">{name}</span>
    </span>
  );
}
