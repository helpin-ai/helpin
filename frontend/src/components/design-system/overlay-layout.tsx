import { useLayoutEffect, useRef, useState, type ComponentProps, type ReactNode } from 'react';
import { DialogContent } from '@/components/ui/dialog';
import { Label } from '@/components/ui/label';
import { SheetContent } from '@/components/ui/sheet';
import { ArrowDown01Icon } from '@/lib/icons';
import { cn } from '@/lib/utils';
import { QuietDropdown, type QuietDropdownProps, quietUnderlineControlClassName } from './quiet';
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

/** A single labelled control. Use FormFieldGroup directly for compound controls. */
export function FormField({ id, label, optional, children }: {
  id: string;
  label: ReactNode;
  optional?: boolean;
  children: ReactNode;
}) {
  return (
    <FormFieldGroup>
      <Label htmlFor={id}>
        {label}
        {optional && <span className="ml-auto text-xs font-normal text-quiet-text-secondary">Optional</span>}
      </Label>
      {children}
    </FormFieldGroup>
  );
}

type FormDropdownProps = Pick<QuietDropdownProps, 'label' | 'multiple' | 'onSelect' | 'searchPlaceholder' | 'searchMode' | 'disabled' | 'empty' | 'footer'> & {
  id: string;
  optional?: boolean;
  options: NonNullable<QuietDropdownProps['options']>;
  selected: string[];
  placeholder: string;
  ariaLabel?: string;
  /** Rich selection, e.g. team identities or a collection breadcrumb. */
  children?: ReactNode;
  valueTitle?: string;
  describedBy?: string;
  invalid?: boolean;
};

/** Full-width picker for searchable pages and multi-value settings filters. */
export function FormDropdown({
  id, label, optional, placeholder, options, selected, ariaLabel,
  children, valueTitle, describedBy, invalid, ...props
}: FormDropdownProps) {
  const value = children ?? selected.map((key) => options.find((option) => option.value === key)?.label).filter(Boolean).join(', ');
  return (
    <FormField id={id} label={label} optional={optional}>
      <QuietDropdown
        {...props}
        label={label}
        selected={selected}
        options={options}
        contentProps={{ align: 'start' }}
        contentClassName="min-w-[var(--radix-popover-trigger-width)] max-w-[min(30rem,calc(100vw-40px))]"
        trigger={
          <button
            type="button"
            id={id}
            aria-label={ariaLabel ?? label}
            aria-describedby={describedBy ? id + '-value ' + describedBy : id + '-value'}
            title={valueTitle}
            aria-invalid={invalid || undefined}
            disabled={props.disabled}
            className={cn(quietUnderlineControlClassName, 'overlay-picker flex items-center justify-between gap-2 text-left disabled:opacity-50')}>
            <span id={id + '-value'} className={children ? 'flex min-w-0 flex-1 items-center gap-2 overflow-hidden' : 'truncate'}>
              {value || placeholder}
            </span>
            <ArrowDown01Icon className="size-3.5 shrink-0 text-quiet-text-secondary" />
          </button>
        }
      />
    </FormField>
  );
}
