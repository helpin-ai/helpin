import { cn } from '@/lib/utils';

export interface QuietSegmentedOption<T extends string> {
  value: T;
  label: string;
}

export interface QuietSegmentedToggleProps<T extends string> {
  value: T;
  options: readonly QuietSegmentedOption<T>[];
  onChange: (value: T) => void;
  ariaLabel: string;
  className?: string;
}

/** Compact toolbar segmented toggle matching BoardListViewToggle's h-7 track and h-6 inner controls. */
export function QuietSegmentedToggle<T extends string>({
  value,
  options,
  onChange,
  ariaLabel,
  className,
}: QuietSegmentedToggleProps<T>) {
  return (
    <div
      role="group"
      aria-label={ariaLabel}
      className={cn(
        'inline-flex h-7 items-center gap-0.5 rounded-md border border-border/70 bg-muted/30 p-0.5 text-xs',
        className,
      )}
    >
      {options.map((option) => {
        const active = value === option.value;
        return (
          <button
            key={option.value}
            type="button"
            aria-pressed={active}
            className={cn(
              'inline-flex h-6 cursor-pointer items-center rounded-sm px-2 transition-colors',
              active
                ? 'bg-background font-medium text-foreground shadow-sm'
                : 'text-muted-foreground hover:text-foreground',
            )}
            onClick={() => onChange(option.value)}
          >
            {option.label}
          </button>
        );
      })}
    </div>
  );
}
