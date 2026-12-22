import { useQuery } from '@tanstack/react-query';
import { deliveryKey, query } from '@/components/support/emailDeliveryState';
import type { EmailHealthDetails } from '@/components/support/emailHealth';
import { api } from '@/lib/api';
import { unwrapRequired } from '@/lib/queryUtils';
import { useAuthStore } from '@/stores/authStore';

export type EmailDeliverySource = 'support' | 'crm';
export type EmailDeliveryFilter = {
  source: 'all' | EmailDeliverySource;
  tab: 'blocks' | 'recent';
  period: 'day' | 'week';
  offset: number;
  search: string;
};

type Address = { address: string; at?: string };
export type DeliveryRecord = Address &
  (
    | { source: 'support'; reason: string; conversation_id: string; subject?: string; version: string }
    | { source: 'crm'; reason: 'unsubscribed' }
  );

export type WorkspaceEmailDelivery = {
  support: boolean;
  crm: boolean;
  health?: EmailHealthDetails;
  active: number;
  recent: number;
  total: number;
  offset: number;
  rows: DeliveryRecord[];
};

// Use the same invalidation prefix as conversation and contact recovery.
// Searches can contain recipient addresses, so keep them out of the URL.
export function useWorkspaceEmailDelivery(workspaceId: string, filter: EmailDeliveryFilter) {
  const user = useAuthStore((s) => s.user?.id);
  return useQuery({
    queryKey: [...deliveryKey(workspaceId), user, 'settings', filter],
    queryFn: async () =>
      unwrapRequired(
        await api.post<WorkspaceEmailDelivery>(
          '/settings/email-delivery/search' + query(workspaceId),
          filter,
        ),
        'Email delivery',
      ),
    enabled: !!user && !!workspaceId,
    retry: false,
    gcTime: 0,
    staleTime: 5000,
    refetchInterval: 60_000,
  });
}
