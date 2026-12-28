import { useId, type ComponentProps, type ReactNode } from 'react';
import { InformationCircleIcon } from '@/lib/icons';
import { cn } from '@/lib/utils';
import { Label } from '@/components/ui/label';
import { QuickTooltip } from '@/components/ui/quick-tooltip';
import { Switch } from '@/components/ui/switch';

/** Give narrow pinned cells a natural break before the domain. */
export function SettingsEmailAddress({ email }: { email: string }) {
  const at = email.lastIndexOf('@');
  if (at < 1) return email;
  return <>{email.slice(0, at)}<wbr />{email.slice(at)}</>;
}

interface RowProps {
  label: string;
  htmlFor?: string;
  description?: ReactNode;
  hint?: string;
  suffix?: ReactNode;
  inline?: boolean;
  children: ReactNode;
  className?: string;
}

/** Rows respond to the width of the form, including when a preview sits beside it. */
export function SettingsRow({ label, htmlFor, description, hint, suffix, inline, className, children }: RowProps) {
  const title = 'text-sm leading-5 font-medium text-quiet-text-primary wrap-anywhere';
  return (
    <div className={cn(
      'min-w-0 items-center py-2.5',
      inline ? 'flex justify-between gap-4 py-3.5' : 'grid gap-1 @min-[26rem]:grid-cols-[42%_minmax(0,1fr)] @min-[26rem]:gap-5',
      className,
    )}>
      <div className="min-w-0">
        <div className="flex items-center gap-1">
          {htmlFor ? <Label className={title} htmlFor={htmlFor}>{label}</Label> : <span className={title}>{label}</span>}
          {suffix}
          {hint && (
            <QuickTooltip label={hint}>
              <button type="button" aria-label={`About ${label.toLowerCase()}`} className="inline-flex size-5 shrink-0 items-center justify-center rounded-sm text-quiet-text-tertiary hover:text-quiet-text-primary focus-visible:outline-2 focus-visible:outline-ring">
                <InformationCircleIcon className="size-3.5" />
              </button>
            </QuickTooltip>
          )}
        </div>
        {description && <div id={htmlFor ? `${htmlFor}-description` : undefined} className="mt-1 wrap-anywhere text-xs leading-relaxed text-quiet-text-secondary">{description}</div>}
      </div>
      <div className={inline ? 'flex shrink-0 items-center' : 'min-w-0'}>{children}</div>
    </div>
  );
}

export function SettingsSwitch({
  label, hint, suffix, description, id, className, ...props
}: Pick<RowProps, 'label' | 'hint' | 'suffix' | 'description' | 'className'> & ComponentProps<typeof Switch>) {
  const generated = useId();
  const controlId = id ?? generated;
  return (
    <SettingsRow label={label} description={description} hint={hint} suffix={suffix} htmlFor={controlId} inline className={className}>
      <Switch id={controlId} aria-describedby={description ? `${controlId}-description` : undefined} {...props} />
    </SettingsRow>
  );
}

export function SettingsSubheading({ children }: { children: ReactNode }) {
  return <h3 className="mt-2 border-t border-quiet-divider-strong pt-4 text-sm font-semibold text-quiet-text-primary first:mt-0 first:border-none first:pt-3">{children}</h3>;
}
