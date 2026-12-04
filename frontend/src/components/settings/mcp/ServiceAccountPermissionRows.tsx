import { useState } from 'react';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import type { PermissionGroup } from './serviceAccountPermissions';

function PermissionLabel({ scope, label, hint }: { scope: string; label: string; hint: string }) {
  const [open, setOpen] = useState(false);
  if (!hint) return <Label htmlFor={scope}>{label}</Label>;
  return (
    <Tooltip open={open} onOpenChange={setOpen}>
      <TooltipTrigger asChild>
        <button type="button" id={scope + '-label'} aria-describedby={scope + '-hint'}
          onClick={event => { event.preventDefault(); setOpen(true); }} className="text-left text-sm font-medium underline decoration-dotted decoration-muted-foreground/50 underline-offset-4">
          {label}
        </button>
      </TooltipTrigger>
      <TooltipContent>{hint}</TooltipContent>
      <span className="sr-only" id={scope + '-hint'}>{hint}</span>
    </Tooltip>
  );
}

type Props = {
  groups: PermissionGroup[];
  scopes: string[];
  onChange?: (group: PermissionGroup, scope: string, checked: boolean) => void;
};

export function ServiceAccountPermissionRows({ groups, scopes, onChange }: Props) {
  return (
    <section aria-label="Product access">
      <h3 className="pb-2 font-medium">Product access</h3>
      {groups.map(group => (
        <div key={group.toolset} role="group" aria-labelledby={'area-' + group.toolset} className="grid gap-2 border-t py-3 sm:grid-cols-2 sm:gap-6">
          <h4 id={'area-' + group.toolset} className="font-medium">{group.label}</h4>
          <div className="space-y-1">
            {group.permissions.map(({ scope, label, hint, restriction }) => {
              const checked = scopes.includes(scope);
              const help = [hint, restriction].filter(Boolean).join(' ');
              return (
                <div key={scope} className="flex min-h-7 items-center justify-between gap-3">
                  <PermissionLabel scope={scope} label={label} hint={help} />
                  <Switch id={scope} checked={checked} disabled={!onChange || Boolean(restriction && !checked)}
                    aria-label={label} aria-describedby={help ? scope + '-hint' : undefined}
                    onCheckedChange={value => onChange?.(group, scope, value)} />
                </div>
              );
            })}
          </div>
        </div>
      ))}
    </section>
  );
}
