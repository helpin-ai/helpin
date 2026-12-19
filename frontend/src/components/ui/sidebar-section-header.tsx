import type { ReactNode } from 'react';
import { PlusSignIcon } from '@/lib/icons';

interface SidebarSectionHeaderProps {
  title: string;
  count?: number;
  onAdd?: () => void;
  addLabel?: string;
  beforeAdd?: ReactNode;
}

/** The same heading, count and action for fixed and collapsible sidebar sections. */
export function SidebarSectionHeader({ title, count = 0, onAdd, addLabel, beforeAdd }: SidebarSectionHeaderProps) {
  return (
    <div className="flex min-w-0 flex-1 items-center gap-1.5">
      <h3 className="flex min-w-0 items-center gap-1.5">
        <span className="min-w-0 truncate text-sm font-semibold text-foreground">{title}</span>
        {count > 0 && (
          <span className="inline-flex h-[18px] min-w-5 shrink-0 items-center justify-center rounded-full bg-foreground/[0.08] px-1.5 text-[11px] font-semibold tabular-nums text-foreground/80">
            {count}
          </span>
        )}
      </h3>
      <span className="flex-1" />
      {beforeAdd}
      {onAdd && (
        <button
          type="button"
          className="shrink-0 rounded p-1 text-muted-foreground transition-colors hover:bg-muted/50 hover:text-foreground"
          onClick={(event) => {
            event.stopPropagation();
            onAdd();
          }}
          onKeyDown={(event) => event.stopPropagation()}
          aria-label={addLabel ?? `Add ${title.toLowerCase()}`}
        >
          <PlusSignIcon className="h-3.5 w-3.5" />
        </button>
      )}
    </div>
  );
}
