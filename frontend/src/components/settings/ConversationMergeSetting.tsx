import { SettingsGroup } from "./SettingsSection";
import { SettingsSwitch } from "./SettingsFields";
import {
  useChatSettings,
  useUpdateChatSettings,
} from "@/hooks/queries/useSupport";
import { useWorkspaceAccess } from "@/hooks/queries/useSession";
export function ConversationMergeSetting({
  workspaceId,
}: {
  workspaceId: string;
}) {
  const { data } = useChatSettings(workspaceId);
  const { data: access } = useWorkspaceAccess(workspaceId);
  const update = useUpdateChatSettings(workspaceId);
  if (!access?.permissions.includes("support.admin")) return null;
  return (
    <SettingsGroup title="Conversation merging">
        <SettingsSwitch
          label="Allow merging conversations from different customers"
          description="Customers will share new replies. Earlier histories stay private."
          id="cross-customer-merge"
          checked={data?.settings.allow_cross_customer_merge ?? false}
          disabled={!data || update.isPending}
          onCheckedChange={(checked) =>
            update.mutate({ allow_cross_customer_merge: checked })
          }
        />
    </SettingsGroup>
  );
}
