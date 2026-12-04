import { Badge } from '@/components/ui/badge';
import { QuickTooltip } from '@/components/ui/quick-tooltip';
import type { serviceAccountStatus } from './serviceAccountStatus';

export function ServiceAccountStatusBadge({ status }: { status: ReturnType<typeof serviceAccountStatus> }) {
  return (
    <QuickTooltip label={status.hint}>
      <Badge tabIndex={0} variant={status.label === 'Active' ? 'secondary' : 'outline'}>
        {status.label}
      </Badge>
    </QuickTooltip>
  );
}
