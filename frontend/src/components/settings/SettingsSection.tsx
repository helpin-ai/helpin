import { useState, type ReactNode } from 'react';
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
const body = '@container border-t border-quiet-divider-strong px-4';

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
      <CardContent className={cn(body, 'py-1')}>{children}</CardContent>
    </Card>
  );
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
    <Card className={cn('gap-0 rounded-lg border-border/70 py-0', className)}>
      <details data-settings-option={optionId} open={open} onToggle={(event) => {
        const expanded = event.currentTarget.open;
        setOpen(expanded);
        onOpenChange?.(expanded);
      }}>
        <summary className={cn(header, 'cursor-pointer list-none transition-colors hover:bg-quiet-row-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring [&::-webkit-details-marker]:hidden')}>
          <Heading title={title} icon={icon}>{open ? description : summary ?? description}</Heading>
          <ArrowDown01Icon aria-hidden className={cn('size-4 shrink-0 text-quiet-text-secondary transition-transform', open && 'rotate-180')} />
        </summary>
        <div className={cn(body, 'pb-4 pt-1', bodyClassName)}>{children}</div>
      </details>
    </Card>
  );
}
