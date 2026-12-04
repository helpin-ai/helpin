import { Badge } from '@/components/ui/badge';
import { QuickTooltip } from '@/components/ui/quick-tooltip';
import type { serviceAccountStatus } from './serviceAccountStatus';

type Status = ReturnType<typeof serviceAccountStatus>;

const statusColors: Record<Status['label'], string> = {
  Active: 'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300',
  Paused: 'border-amber-500/30 bg-amber-500/10 text-amber-800 dark:text-amber-300',
  Expired: 'border-slate-500/30 bg-slate-500/10 text-slate-700 dark:text-slate-300',
  Revoked: 'border-rose-500/30 bg-rose-500/10 text-rose-700 dark:text-rose-300',
};

export function ServiceAccountStatusBadge({ status }: { status: Status }) {
  return (
    <QuickTooltip label={status.hint}>
      <Badge tabIndex={0} variant="outline" className={statusColors[status.label]}>
        {status.label}
      </Badge>
    </QuickTooltip>
  );
}
