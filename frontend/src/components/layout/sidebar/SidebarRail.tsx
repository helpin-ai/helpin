import { Fragment, type ReactNode } from 'react';
import { isModuleEnabled } from '@/lib/featureFlags';
import type { WorkspaceModule } from '@/lib/types';
import { cn } from '@/lib/utils';
import type { RailId, RailItem } from './types';
import { SidebarRunsButton } from './SidebarRunsButton';
import { SidebarSearchButton } from './SidebarSearchButton';

type SidebarRailProps = {
  railItems: RailItem[];
  activeRail: RailId;
  userEmail?: string;
  accessibleModules?: WorkspaceModule[];
  canUseAskAgents?: boolean;
  onRailSelect: (link: string) => void;
  accountMenu: ReactNode;
};

// Keep the keyboard target or current module in view when the rail gets shorter.
function keepModuleInView(button: HTMLButtonElement | null) {
  const list = button?.parentElement;
  if (!button || !list) return;

  const observer = new ResizeObserver(() => {
    if (list.scrollHeight <= list.clientHeight) return;
    const target = list.querySelector<HTMLElement>(':focus-visible') ?? button;
    const top = target.offsetTop;
    const bottom = top + target.offsetHeight;
    if (top < list.scrollTop) list.scrollTop = top;
    else if (bottom > list.scrollTop + list.clientHeight) list.scrollTop = bottom - list.clientHeight;
  });
  observer.observe(list);
  return () => observer.disconnect();
}

export function SidebarRail({
  railItems,
  activeRail,
  userEmail,
  accessibleModules = [],
  canUseAskAgents = false,
  onRailSelect,
  accountMenu,
}: SidebarRailProps) {
  return (
    <div className="relative flex w-16 shrink-0 flex-col py-2 after:absolute after:top-2 after:right-0 after:bottom-2 after:w-px after:bg-border/70 after:[mask-image:linear-gradient(to_bottom,transparent,black_24px,black_calc(100%-24px),transparent)] dark:after:bg-sidebar-border">
      <nav
        aria-label="Workspace modules"
        className="scrollbar-hide relative flex min-h-0 flex-1 scroll-py-0.5 flex-col items-center gap-1 overflow-y-auto py-0.5"
      >
        {railItems
          .filter((item) => {
            if (item.id === 'automation') return accessibleModules.includes('automation') || accessibleModules.includes('agents');
            if (item.id === 'projects') return accessibleModules.includes('pm');
            if (item.id === 'crm' || item.id === 'support' || item.id === 'docs') return accessibleModules.includes(item.id);
            return isModuleEnabled(item.id, userEmail)
          })
          .map((item) => {
            const current = activeRail === item.id;
            const selectedIcon = 'bg-quiet-action text-quiet-action-ink';
            return (
              <Fragment key={item.id}>
                {item.separatorBefore && <div className="my-1 h-px w-8 shrink-0 bg-border" aria-hidden="true" />}
                <button
                  ref={current ? keepModuleInView : undefined}
                  type="button"
                  aria-label={item.label}
                  aria-current={current ? 'page' : undefined}
                  onClick={() => onRailSelect(item.defaultLink)}
                  className={cn(
                    'group/module flex w-full shrink-0 cursor-pointer flex-col items-center justify-center gap-0.5 rounded-sm py-0.75 transition-colors',
                    'hover:bg-quiet-icon-well focus-visible:outline-none dark:hover:bg-quiet-hover',
                    current
                      ? 'text-quiet-action dark:text-foreground'
                      : 'text-quiet-text-secondary hover:text-quiet-action dark:text-muted-foreground dark:hover:text-foreground',
                  )}
                >
                  <div
                    className={cn(
                      'relative flex h-8 items-center justify-center',
                      'group-focus-visible/module:outline-2 group-focus-visible/module:outline-offset-1 group-focus-visible/module:outline-ring',
                      item.progressPercent !== undefined ? 'w-8 rounded-full p-0.5 text-[9px] font-bold tabular-nums' : 'w-9 rounded-sm',
                      current && item.progressPercent === undefined && selectedIcon,
                    )}
                    style={item.progressPercent !== undefined ? {
                      background: `conic-gradient(var(--color-emerald-500) ${item.progressPercent}%, var(--muted) 0)`,
                    } : undefined}
                  >
                    {item.progressPercent !== undefined ? (
                      <span className={cn('flex size-7 items-center justify-center rounded-full', current ? selectedIcon : 'bg-sidebar text-foreground')}>
                        {item.progressPercent}%
                      </span>
                    ) : (
                      <item.icon className="size-4.5" />
                    )}
                    {item.indicator && (
                      <span className="absolute -right-0.5 -top-0.5 size-2 rounded-full bg-red-500 ring-2 ring-sidebar" />
                    )}
                    {!!item.badge && (
                      <span className="absolute -right-1.5 -top-1 flex h-3.5 min-w-[14px] items-center justify-center rounded-full bg-red-500 px-0.5 text-[9px] font-bold leading-none text-white">
                        {item.badge > 99 ? '99+' : item.badge}
                      </span>
                    )}
                  </div>
                  <span className={cn('text-[0.6875rem] leading-4 tracking-tight', current ? 'font-[650]' : 'font-medium')}>
                    {item.label}
                  </span>
                </button>
              </Fragment>
            );
          })}
      </nav>

      <div className="flex shrink-0 flex-col items-center gap-1.5 pt-2">
        <SidebarSearchButton />
        {canUseAskAgents && <SidebarRunsButton />}
        {accountMenu}
      </div>
    </div>
  );
}
