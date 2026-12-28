import { useLayoutEffect, useRef, type ReactNode } from 'react';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { Button } from '@/components/ui/button';
import { Delete01Icon, LayoutTwoColumnIcon, MoreHorizontalIcon } from '@/lib/icons';
import { cn } from '@/lib/utils';
import './record-header.css';

interface RecordHeaderProps {
  breadcrumbs: ReactNode;
  avatar?: ReactNode;
  title: ReactNode;
  name: string;
  onDetails?: () => void;
  meta?: ReactNode;
  status?: ReactNode;
  state?: ReactNode;
  actions?: ReactNode;
  className?: string;
}

export function RecordHeader({ breadcrumbs, avatar, title, name, onDetails, meta, status, state, actions, className }: RecordHeaderProps) {
  const titleRow = useRef<HTMLDivElement>(null);
  const measure = useRef<HTMLSpanElement>(null);
  const feedback = useRef<HTMLDivElement>(null);

  // An editable input fills its row even for a short name. Measure the rendered
  // name independently so a failure never hides text that would otherwise fit.
  useLayoutEffect(() => {
    const row = titleRow.current;
    const text = measure.current;
    const message = feedback.current;
    if (!row || !text || !message || typeof ResizeObserver === 'undefined') return;
    const layout = () => {
      const width = message.offsetWidth;
      const below = message.querySelector('[role="alert"]') && text.offsetWidth + width + 12 > row.clientWidth;
      message.toggleAttribute('data-below', !!below);
      row.style.setProperty('--feedback-gap', width && !below ? (width + 12) + 'px' : '0px');
    };
    // Read border widths, independent of the title padding we set above.
    let frame = 0;
    const observer = new ResizeObserver(() => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(layout);
    });
    [row, text, message].forEach(element => observer.observe(element, { box: 'border-box' }));
    layout();
    return () => {
      cancelAnimationFrame(frame);
      observer.disconnect();
    };
  }, [name, state]);

  return (
    <header className={cn('quiet-record-header shrink-0 border-b border-quiet-divider-strong px-4 sm:px-6 lg:px-8', className)}>
      <div className="record-header-grid">
        <div className="min-w-0">{breadcrumbs}</div>
        <div className="record-actions flex items-center justify-end gap-1">{actions}</div>
        <div className="record-identity flex min-w-0 items-start gap-2.5">
          {avatar && <div className="mt-0.5 size-8 shrink-0 sm:size-9 [&>*]:size-full">{avatar}</div>}
          <div className="record-data min-w-0 flex-1">
            <div ref={titleRow} className="record-title relative min-w-0 text-[20px] font-semibold leading-6 tracking-[-0.018em] text-quiet-text-primary">
              <span ref={measure} aria-hidden="true" className="invisible absolute inset-y-0 left-0 w-max max-w-full truncate">{name}</span>
              <div className="max-w-[42rem] truncate [&_button]:max-w-full [&_input]:pt-0">{title}</div>
            </div>
            <div className="record-meta relative mt-0.5 flex w-fit max-w-full items-center gap-2 whitespace-nowrap">
              {onDetails && <button type="button" className="absolute inset-0 rounded-sm focus-visible:outline-2" aria-label="View record details" onClick={onDetails} />}
              {meta && <div className="min-w-0 truncate text-xs">{meta}</div>}
              {status && <div className="flex shrink-0">{status}</div>}
            </div>
          </div>
        </div>
        <div ref={feedback} className="record-feedback w-max max-w-full empty:hidden">{state}</div>
      </div>
    </header>
  );
}

interface RecordMenuProps {
  children?: ReactNode;
  onDetails: () => void;
  remove?: { label: string; onSelect: () => void };
}

export function QuietRecordMenu({ children, onDetails, remove }: RecordMenuProps) {
  return (
    <DropdownMenu modal={false}>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant="ghost" size="icon-sm" aria-label="More actions" title="More actions">
          <MoreHorizontalIcon className="size-[18px]" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" collisionPadding={8} className="w-max data-closed:animate-none">
        {children}
        <DropdownMenuItem onSelect={onDetails}><LayoutTwoColumnIcon />View details</DropdownMenuItem>
        {remove && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem className="focus:bg-destructive/10 focus:text-destructive" onSelect={remove.onSelect}>
              <Delete01Icon />{remove.label}
            </DropdownMenuItem>
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
