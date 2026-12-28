import { useChatSettings, useUpdateCustomerPortalSettings } from '@/hooks/queries/useSupport';

/** Both surfaces control the same setting. This saves independently of the help center form. */
export function useHelpAssistantSetting(workspaceId: string) {
  const settings = useChatSettings(workspaceId);
  const update = useUpdateCustomerPortalSettings(workspaceId);
  const enabled = update.isPending ? update.variables?.help_assistant_enabled : settings.data?.settings.help_assistant_enabled;
  return {
    enabled: enabled === true,
    ready: Boolean(settings.data),
    pending: update.isPending,
    onChange: (checked: boolean) => update.mutate({ help_assistant_enabled: checked }),
  };
}
