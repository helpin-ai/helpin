import { useState, type MouseEvent, type ReactNode } from 'react';
import { ArrowDown01Icon, type IconComponent } from '@/lib/icons';
import { Card, CardContent } from '@/components/ui/card';
import { cn } from '@/lib/utils';

interface GroupProps {
  title: string;
  icon?: IconComponent;
  children: ReactNode;
  className?: string;
}

const header = 'flex min-h-13 items-center gap-2.5 px-4 py-3.5';
const body = '@container px-4';

function Heading({ title, icon: Icon, children }: Pick<GroupProps, 'title' | 'icon'> & { children?: ReactNode }) {
  return (
    <>
      {Icon && <Icon aria-hidden className="size-[18px] shrink-0 text-quiet-text-secondary" />}
      <span className="min-w-0 flex-1">
        <span role="heading" aria-level={2} className="block text-sm font-semibold text-quiet-text-primary">{title}</span>
        {children && <span className="mt-0.5 block wrap-anywhere text-xs text-quiet-text-secondary">{children}</span>}
      </span>
    </>
  );
}

/** Always-visible groups share the disclosure header and divider without a chevron. */
export function SettingsGroup({ title, icon, className, children }: GroupProps) {
  return (
    <Card className={cn('gap-0 rounded-lg border-border/70 py-0', className)}>
      <div className={header}><Heading title={title} icon={icon} /></div>
      <CardContent className={cn(body, 'border-t border-quiet-divider-strong py-1')}>{children}</CardContent>
    </Card>
  );
}

/** After native collapse the pinned title would otherwise jump back above the viewport. */
function keepPinnedTitleVisible(event: MouseEvent<HTMLElement>) {
  const title = event.currentTarget;
  const section = title.closest('details');
  if (!section?.open || title.getBoundingClientRect().top <= section.getBoundingClientRect().top) return;
  requestAnimationFrame(() => {
    if (!section.open) title.scrollIntoView({ block: 'nearest', inline: 'nearest', behavior: 'instant' });
  });
}

/** Native details keeps fields mounted and supports expansion by settings search. */
export function SettingsSection({
  title, icon, description, summary, defaultOpen = false, onOpenChange,
  className, bodyClassName, optionId, children,
}: GroupProps & {
  description?: ReactNode;
  summary?: ReactNode;
  defaultOpen?: boolean;
  onOpenChange?: (open: boolean) => void;
  bodyClassName?: string;
  optionId?: string;
}) {
  const [open, setOpen] = useState(defaultOpen);
  return (
    <Card className={cn(
      // Clipping preserves the corners without making the card a scroll container.
      'gap-0 overflow-clip rounded-lg py-0',
      open ? 'border-quiet-text-tertiary/45 not-last:mb-5' : 'border-border/70',
      className,
    )}>
      <details data-settings-option={optionId} open={open} onToggle={(event) => {
        const expanded = event.currentTarget.open;
        setOpen(expanded);
        onOpenChange?.(expanded);
      }}>
        <summary onClick={keepPinnedTitleVisible} className={cn(
          header,
          'cursor-pointer list-none scroll-mt-[var(--settings-toolbar-height,0px)] focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring [&::-webkit-details-marker]:hidden',
          open
            ? 'sticky top-[var(--settings-toolbar-height,0px)] z-[5] border-b border-quiet-text-tertiary/25 bg-quiet-row-selected dark:bg-quiet-hover'
            : 'transition-colors hover:bg-quiet-row-hover',
        )}>
          <Heading title={title} icon={icon}>{open ? description : summary ?? description}</Heading>
          <ArrowDown01Icon aria-hidden className={cn('size-5 shrink-0 motion-safe:transition-transform', open ? 'text-quiet-text-primary' : '-rotate-90 text-quiet-text-secondary')} />
        </summary>
        <div className={cn(body, 'pb-4 pt-1 [&_:focus]:scroll-mt-[calc(var(--settings-toolbar-height,0px)+5rem)]', bodyClassName)}>{children}</div>
      </details>
    </Card>
  );
}
