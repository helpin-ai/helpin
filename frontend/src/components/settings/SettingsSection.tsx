import { useId, useState, type MouseEvent, type ReactNode } from 'react';
import { ArrowDown01Icon, type IconComponent } from '@/lib/icons';
import { Card, CardContent } from '@/components/ui/card';
import { cn } from '@/lib/utils';
import { restoreSettingsTitle, settingsDisclosureHeader, settingsDisclosurePanel, settingsHeader, settingsHeaderLayout, settingsHeading, settingsPanel } from './settingsStyles';

interface GroupProps {
  title: string;
  icon?: IconComponent;
  description?: ReactNode;
  children: ReactNode;
  className?: string;
  bodyClassName?: string;
}

const body = '@container px-4';
const focusOffset = '[&_:focus]:scroll-mt-[calc(var(--settings-toolbar-height,0px)+5rem)]';
const trigger = 'cursor-pointer focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring';

export function SettingsChevron({ open }: { open: boolean }) {
  return <ArrowDown01Icon aria-hidden className={cn('size-5 shrink-0 motion-safe:transition-transform', open ? 'text-quiet-text-primary' : '-rotate-90 text-quiet-text-secondary')} />;
}

function Heading({ title, icon: Icon, children }: Pick<GroupProps, 'title' | 'icon'> & { children?: ReactNode }) {
  return (
    <>
      {Icon && <Icon aria-hidden className="size-[18px] shrink-0 text-quiet-text-secondary" />}
      <span className="min-w-0 flex-1 wrap-anywhere">
        <span role="heading" aria-level={2} className={cn('block', settingsHeading)}>{title}</span>
        {children && <span className="mt-0.5 block wrap-anywhere text-xs text-quiet-text-secondary">{children}</span>}
      </span>
    </>
  );
}

type StaticHeaderProps = Pick<GroupProps, 'icon' | 'description'> & {
  title: ReactNode;
  action?: ReactNode;
  headingId?: string;
};

export function SettingsGroupHeader({ title, icon: Icon, description, action, headingId }: StaticHeaderProps) {
  return (
    <div className={cn(settingsHeader, 'last:border-b-0', action && 'flex-wrap justify-between')}>
      <div className="flex min-w-0 flex-1 basis-52 items-center gap-2.5">
        {Icon && <Icon aria-hidden className="size-[18px] shrink-0 text-quiet-text-secondary" />}
        <div className="min-w-0 wrap-anywhere">
          <h2 id={headingId} className={settingsHeading}>{title}</h2>
          {description && <div className="mt-0.5 text-xs leading-relaxed text-quiet-text-secondary">{description}</div>}
        </div>
      </div>
      {action}
    </div>
  );
}

/** Always-visible forms and collections have a divider but no chevron. */
export function SettingsGroup({ title, icon, description, action, id, headingId, className, bodyClassName, children }: Omit<GroupProps, 'title'> & StaticHeaderProps & { id?: string }) {
  return (
    <Card id={id} aria-labelledby={headingId} className={cn(settingsPanel, 'gap-0 py-0', className)}>
      <SettingsGroupHeader title={title} icon={icon} description={description} action={action} headingId={headingId} />
      {children && <CardContent className={cn(body, 'py-1', bodyClassName)}>{children}</CardContent>}
    </Card>
  );
}

/** Controlled disclosures keep independent header controls outside the toggle. */
export function SettingsDisclosure({
  title, icon, description, summary, expanded, onToggle, action, children, className, bodyClassName,
}: GroupProps & {
  expanded: boolean;
  onToggle: () => void;
  action?: ReactNode;
  summary?: ReactNode;
}) {
  const panelId = useId();
  return (
    <section className={cn(settingsDisclosurePanel(expanded), className)}>
      <div className={cn(settingsDisclosureHeader(expanded), 'flex-wrap gap-0 p-0')}>
        <button type="button" aria-expanded={expanded} aria-controls={panelId}
          className={cn(settingsHeaderLayout, trigger, 'min-w-0 flex-1 basis-56 text-left')}
          onClick={(event) => {
            const heading = event.currentTarget.parentElement;
            if (expanded && heading?.parentElement) restoreSettingsTitle(heading, heading.parentElement);
            onToggle();
          }}>
          <Heading title={title} icon={icon}>{expanded ? description : summary ?? description}</Heading>
          <SettingsChevron open={expanded} />
        </button>
        {action && <div className="ml-auto max-w-full px-4 py-2">{action}</div>}
      </div>
      <div id={panelId} hidden={!expanded} className={cn(body, focusOffset, 'py-4', bodyClassName)}>{children}</div>
    </section>
  );
}

function keepPinnedTitleVisible(event: MouseEvent<HTMLElement>) {
  const title = event.currentTarget;
  const section = title.closest('details');
  if (section?.open) restoreSettingsTitle(title, section);
}

/** Compact inline help stays in the flow beneath its parent section. */
export function SettingsDetail({ title, children, open, className }: {
  title: ReactNode;
  children: ReactNode;
  open?: boolean;
  className?: string;
}) {
  return (
    <details open={open} className={cn('group/detail min-w-0 text-xs text-quiet-text-secondary', className)}>
      <summary className={cn(trigger, 'flex list-none items-center justify-between gap-2 rounded-md px-3 py-2 font-medium text-quiet-text-primary hover:bg-quiet-row-hover group-open/detail:bg-quiet-row-selected dark:group-open/detail:bg-quiet-hover [&::-webkit-details-marker]:hidden')}>
        {title}
        <ArrowDown01Icon aria-hidden className="size-4 shrink-0 -rotate-90 group-open/detail:rotate-0 motion-safe:transition-transform" />
      </summary>
      <div className="mx-3 my-3 border-l border-quiet-divider-strong pl-3 leading-relaxed wrap-anywhere [&>:first-child]:mt-0">
        {children}
      </div>
    </details>
  );
}

/** Native details keeps fields mounted and supports expansion by settings search. */
export function SettingsSection({
  title, icon, description, summary, defaultOpen = false, onOpenChange,
  className, bodyClassName, optionId, children,
}: GroupProps & {
  summary?: ReactNode;
  defaultOpen?: boolean;
  onOpenChange?: (open: boolean) => void;
  optionId?: string;
}) {
  const [open, setOpen] = useState(defaultOpen);
  return (
    <Card className={cn(settingsDisclosurePanel(open), 'gap-0 py-0', className)}>
      <details data-settings-option={optionId} open={open} onToggle={(event) => {
        const expanded = event.currentTarget.open;
        setOpen(expanded);
        onOpenChange?.(expanded);
      }}>
        <summary onClick={keepPinnedTitleVisible} className={cn(
          settingsDisclosureHeader(open), trigger, 'list-none [&::-webkit-details-marker]:hidden',
        )}>
          <Heading title={title} icon={icon}>{open ? description : summary ?? description}</Heading>
          <SettingsChevron open={open} />
        </summary>
        <div className={cn(body, focusOffset, 'pb-4 pt-1', bodyClassName)}>{children}</div>
      </details>
    </Card>
  );
}
