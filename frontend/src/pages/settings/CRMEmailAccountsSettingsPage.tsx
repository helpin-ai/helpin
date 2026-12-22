import { CRMEmailSettingsTab } from '@/components/settings';
import { QuietTextAction } from '@/components/design-system/quiet';
import { SettingsPageFrame } from './SettingsPageFrame';

export function CRMEmailAccountsSettingsPage() {
  return (
    <SettingsPageFrame section="crm-email" headerAction={({ currentWorkspaceSlug, permissions }) => (
      <div className="flex items-center gap-5">
        {permissions.has('crm.admin') && (
          <QuietTextAction asChild><a href={`/w/${encodeURIComponent(currentWorkspaceSlug)}/settings/email-delivery?type=crm`}>Email delivery</a></QuietTextAction>
        )}
        <QuietTextAction asChild><a href={`/w/${currentWorkspaceSlug}/crm/emails`}>Back to Email</a></QuietTextAction>
      </div>
    )}>
      {({ workspaceId }) => <CRMEmailSettingsTab workspaceId={workspaceId} />}
    </SettingsPageFrame>
  );
}
