import type { WorkspaceModule } from './types';

export function emailDeliveryAccess(permissions?: ReadonlySet<string>, modules?: readonly WorkspaceModule[]) {
  const support = !!permissions?.has('support.admin') && !!modules?.includes('support');
  const crm = !!permissions?.has('crm.admin') && !!modules?.includes('crm');
  return { support, crm };
}
