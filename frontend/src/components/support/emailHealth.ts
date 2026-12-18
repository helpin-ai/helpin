import { createContext, useContext } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { unwrap } from '@/lib/queryUtils';
import { useAuthStore } from '@/stores/authStore';

type EmailStatus = { paused: boolean; can_review: boolean };
export type EmailHealthDetails = EmailStatus & {
  organization?: boolean;
  pause_reason?: 'burst' | 'rate';
  paused_at?: string;
  status: 'healthy' | 'warning' | 'paused';
  metrics: { sent: number; bounced: number; burst: number; since: string };
  bounces?: { id: string; address: string; conversation_id: string; occurred_at: string; reason: string }[];
  more?: boolean;
};

export const EmailPauseContext = createContext(false);
export const useEmailPaused = () => useContext(EmailPauseContext);

export function useEmailHealth(workspaceId: string, page?: number) {
  const user = useAuthStore((s) => s.user?.id);
  const details = page !== undefined;
  const url =
    '/support/inbox/email-health' +
    (details ? '/details' : '') +
    '?workspace_id=' +
    encodeURIComponent(workspaceId) +
    (details ? '&offset=' + page * 50 : '');
  return useQuery({
    queryKey: ['support', workspaceId, 'email-health', user, page ?? 'status'],
    queryFn: async () => unwrap(await api.get<EmailStatus | EmailHealthDetails>(url)),
    enabled: !!workspaceId && !!user,
    staleTime: 5000,
    gcTime: 0,
    refetchInterval: 30000,
    retry: 1,
  });
}
