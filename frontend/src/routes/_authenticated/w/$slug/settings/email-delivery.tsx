import { createFileRoute } from '@tanstack/react-router';
import { EmailDeliveryTab } from '@/components/settings/EmailDeliveryTab';
import { QuietPageHeader } from '@/components/design-system/quiet';
import { emailDeliveryAccess } from '@/lib/emailDeliveryAccess';
import { SettingsPageFrame } from '@/pages/settings/SettingsPageFrame';
import { SettingsRouteViewport } from '@/pages/settings/SettingsRouteViewport';

export const Route = createFileRoute('/_authenticated/w/$slug/settings/email-delivery')({
  component: EmailDeliveryRoute,
  validateSearch: (search: Record<string, unknown>): { type?: 'support' | 'crm' } => ({
    type: search.type === 'support' || search.type === 'crm' ? search.type : undefined,
  }),
});

function EmailDeliveryRoute() {
  const { type } = Route.useSearch();
  return (
    <SettingsRouteViewport>
      <SettingsPageFrame section="email-delivery" hideHeader>
        {({ workspaceId, currentWorkspaceSlug, permissions, access }) => {
          if (!access) return <p role="status">Checking access…</p>;
          const { support, crm } = emailDeliveryAccess(permissions.permissionSet, permissions.modules);
          if (!support && !crm)
            return <p role="alert">You don’t have permission to review email delivery.</p>;
          const description = support
            ? crm
              ? 'Review Support email blocks and bounces, and see who opted out of CRM sequences.'
              : 'Review blocked addresses and recent bounces for Support email.'
            : 'See who opted out of CRM email sequences.';
          return (
            <>
              <QuietPageHeader title="Email delivery" description={description} />
              <EmailDeliveryTab
                key={[workspaceId, access.membership?.id, support, crm, type].join('-')}
                workspaceId={workspaceId}
                slug={currentWorkspaceSlug}
                support={support}
                crm={crm}
                initialSource={support && crm ? type : undefined}
              />
            </>
          );
        }}
      </SettingsPageFrame>
    </SettingsRouteViewport>
  );
}
