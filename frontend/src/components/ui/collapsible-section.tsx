import { useState } from 'react';
import { ArrowRight01Icon, PlusSignIcon } from '@/lib/icons';
import { SidebarSectionHeader, type SidebarSectionHeaderProps } from './sidebar-section-header';
import { cn } from '@/lib/utils';

interface CollapsibleSectionProps extends SidebarSectionHeaderProps {
  icon?: React.ElementType;
  defaultOpen?: boolean;
  /** Follow item availability until the user explicitly toggles this section. */
  autoOpenWhenPopulated?: boolean;
  /** Remembers the open/closed choice for this section across views. */
  persistKey?: string;
  /** Gives an expanded empty section the same action as the header +. */
  emptyAddLabel?: string;
  /** Reveal an inline editor when + is clicked on a collapsed section. */
  expandOnAdd?: boolean;
  /** Quiet header control beside the chevron; its clicks and keys never toggle the section. */
  action?: React.ReactNode;
  children: React.ReactNode;
}

const SECTION_PREFERENCE_PREFIX = 'helpin.collapsibleSection.';

function readSectionPreference(key: string): boolean | undefined {
  try {
    const value = window.localStorage.getItem(SECTION_PREFERENCE_PREFIX + key);
    return value === 'open' ? true : value === 'closed' ? false : undefined;
  } catch {
    return undefined;
  }
}

function writeSectionPreference(key: string, open: boolean) {
  try {
    window.localStorage.setItem(SECTION_PREFERENCE_PREFIX + key, open ? 'open' : 'closed');
  } catch {
    // Storage can be unavailable (private mode, quota); the choice then lasts for this view only.
  }
}

export function CollapsibleSection({
  title,
  count = 0,
  defaultOpen = false,
  autoOpenWhenPopulated = false,
  persistKey,
  onAdd,
  addLabel,
  beforeAdd,
  emptyAddLabel,
  expandOnAdd,
  action,
  children,
}: CollapsibleSectionProps) {
  const [userOpen, setUserOpen] = useState<boolean | undefined>(() => {
    const remembered = persistKey ? readSectionPreference(persistKey) : undefined;
    if (remembered !== undefined) return remembered;
    return autoOpenWhenPopulated ? undefined : defaultOpen;
  });
  const open = userOpen ?? (count > 0);
  const toggle = () => {
    setUserOpen(!open);
    if (persistKey) writeSectionPreference(persistKey, !open);
  };
  const add = onAdd && (() => {
    if (expandOnAdd && !open) setUserOpen(true);
    onAdd();
  });

  return (
    <div
      className={cn(
        'border-b border-border/50 last:border-b-0 transition-colors',
        open && 'bg-muted/40 dark:bg-white/[0.025]',
      )}
    >
      <div
        className={cn(
          'group relative flex cursor-pointer items-center gap-1.5 px-4 py-2.5 transition-colors hover:bg-muted/30 dark:hover:bg-white/[0.035]',
          open && 'hover:bg-muted/50 dark:hover:bg-white/[0.045]',
        )}
      >
        <SidebarSectionHeader
          title={title}
          count={count}
          disclosure={{ open, toggle }}
          onAdd={add}
          addLabel={addLabel}
          beforeAdd={beforeAdd}
        />
        {action && <span className="relative flex shrink-0 items-center">{action}</span>}
        <ArrowRight01Icon
          className={cn(
            'pointer-events-none h-3.5 w-3.5 shrink-0 text-muted-foreground/70 transition-transform duration-200 group-hover:text-foreground',
            open && 'rotate-90',
          )}
        />
      </div>
      {open && (
        <div className="px-4 pb-3 pt-0.5 space-y-2">
          {count === 0 && emptyAddLabel && onAdd ? (
            <button
              type="button"
              onClick={onAdd}
              className="flex w-full items-center justify-center gap-1.5 rounded-md border border-dashed border-border/60 px-3 py-2 text-xs text-muted-foreground transition-colors hover:border-border hover:bg-muted/40 hover:text-foreground"
            >
              <PlusSignIcon className="h-3.5 w-3.5" />
              {emptyAddLabel}
            </button>
          ) : children}
        </div>
      )}
    </div>
  );
}
