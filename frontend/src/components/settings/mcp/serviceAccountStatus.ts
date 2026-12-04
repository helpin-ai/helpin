import type { MCPDashboard, MCPServicePrincipal, MCPServiceToken } from '@/lib/mcpTypes';

export function serviceAccountRestriction(dashboard: MCPDashboard) {
  if (!dashboard.platform_enabled) return 'API and MCP access is off on this deployment.';
  if (dashboard.service_tokens_enabled === false) return 'Service account tokens are off on this deployment.';
  if (!dashboard.can_use_mcp) return 'Turn on “Allow AI tools and automations” under Permissions.';
  if (!dashboard.policy.service_accounts_enabled) return 'Turn on “Allow service accounts” under Permissions.';
}

type AccessStatus = {
  label: 'Active' | 'Paused' | 'Expired' | 'Revoked';
  hint: string;
};

export function serviceAccountStatus(
  principal: MCPServicePrincipal, restriction: string | undefined, now: number, token?: MCPServiceToken,
): AccessStatus {
  if (principal.status === 'revoked') return { label: 'Revoked', hint: 'This account was revoked. Its tokens no longer work.' };
  if (token?.revoked_at) return { label: 'Revoked', hint: 'This token was permanently revoked.' };
  if (principal.expires_at && Date.parse(principal.expires_at) <= now) {
    return { label: 'Expired', hint: 'This account expired. Its tokens no longer work.' };
  }
  if (token?.expires_at && Date.parse(token.expires_at) <= now) {
    return { label: 'Expired', hint: 'This token reached its expiration date.' };
  }
  if (restriction) return { label: 'Paused', hint: restriction };
  return { label: 'Active', hint: token ? 'Ready to use.' : 'Ready to use with a valid token.' };
}
