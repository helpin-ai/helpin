import { useRef, useState, type ReactNode } from 'react';
import { Image01Icon, type IconComponent } from '@/lib/icons';
import { cn } from '@/lib/utils';
import { COLOR_SCHEME_OPTIONS } from './chat-widget/constants';
import { SettingsRow } from './SettingsFields';

export function SettingsImage({
  label, description, url, accept, onFile, onRemove, disabled, busy, fallback, background, allowDrop,
}: {
  label: string;
  description: string;
  url?: string;
  accept: string;
  onFile: (file: File) => void;
  onRemove: () => void;
  disabled?: boolean;
  busy?: boolean;
  fallback?: ReactNode;
  background?: 'light' | 'dark';
  allowDrop?: boolean;
}) {
  const input = useRef<HTMLInputElement>(null);
  const [dragging, setDragging] = useState(false);
  const action = url ? 'Replace' : 'Upload';
  return (
    <SettingsRow label={label} description={description}>
      <div
        className={cn('flex flex-wrap items-center gap-3 py-0.5', dragging && 'rounded-lg outline-2 outline-quiet-field')}
        onDragOver={allowDrop ? event => {
          event.preventDefault();
          if (!busy && !disabled) setDragging(true);
        } : undefined}
        onDragLeave={() => setDragging(false)}
        onDrop={allowDrop ? event => {
          event.preventDefault();
          setDragging(false);
          const file = event.dataTransfer.files[0];
          if (file && !disabled && !busy) onFile(file);
        } : undefined}
      >
        <button type="button" disabled={disabled || busy} aria-label={disabled ? label : `${action} ${label.toLowerCase()}`}
          onClick={() => input.current?.click()}
          className="flex items-center gap-3 rounded-sm text-sm font-medium underline-offset-4 enabled:hover:underline focus-visible:outline-2 focus-visible:outline-ring">
          <span className={cn('grid size-10 shrink-0 place-items-center overflow-hidden rounded-lg border border-border bg-quiet-row-hover text-quiet-text-tertiary',
            !url && !fallback && 'border-dashed', background === 'dark' && 'bg-zinc-900 text-zinc-300', background === 'light' && 'bg-white text-zinc-600')}>
            {url ? <img src={url} alt={label} className="size-full object-contain" /> : fallback ?? <Image01Icon className="size-[18px]" />}
          </span>
          {!disabled && (busy ? 'Uploading…' : url ? 'Replace' : label === 'Favicon' ? 'Upload favicon' : 'Upload logo')}
        </button>
        {url && !disabled && (
          <button type="button" aria-label={`Remove ${label.toLowerCase()}`} disabled={busy} onClick={onRemove}
            className="rounded-sm text-xs font-medium text-quiet-text-secondary hover:text-quiet-danger-action focus-visible:outline-2 focus-visible:outline-ring">
            Remove
          </button>
        )}
        <input hidden ref={input} type="file" accept={accept} disabled={disabled || busy} onChange={event => {
          const file = event.target.files?.[0];
          event.target.value = '';
          if (file) onFile(file);
        }} />
      </div>
    </SettingsRow>
  );
}

export function SettingsChoices({ label, options, value, onChange, iconsOnly }: {
  label: string;
  options: { value: string; label: string; icon?: IconComponent }[];
  value: string;
  onChange: (selection: string) => void;
  iconsOnly?: boolean;
}) {
  return (
    <div role="group" aria-label={label} className="flex w-fit max-w-full flex-wrap gap-0.5 rounded-lg bg-quiet-hover p-0.5">
      {options.map(({ value: id, label: text, icon: Icon }) => (
        <button type="button" key={id} onClick={() => onChange(id)} aria-pressed={value === id} aria-label={text} title={iconsOnly ? text : undefined}
          className="flex min-h-7 items-center justify-center gap-1.5 rounded-md px-2.5 text-xs font-medium text-quiet-text-secondary hover:text-quiet-text-primary focus-visible:outline-2 focus-visible:outline-ring aria-pressed:bg-card aria-pressed:text-quiet-text-primary aria-pressed:shadow-xs">
          {Icon && <Icon className={iconsOnly ? 'size-4' : 'size-3.5'} />}
          {!iconsOnly && text}
        </button>
      ))}
    </div>
  );
}

export function ThemeSetting({ value, onChange, description }: { value: string; onChange: (value: string) => void; description?: string }) {
  return (
    <SettingsRow label="Theme" description={description} hint="System follows the visitor’s device. Light or dark keeps the same theme for every visitor.">
      <SettingsChoices label="Theme" value={value} onChange={onChange} options={COLOR_SCHEME_OPTIONS} />
    </SettingsRow>
  );
}

export function BrandingSummary({ color, children }: { color: string; children: ReactNode }) {
  return (
    <span className="flex min-w-0 items-center gap-1.5">
      <span className="size-2.5 shrink-0 rounded-sm border border-black/10" style={{ backgroundColor: color }} />
      <span className="truncate">{children}</span>
    </span>
  );
}
