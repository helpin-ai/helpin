import { createContext, useContext } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { unwrap } from '@/lib/queryUtils';
import { useAuthStore } from '@/stores/authStore';

type DeliveryEvent = {
  id: string;
  kind: string;
  at: string;
  reason?: string;
  // Network diagnostics only. Visible activity uses the generic reason.
  bounce_details?: { type?: string; description?: string; details?: string };
  actor?: string;
  address?: string;
  conversation_id?: string;
  source?: string;
};
export type EmailAddressState = {
  address: string;
  version: string;
  blocked: boolean;
  skipped?: boolean;
  at?: string;
  reason?: string;
  bounce_count: number;
  history?: DeliveryEvent[];
  admin_only: boolean;
  can_unblock: boolean;
  unblock_disabled_reason?:
    | 'repeat_limit'
    | 'admin_required'
    | 'edit_required'
    | 'unsubscribed'
    | 'spam'
    | 'unconfirmed_recipient'
    | 'manual'
    | 'reserved_domain'
    | 'complaint'
    | 'inactive'
    | 'unverified'
    | 'not_configured';
};
export type EmailRecipient = {
  address: string;
  role: string;
  status: string;
  attempt: string;
  can_resend: boolean;
};
export type MessageActivity = { recipients: EmailRecipient[]; history: DeliveryEvent[] };
export type DeliveryView = {
  addresses: Record<string, EmailAddressState>;
  sample_conversation?: boolean;
  audience?: string;
  unsent?: Record<
    string,
    { can_send: boolean; checking: boolean; blocked?: string[]; recipients?: string[] }
  >;
  messages?: Record<string, MessageActivity>;
};
export type DeliveryScope = { workspaceId: string; id: string; crm?: boolean };
export const path = ({ id, crm }: DeliveryScope) =>
  crm ? `/crm/contacts/${id}` : `/support/inbox/conversations/${id}`;
export const query = (ws: string) => '?workspace_id=' + encodeURIComponent(ws);
export const deliveryKey = (ws: string) => ['email-delivery', ws] as const;
export function useEmailDeliveryQuery(scope: DeliveryScope) {
  const user = useAuthStore((s) => s.user?.id);
  return useQuery({
    queryKey: [...deliveryKey(scope.workspaceId), user, path(scope)],
    queryFn: async () =>
      unwrap(await api.get<DeliveryView>(path(scope) + '/email-delivery' + query(scope.workspaceId))),
    enabled: !!scope.id && !!scope.workspaceId && !!user,
    staleTime: 5000,
    retry: false,
    gcTime: 0,
    refetchInterval: 30000,
  });
}

export function useEmailDelivery(scope: DeliveryScope) {
  const result = useEmailDeliveryQuery(scope);
  return result.isError ? undefined : result.data;
}
export const Context = createContext<DeliveryView | undefined>(undefined);
export const useThreadDelivery = () => useContext(Context);
export const lookupAddress = (view: DeliveryView | undefined, address?: string | null) =>
  view?.addresses?.[address?.trim().toLowerCase() ?? ''];
const reasons: Record<string, string> = {
  reserved_domain: 'Helpin doesn’t email sample addresses',
  hard_bounce: 'Hard bounce',
  soft_bounce: 'Temporary delivery failure',
  complaint: 'An email was reported as spam',
  inactive: 'Postmark blocked delivery to this address',
  manual: 'Delivery was turned off manually',
  legacy: 'Reason unavailable',
};
export const deliveryReason = (reason?: string) => reasons[reason ?? ''] ?? 'Reason unavailable';

export class DeliveryCheckError extends Error {
  readonly code: string;

  constructor(message: string, code: string) {
    super(message);
    this.code = code;
  }
}

export async function unblockEmail(
  scope: DeliveryScope,
  state: EmailAddressState,
  key: string,
  verified: boolean,
) {
  const result = await api.post(
    path(scope) +
      '/email-blocks/' +
      encodeURIComponent(state.version) +
      '/unblock' +
      query(scope.workspaceId),
    {
      idempotency_key: key,
      address: state.address,
      verified,
    },
  );
  if (
    result.error &&
    (result.code === 'email_provider_suppressed' ||
      result.code === 'email_provider_check_failed' ||
      result.code === 'postmark_manual_block' ||
      result.code === 'postmark_spam_complaint')
  ) {
    throw new DeliveryCheckError(result.error, result.code);
  }
  return unwrap(result);
}
