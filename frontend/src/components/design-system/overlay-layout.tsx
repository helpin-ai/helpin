import { useLayoutEffect, useRef, useState, type ComponentProps, type ReactNode } from 'react';
import { DialogContent } from '@/components/ui/dialog';
import { SheetContent } from '@/components/ui/sheet';
import { cn } from '@/lib/utils';
import './overlay-layout.css';

type OverlaySize = 'compact' | 'standard' | 'wide';

/** Keep the existing Dialog and Sheet responsible for focus, dismissal and portals. */
export function FormDialogContent({ size = 'standard', ...props }: ComponentProps<typeof DialogContent> & { size?: OverlaySize }) {
  return <DialogContent variant="flush" data-overlay-layout="dialog" data-overlay-size={size} {...props} />;
}

export function DetailSheetContent({ size = 'wide', ...props }: Omit<ComponentProps<typeof SheetContent>, 'side'> & { size?: OverlaySize }) {
  return <SheetContent side="right" data-overlay-layout="drawer" data-overlay-size={size} {...props} />;
}

/** Measure both the available space and the fields. Nested pickers keep their own scroll boundaries. */
export function FormDialogBody({ children, className }: { children: ReactNode; className?: string }) {
  const viewport = useRef<HTMLDivElement>(null);
  const fields = useRef<HTMLDivElement>(null);
  const [scrolling, setScrolling] = useState(false);

  useLayoutEffect(() => {
    const body = viewport.current;
    const content = fields.current;
    if (!body || !content) return;
    const measure = () => setScrolling(body.scrollHeight > body.clientHeight + 1);
    measure();
    if (typeof ResizeObserver === 'undefined') return;
    const observer = new ResizeObserver(measure);
    observer.observe(body);
    observer.observe(content);
    return () => observer.disconnect();
  }, []);

  return (
    <div ref={viewport} data-overlay-body="" data-scrolling={scrolling || undefined}>
      <div ref={fields} className={cn('grid min-w-0 grid-cols-1 gap-[var(--overlay-gap)]', className)}>
        {children}
      </div>
    </div>
  );
}

export function DetailSheetBody({ className, ...props }: ComponentProps<'div'>) {
  return <div data-overlay-body="" className={cn('flex-1 px-[var(--overlay-pad)] py-5', className)} {...props} />;
}

/** Shared label-to-control gap, including fields nested in a two-column grid. */
export function FormFieldGroup({ className, ...props }: ComponentProps<'div'>) {
  return <div className={cn('grid min-w-0 grid-cols-1 content-start gap-[5px]', className)} {...props} />;
}
