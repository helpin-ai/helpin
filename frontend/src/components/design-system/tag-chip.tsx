import { Cancel01Icon } from '@/lib/icons';
import { cn } from '@/lib/utils';
import type { CSSProperties } from 'react';
import { normalizeTagColor } from './tagColor';

interface TagChipProps {
  name: string;
  /** Hex colour; tags and labels without one render neutral. */
  color?: string | null;
  /** `compact` fits dense rows such as the support conversation list. */
  size?: 'default' | 'compact';
  showDot?: boolean;
  onRemove?: () => void;
  className?: string;
}

/**
 * The one tag and label chip for support tags, task labels and CRM labels:
 * a borderless pale tint of the tag colour with deep same-hue text, an optional dot and the name.
 */
export function TagChip({ name, color, size = 'default', showDot = true, onRemove, className }: TagChipProps) {
  const compact = size === 'compact';
  const hex = normalizeTagColor(color);
  return (
    <span
      title={name}
      data-tag-chip
      className={cn(
        'inline-flex max-w-full min-w-0 items-center overflow-hidden rounded-sm font-medium',
        // Both sizes use 11px text; compact only trims height and padding.
        compact ? 'h-[18px] gap-0.5 px-1.5 text-[11px]' : 'h-5 gap-1 px-2 text-[11px]',
        // Colour recipe lives in index.css (.tag-chip-tinted) because it needs a fallback for older browsers.
        hex
          ? 'tag-chip-tinted'
          : 'bg-muted text-foreground/80',
        className,
      )}
      style={hex ? ({ '--tag-color': hex } as CSSProperties) : undefined}
    >
      {showDot && (
        <span
          className={cn('shrink-0 rounded-full', compact ? 'h-1.5 w-1.5' : 'h-2 w-2')}
          style={{ backgroundColor: hex ?? 'var(--muted-foreground)' }}
        />
      )}
      <span className="min-w-0 truncate">{name}</span>
      {onRemove && (
        <button
          type="button"
          aria-label={`Remove ${name}`}
          className="ml-0.5 rounded-sm opacity-60 transition-opacity hover:opacity-100"
          onClick={(event) => {
            event.stopPropagation();
            onRemove();
          }}
        >
          <Cancel01Icon className="h-3 w-3" />
        </button>
      )}
    </span>
  );
}
