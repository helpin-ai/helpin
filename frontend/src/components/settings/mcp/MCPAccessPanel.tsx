import { useMemo, useState, type ReactNode } from 'react';
import { formatDistance } from 'date-fns';
import { toast } from 'sonner';
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from '@/components/ui/card';
import { Checkbox } from '@/components/ui/checkbox';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { QuickTooltip } from '@/components/ui/quick-tooltip';
import { Skeleton } from '@/components/ui/skeleton';
import { Switch } from '@/components/ui/switch';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Textarea } from '@/components/ui/textarea';
import { ArrowDown01Icon, ArrowRight01Icon, Copy01Icon, Delete01Icon, InformationCircleIcon, Key01Icon, Loading01Icon, LockIcon } from '@/lib/icons';
import { useConfirm } from '@/components/ui/confirm-dialog';
import {
  useCreateMCPServicePrincipal,
  useMCPActivity,
  useMCPDashboard,
  useRevokeMCPConnection,
  useRevokeMCPWorkspaceAccess,
  useRevokeMCPServicePrincipal,
  useRotateMCPServiceToken,
  useUpdateMCPPolicy,
  useUpdateMCPServiceAccess,
} from '@/hooks/queries/useMCP';
import type {
  CreateMCPServicePrincipalRequest,
  MCPAuditEvent,
  MCPConnection,
  MCPDashboard,
  MCPServicePrincipal,
  MCPServiceTokenSecret,
  UpdateMCPPolicyRequest,
} from '@/lib/mcpTypes';
import { canServiceAccountReply, ensureMCPWriteScopes, hasMCPWriteGrant, hasMCPWriteScope, isMCPWriteScope, MCP_SUPPORT_REPLY_SCOPE, serviceAccountScopes, serviceAccountWriteScopes } from '@/lib/mcpPolicy';
import { useNow } from '@/hooks/useNow';
import { cn } from '@/lib/utils';
import { LINEAR_CARD_CLASS } from '@/components/settings/settingsConstants';

type MCPAccessPanelProps = {
  workspaceId: string;
  workspaceName: string;
};

const TOOLSET_LABELS: Record<string, string> = {
  context: 'Workspace context',
  pm: 'Projects & tasks',
  docs: 'Docs',
  crm: 'CRM',
  support: 'Support',
  agents: 'Helpin agents',
};

const SCOPE_LABELS: Record<string, string> = {
  'helpin.context.read': 'Read workspace context',
  'helpin.pm.read': 'Read project work',
  'helpin.pm.write': 'Create and update project work',
  'helpin.docs.read': 'Read documents',
  'helpin.docs.write': 'Create and update documents',
  'helpin.docs.publish': 'Publish and unpublish Help Center articles',
  'helpin.crm.read': 'Read CRM records',
  'helpin.crm.write': 'Create and update CRM records, including bulk import and notes',
  'helpin.support.read': 'Read support conversations',
  'helpin.support.write': 'Organize support conversations and add internal notes (never sends replies)',
  'helpin.support.reply': 'Send replies and start conversations with customers',
  'helpin.agents.read': 'Read agents and runs',
  'helpin.agents.run': 'Start and cancel agent runs',
};

export function MCPAccessPanel({ workspaceId, workspaceName }: MCPAccessPanelProps) {
  return <InboundMCPAccessPanel workspaceId={workspaceId} workspaceName={workspaceName} />;
}

function InboundMCPAccessPanel({ workspaceId, workspaceName }: MCPAccessPanelProps) {
  const [tab, setTab] = useState('setup');
  const dashboardQuery = useMCPDashboard(workspaceId, tab === 'service-accounts');
  const dashboard = dashboardQuery.data;
  const activityQuery = useMCPActivity(workspaceId, tab === 'activity' && Boolean(dashboard?.can_view_activity));

  if (dashboardQuery.isLoading) {
    return <MCPSettingsSkeleton />;
  }
  if (!dashboard) {
    return (
      <Alert variant="destructive">
        <AlertTitle>Could not load MCP settings</AlertTitle>
        <AlertDescription>{dashboardQuery.error?.message ?? 'Try refreshing the page.'}</AlertDescription>
      </Alert>
    );
  }

  return (
    <div className="space-y-4">
      {!dashboard.platform_enabled ? (
        <Alert>
          <AlertTitle>AI tool connections are not available in this environment</AlertTitle>
          <AlertDescription>The platform rollout switch is off. Existing connections can still be reviewed and revoked.</AlertDescription>
        </Alert>
      ) : !dashboard.policy.enabled ? (
        <Alert>
          <AlertTitle>Connections to AI tools are turned off</AlertTitle>
          <AlertDescription>
            {dashboard.can_manage
              ? 'Turn on AI tool access in the Permissions tab before connecting Claude, ChatGPT, Cursor, VS Code, or another MCP-compatible tool. Helpin roles and workspace permissions still apply.'
              : 'A workspace manager must turn on AI tool access before you can connect Claude, ChatGPT, Cursor, VS Code, or another MCP-compatible tool.'}
          </AlertDescription>
        </Alert>
      ) : null}

      <Tabs value={tab} onValueChange={(next) => {
        setTab(next);
        if (next === 'service-accounts') void dashboardQuery.refetch();
      }}>
        <TabsList variant="line" className="max-w-full overflow-x-auto">
          <TabsTrigger value="setup">Setup</TabsTrigger>
          <TabsTrigger value="connections">Connections</TabsTrigger>
          {dashboard.can_manage ? <TabsTrigger value="service-accounts">Service accounts</TabsTrigger> : null}
          {dashboard.can_view_activity ? <TabsTrigger value="activity">Activity</TabsTrigger> : null}
          {dashboard.can_manage ? <TabsTrigger value="policy">Permissions</TabsTrigger> : null}
        </TabsList>

        <TabsContent value="setup" className="mt-4">
          <MCPSetup dashboard={dashboard} workspaceName={workspaceName} onManagePermissions={dashboard.can_manage ? () => setTab('policy') : undefined} />
        </TabsContent>
        <TabsContent value="connections" className="mt-4">
          <MCPConnections workspaceId={workspaceId} workspaceName={workspaceName} dashboard={dashboard} refreshing={dashboardQuery.isFetching} onRefresh={async () => {
            const result = await dashboardQuery.refetch();
            if (result.isError) toast.error(result.error.message);
          }} />
        </TabsContent>
        {dashboard.can_manage ? (
          <TabsContent value="service-accounts" className="mt-4">
            <MCPServiceAccounts workspaceId={workspaceId} dashboard={dashboard} />
          </TabsContent>
        ) : null}
        {dashboard.can_view_activity ? (
          <TabsContent value="activity" className="mt-4">
            {activityQuery.isError && !activityQuery.data ? (
              <Alert variant="destructive"><AlertTitle>Could not load activity</AlertTitle><AlertDescription>{activityQuery.error.message}</AlertDescription></Alert>
            ) : <MCPActivity dashboard={dashboard} events={activityQuery.data ?? []} loading={activityQuery.isLoading} />}
          </TabsContent>
        ) : null}
        {dashboard.can_manage ? (
          <TabsContent value="policy" className="mt-4">
            <MCPPolicyEditor key={dashboard.policy.updated_at ?? 'default'} workspaceId={workspaceId} dashboard={dashboard} />
          </TabsContent>
        ) : null}
      </Tabs>
    </div>
  );
}

const SETTINGS_TABLE_CLASS = '[&_tr>:first-child]:pl-0 [&_tr>:last-child]:pr-0 [&_tr>:last-child]:text-right';

const GREEN_BADGE_CLASS = 'border-emerald-200/70 bg-emerald-50 text-emerald-700 dark:border-emerald-900/60 dark:bg-emerald-950/30 dark:text-emerald-300';

function MCPSetup({ dashboard, workspaceName, onManagePermissions }: { dashboard: MCPDashboard; workspaceName: string; onManagePermissions?: () => void }) {
  const [showJson, setShowJson] = useState(false);
  const copy = async (value: string, label: string) => {
    try {
      await navigator.clipboard.writeText(value);
      toast.success(label);
    } catch {
      toast.error('Clipboard unavailable. Select the text and copy it manually.');
    }
  };
  const json = JSON.stringify({ mcpServers: { helpin: { url: dashboard.mcp_url } } }, null, 2);
  const { policy } = dashboard;
  const allowsWrites = !policy.enforce_read_only && hasMCPWriteGrant(policy.allowed_scopes, policy.allowed_toolsets);

  const contextAllowed = policy.allowed_toolsets.includes('context')
    && policy.allowed_scopes.includes('helpin.context.read');
  const checkPrompt = 'Run the Helpin get_current_context tool and show me the workspace name, workspace link, and access granted to this connection.';
  return (
    <div className="space-y-3">
      {dashboard.connections.length === 0 ? (
        <p className="text-sm text-muted-foreground">No connected apps yet.</p>
      ) : null}
      <div className="grid gap-4 lg:grid-cols-[minmax(0,1.5fr)_minmax(280px,1fr)]">
        <Card className={LINEAR_CARD_CLASS}>
          <CardHeader>
            <CardTitle className="text-base">Connect an app</CardTitle>
            <CardDescription>Use an app that supports remote MCP over HTTP and OAuth sign-in, such as Claude or ChatGPT.</CardDescription>
          </CardHeader>
          <CardContent className="space-y-5">
            <div className="space-y-2">
              <Label htmlFor="mcp-url">Connection URL <span className="font-normal text-muted-foreground">(MCP)</span></Label>
              <div className="flex gap-2">
                <Input
                  id="mcp-url"
                  value={dashboard.mcp_url}
                  readOnly
                  className="cursor-pointer font-mono text-xs"
                  title="Click to copy"
                  onClick={() => void copy(dashboard.mcp_url, 'Copied')}
                />
                <Button type="button" variant="outline" size="icon" onClick={() => void copy(dashboard.mcp_url, 'Copied')}>
                  <Copy01Icon className="h-4 w-4" />
                  <span className="sr-only">Copy connection URL</span>
                </Button>
              </div>
            </div>
            <div className="space-y-2">
              <div className="flex items-center justify-between gap-3">
                <div>
                  <Label>Manual configuration</Label>
                  <p className="mt-0.5 text-xs text-muted-foreground">Example for apps that use <code>mcpServers</code> in a JSON configuration file.</p>
                </div>
                <div className="flex items-center gap-1">
                  {showJson ? (
                    <Button type="button" variant="ghost" size="sm" onClick={() => void copy(json, 'Configuration copied')}>
                      <Copy01Icon className="mr-1.5 h-3.5 w-3.5" /> Copy
                    </Button>
                  ) : null}
                  <Button type="button" variant="ghost" size="sm" onClick={() => setShowJson((value) => !value)}>
                    {showJson ? <ArrowDown01Icon className="mr-1.5 h-3.5 w-3.5" /> : <ArrowRight01Icon className="mr-1.5 h-3.5 w-3.5" />}
                    {showJson ? 'Hide JSON config' : 'Show JSON config'}
                  </Button>
                </div>
              </div>
              {showJson ? (
                <pre className="overflow-x-auto rounded-lg border bg-muted/40 p-3 font-mono text-xs leading-5">{json}</pre>
              ) : null}
            </div>
            <ol className="list-decimal space-y-2 pl-5 text-sm text-muted-foreground marker:font-medium marker:text-foreground">
              <li>In the app’s MCP settings, add the connection URL above.</li>
              <li>When prompted, sign in to Helpin and choose the workspace to connect.</li>
              <li>Review the permissions the app requests. For view-only access, choose <strong className="font-medium">Read-only connection</strong>. Select <strong className="font-medium">Authorize</strong> to connect.</li>
            </ol>
            <p className="text-sm text-muted-foreground">To add permissions later, reconnect Helpin from the app. To revoke access, open the Connections tab.</p>
            {dashboard.can_use_mcp && (
              <div className="space-y-2 border-t pt-4 text-sm">
                <h3 className="font-medium">Check the connection</h3>
                {contextAllowed ? (
                  <>
                    <p className="text-muted-foreground">Run this prompt in the connected tool. Check that the returned workspace matches {workspaceName || 'this workspace'}. On the Connections tab, refresh and hover over the status pill to see when the check succeeded.</p>
                    <div className="flex items-start gap-2">
                      <Textarea
                        aria-label="Connection check prompt"
                        value={checkPrompt}
                        readOnly
                        className="min-h-9 min-w-0 cursor-pointer rounded-3xl py-2 font-mono text-xs"
                        title="Click to copy"
                        onClick={() => void copy(checkPrompt, 'Check prompt copied')}
                      />
                      <Button type="button" variant="outline" size="icon" onClick={() => void copy(checkPrompt, 'Check prompt copied')}>
                        <Copy01Icon className="h-4 w-4" />
                        <span className="sr-only">Copy check prompt</span>
                      </Button>
                    </div>
                    <p className="text-xs text-muted-foreground">If <code>get_current_context</code> is missing, reconnect Helpin from your app and select <strong className="font-medium">Read workspace context</strong>.</p>
                  </>
                ) : (
                  <p className="text-muted-foreground">Workspace permissions exclude the context check. Test this connection with a read tool available in your client.</p>
                )}
              </div>
            )}
          </CardContent>
        </Card>

        <Card className={LINEAR_CARD_CLASS}>
          <CardHeader className="pb-3">
            <CardTitle className="flex items-center gap-1.5 text-base">
              <LockIcon className="h-4 w-4 text-muted-foreground" />
              Workspace permissions
            </CardTitle>
            <CardDescription>Apps can request the access listed here. Each connection is limited to the permissions you approve and your role in {workspaceName || 'this workspace'}.</CardDescription>
          </CardHeader>
          <CardContent className="space-y-2.5">
            <div className="flex items-center justify-between text-sm">
              <span className="text-muted-foreground">Status</span>
              <Badge variant={dashboard.can_use_mcp ? 'secondary' : 'outline'}>{dashboard.can_use_mcp ? 'Enabled' : 'Disabled'}</Badge>
            </div>
            <div className="flex items-center justify-between text-sm">
              <span className="text-muted-foreground">Allowed access</span>
              <Badge variant="outline" className={allowsWrites ? undefined : GREEN_BADGE_CLASS}>
                {allowsWrites ? 'Read & write' : 'Read-only'}
              </Badge>
            </div>
            <div className="flex items-start justify-between gap-3">
              <span className="max-w-[45%] text-sm text-muted-foreground">Allowed product areas</span>
              <div className="flex flex-1 flex-wrap justify-end gap-1.5">
                {dashboard.policy.allowed_toolsets.map((toolset) => (
                  <Badge key={toolset} variant="outline">{TOOLSET_LABELS[toolset] ?? toolset}</Badge>
                ))}
              </div>
            </div>
          </CardContent>
          {onManagePermissions ? (
            <CardFooter className="mt-auto justify-center">
              <Button type="button" variant="secondary" size="sm" onClick={onManagePermissions}>
                Manage permissions
              </Button>
            </CardFooter>
          ) : null}
        </Card>
      </div>
    </div>
  );
}

function RevokeRowButton({ label, disabled, onClick }: { label: string; disabled: boolean; onClick: () => void }) {
  return (
    <QuickTooltip label={label}>
      <Button
        type="button" variant="ghost" size="icon-sm" aria-label={label} disabled={disabled} onClick={onClick}
        className="text-muted-foreground hover:bg-destructive/10 hover:text-destructive focus-visible:text-destructive dark:hover:bg-destructive/20"
      >
        <Delete01Icon aria-hidden="true" className="size-4" />
      </Button>
    </QuickTooltip>
  );
}

function ConnectionStatus({ connection }: { connection: MCPConnection }) {
  const active = connection.status === 'active';
  const checkTime = connection.last_context_check_at;
  const canCheck = active && connection.scopes.includes('helpin.context.read') && connection.toolsets.includes('context');
  const hasTooltip = Boolean(checkTime) || canCheck;
  const badge = (
    <Badge variant="outline" className={active ? GREEN_BADGE_CLASS : undefined} tabIndex={hasTooltip ? 0 : undefined}>
      {active ? 'Active' : 'Revoked'}
    </Badge>
  );
  if (!hasTooltip) return badge;
  return (
    <Tooltip>
      <TooltipTrigger asChild>{badge}</TooltipTrigger>
      <TooltipContent>
        {checkTime ? <span>Workspace checked <UsageTime value={checkTime} /></span> : 'No workspace check recorded'}
      </TooltipContent>
    </Tooltip>
  );
}

function SupportReplyAccess({ grant, canRequestReplies = false }: {
  grant: { toolsets: string[]; can_reply_to_support?: boolean };
  canRequestReplies?: boolean;
}) {
  if (!grant.toolsets.includes('support') || grant.can_reply_to_support === undefined) return null;
  let label = 'Support replies unavailable';
  if (grant.can_reply_to_support) label = 'Support replies allowed';
  else if (canRequestReplies) label = 'Support replies off · Reconnect';
  return <p className="mt-1 text-xs text-muted-foreground">{label}</p>;
}

function MCPConnections({ workspaceId, workspaceName, dashboard, refreshing, onRefresh }: MCPAccessPanelProps & {
  dashboard: MCPDashboard;
  refreshing: boolean;
  onRefresh: () => void;
}) {
  const revoke = useRevokeMCPConnection(workspaceId);
  const revokeWorkspace = useRevokeMCPWorkspaceAccess(workspaceId);
  const confirm = useConfirm();
  const policyAllowsWrites = !dashboard.policy.enforce_read_only
    && hasMCPWriteScope(dashboard.policy.allowed_scopes);
  const policyAllowsReplies = dashboard.platform_enabled && dashboard.policy.enabled
    && !dashboard.policy.enforce_read_only && dashboard.policy.allowed_toolsets.includes('support')
    && dashboard.policy.allowed_scopes.includes(MCP_SUPPORT_REPLY_SCOPE);
  const activeConnectionNeedsReconnect = dashboard.connections.some((connection) => (
    connection.status === 'active'
    && (connection.read_only || !hasMCPWriteScope(connection.scopes))
  ));

  const handleRevoke = async (id: string, name: string) => {
    const accepted = await confirm({
      title: `Revoke ${name}?`,
      description: 'Access and refresh tokens for this connection will stop working immediately.',
      confirmText: 'Revoke connection',
      variant: 'destructive',
    });
    if (!accepted) return;
    try {
      await revoke.mutateAsync(id);
      toast.success('Connection revoked');
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Could not revoke connection');
    }
  };

  const handleRevokeWorkspace = async () => {
    const accepted = await confirm({
      title: 'Revoke all AI tool access?',
      description: 'Every connected tool, sign-in session, service account, and credential in this workspace will stop working immediately.',
      confirmText: 'Revoke all access',
      variant: 'destructive',
    });
    if (!accepted) return;
    try {
      const result = await revokeWorkspace.mutateAsync();
      toast.success(`Revoked ${result.revoked} active ${result.revoked === 1 ? 'identity' : 'identities'}`);
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Could not revoke workspace access');
    }
  };

  return (
    <Card className={LINEAR_CARD_CLASS}>
      <CardHeader>
        <div className="flex items-start justify-between gap-4">
          <div><CardTitle className="text-base">{dashboard.can_manage ? 'Workspace connections' : 'My connections'}</CardTitle><CardDescription>Connections are bound to this workspace. Revocation is immediate.</CardDescription></div>
          <div className="flex items-center gap-2">
            <Button type="button" variant="outline" size="sm" disabled={refreshing} onClick={onRefresh}>
              {refreshing ? 'Refreshing…' : 'Refresh'}
            </Button>
            {dashboard.can_manage && (dashboard.connections.some((item) => item.status === 'active') || dashboard.service_principals.some((item) => item.status === 'active')) ? (
              <Button type="button" variant="secondary" size="sm" className="bg-destructive/10 text-destructive hover:bg-destructive/20 dark:bg-destructive/20 dark:hover:bg-destructive/30" disabled={revokeWorkspace.isPending} onClick={() => void handleRevokeWorkspace()}>Revoke all</Button>
            ) : null}
          </div>
        </div>
      </CardHeader>
      <CardContent>
        {policyAllowsWrites && activeConnectionNeedsReconnect && (
          <div role="note" className="mb-3 flex items-start gap-2 rounded-lg border bg-muted/50 px-3 py-2 text-sm">
            <InformationCircleIcon aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
            <div>
              <p className="font-medium">Give an app write access</p>
              <ol className="mt-1 list-decimal space-y-0.5 pl-5">
                <li>Choose a <strong className="font-medium">Read-only</strong> connection below. Open the listed app’s settings and reconnect Helpin.</li>
                <li>On Helpin’s permission screen, turn off <strong className="font-medium">Read-only connection</strong> and select <strong className="font-medium">Authorize {workspaceName || 'workspace'}</strong>.</li>
              </ol>
            </div>
          </div>
        )}
        {dashboard.connections.length === 0 ? (
          <EmptyState title="No connections yet" description="Add the connection URL to an AI tool to start the secure sign-in flow." />
        ) : (
          <Table className={SETTINGS_TABLE_CLASS}>
            <TableHeader><TableRow><TableHead>Connected app</TableHead><TableHead>Connected by</TableHead><TableHead className="w-56">Access</TableHead><TableHead>Last used</TableHead><TableHead>Status</TableHead><TableHead className="w-16" /></TableRow></TableHeader>
            <TableBody>
              {dashboard.connections.map((connection) => {
                const grantHasWriteScopes = hasMCPWriteScope(connection.scopes);
                const connectionHasWrites = !connection.read_only
                  && grantHasWriteScopes
                  && connection.effective_read_only !== true;
                const accessNote = connectionHasWrites
                  ? null
                  : !policyAllowsWrites
                    ? 'Workspace permissions currently do not allow writes.'
                    : connection.read_only || !grantHasWriteScopes
                      ? 'Reconnect to request write access.'
                      : 'Writes are currently restricted by role, module access, or a platform setting.';
                return (
                  <TableRow key={connection.id}>
                    <TableCell className="font-medium">{connection.client_name}</TableCell>
                    <TableCell>
                      {connection.connected_by_name || 'Unknown member'}
                      <span className="text-muted-foreground"> · <UsageTime value={connection.created_at} showExactTime={false} /></span>
                    </TableCell>
                    <TableCell className="w-56 max-w-56 whitespace-normal">
                      <Badge variant="outline" className={connectionHasWrites ? undefined : GREEN_BADGE_CLASS} title={accessNote ?? undefined}>
                        {connectionHasWrites ? 'Read & write' : 'Read-only'}
                      </Badge>
                      {accessNote && <span className="sr-only">{accessNote}</span>}
                      <div className="mt-1 text-xs text-muted-foreground">
                        {connection.toolsets.map((item) => TOOLSET_LABELS[item] ?? item).join(' · ')}
                      </div>
                      <SupportReplyAccess
                        grant={connection}
                        canRequestReplies={policyAllowsReplies && connection.status === 'active'
                          && (connection.read_only || !connection.scopes.includes(MCP_SUPPORT_REPLY_SCOPE))}
                      />
                    </TableCell>
                    <TableCell className="text-muted-foreground">{connection.last_used_at ? <UsageTime value={connection.last_used_at} /> : 'Never'}</TableCell>
                    <TableCell><ConnectionStatus connection={connection} /></TableCell>
                    <TableCell>
                      {connection.status === 'active' ? (
                        <RevokeRowButton
                          label={`Revoke ${connection.client_name} connection`}
                          disabled={revoke.isPending}
                          onClick={() => void handleRevoke(connection.id, connection.client_name)}
                        />
                      ) : null}
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        )}
      </CardContent>
    </Card>
  );
}

function MCPServiceAccounts({ workspaceId, dashboard }: { workspaceId: string; dashboard: MCPDashboard }) {
  const [createOpen, setCreateOpen] = useState(false);
  const [secret, setSecret] = useState<MCPServiceTokenSecret | null>(null);
  const [selected, setSelected] = useState<MCPServicePrincipal | null>(null);
  const [accessId, setAccessId] = useState<string | null>(null);
  const account = dashboard.service_principals.find((item) => item.id === accessId);
  const accountsEnabled = dashboard.can_use_mcp && dashboard.service_tokens_enabled !== false && dashboard.policy.service_accounts_enabled;
  const revoke = useRevokeMCPServicePrincipal(workspaceId);
  const confirm = useConfirm();

  const handleRevoke = async (principal: MCPServicePrincipal) => {
    if (!await confirm({ title: `Revoke ${principal.name}?`, description: 'All credentials for this service account will stop working.', confirmText: 'Revoke account', variant: 'destructive' })) return;
    try {
      await revoke.mutateAsync(principal.id);
      toast.success('Service account revoked');
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Could not revoke service account');
    }
  };

  return (
    <>
      <Card className={LINEAR_CARD_CLASS}>
        <CardHeader>
          <div className="flex items-start justify-between gap-4">
            <div><CardTitle className="text-base">Service accounts</CardTitle><CardDescription>Restricted tokens for the Helpin REST API, MCP, and workflows that run without a person signing in. Secrets are shown once.</CardDescription></div>
            <Button size="sm" onClick={() => setCreateOpen(true)} disabled={!accountsEnabled}>Create service account</Button>
          </div>
        </CardHeader>
        <CardContent>
          {!dashboard.policy.service_accounts_enabled && dashboard.service_principals.length === 0 ? (
            <EmptyState title="Service accounts are disabled" description="Allow them in the Permissions tab before creating a credential." />
          ) : dashboard.service_principals.length === 0 ? (
            <EmptyState title="No service accounts" description="Create one for a narrowly scoped workflow that runs without a person signing in." />
          ) : (
            <Table className={SETTINGS_TABLE_CLASS}>
              <TableHeader><TableRow><TableHead>Name</TableHead><TableHead>Created by</TableHead><TableHead>Access</TableHead><TableHead title="Most recent successful authentication with any token for this account">Last used</TableHead><TableHead>Status</TableHead><TableHead className="w-28" /></TableRow></TableHeader>
              <TableBody>
                {dashboard.service_principals.map((principal) => (
                  <TableRow key={principal.id}>
                    <TableCell><div className="font-medium">{principal.name}</div><div className="max-w-64 truncate text-xs text-muted-foreground">{principal.description || 'No description'}</div></TableCell>
                    <TableCell>{principal.created_by_name || principal.created_by || 'Unknown'}</TableCell>
                    <TableCell>
                      <Badge variant="outline" className={principal.read_only || principal.effective_read_only === true ? GREEN_BADGE_CLASS : undefined}>
                        {principal.read_only || principal.effective_read_only === true ? 'Read-only' : 'Read & write'}
                      </Badge>
                      <SupportReplyAccess grant={principal} />
                    </TableCell>
                    <TableCell className="text-muted-foreground">{principal.last_used_at ? <UsageTime value={principal.last_used_at} /> : 'Never'}</TableCell>
                    <TableCell><Badge variant={principal.status === 'active' ? 'secondary' : 'outline'}>{principal.status}</Badge></TableCell>
                    <TableCell>
                      <div className="flex justify-end gap-1">
                        <Button variant="ghost" size="sm" onClick={() => setAccessId(principal.id)}>View access</Button>
                        {principal.status === 'active' && <>
                          <Button variant="ghost" size="icon-sm" disabled={!accountsEnabled} onClick={() => setSelected(principal)}>
                            <Key01Icon className="h-4 w-4" /><span className="sr-only">Create token</span>
                          </Button>
                          <Button variant="ghost" size="icon-sm" disabled={revoke.isPending} onClick={() => void handleRevoke(principal)}>
                            <Delete01Icon className="h-4 w-4" /><span className="sr-only">Revoke</span>
                          </Button>
                        </>}
                      </div>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>
      <CreateServiceAccountDialog open={createOpen} onOpenChange={setCreateOpen} workspaceId={workspaceId} dashboard={dashboard} onSecret={setSecret} />
      {account && <ServiceAccountAccessDialog key={account.id} workspaceId={workspaceId} dashboard={dashboard} principal={account} onClose={() => setAccessId(null)} />}
      <RotateTokenDialog principal={selected} workspaceId={workspaceId} onOpenChange={(open) => { if (!open) setSelected(null); }} onSecret={setSecret} />
      <OneTimeSecretDialog secret={secret} onClose={() => setSecret(null)} />
    </>
  );
}

function clientRoute(event: MCPAuditEvent) {
  if (event.access_route === 'settings' || ['service_principal.created', 'policy.updated', 'workspace_access.revoked', 'connection.revoked'].includes(event.event_type)) {
    return 'Helpin settings';
  }
  const client = event.request_client || (event.service_principal_id ? undefined : event.client_name);
  if (event.event_type.startsWith('token.') || event.event_type === 'connection.authorized') {
    return client ? `${client} via OAuth` : 'OAuth';
  }
  const route = event.access_route === 'rest' ? 'REST API' : event.access_route === 'mcp' ? 'MCP' : undefined;
  if (route) return client ? `${client} via ${route}` : route;
  return client ? `${client} · Route unknown` : 'Route unknown';
}

function MCPActivity({ dashboard, events, loading }: { dashboard: MCPDashboard; events: MCPAuditEvent[]; loading: boolean }) {
  return (
    <Card className={LINEAR_CARD_CLASS}>
      <CardHeader><CardTitle className="text-base">API and MCP activity</CardTitle><CardDescription>Tool calls and access changes in this workspace. Raw tool inputs and outputs are never stored.</CardDescription></CardHeader>
      <CardContent>
        {loading ? <div className="space-y-2 p-5"><Skeleton className="h-9" /><Skeleton className="h-9" /><Skeleton className="h-9" /></div> : events.length === 0 ? (
          <EmptyState title="No activity yet" description={dashboard.policy.enabled ? 'Activity will appear here when a client uses Helpin.' : 'Allow AI tools before they can create activity.'} />
        ) : (
          <Table className={SETTINGS_TABLE_CLASS}>
            <TableHeader><TableRow><TableHead>Activity</TableHead><TableHead>Client / route</TableHead><TableHead>Used by</TableHead><TableHead>Outcome</TableHead><TableHead>Duration</TableHead><TableHead>Time</TableHead></TableRow></TableHeader>
            <TableBody>{events.map((event) => (
              <TableRow key={event.id}>
                <TableCell>
                  <div className="font-medium">{event.tool_name || event.event_type.replace(/[._]/g, ' ').replace(/^./, c => c.toUpperCase())}</div>
                  {(event.event_type === 'service_principal.created' || event.event_type === 'connection.revoked') && event.client_name && (
                    <div className="text-xs text-muted-foreground">{event.client_name}</div>
                  )}
                  {event.reason_code && <div className="text-xs text-muted-foreground">{event.reason_code.replaceAll('_', ' ')}</div>}
                </TableCell>
                <TableCell>{clientRoute(event)}</TableCell>
                <TableCell>{event.used_by || 'Unknown'}</TableCell>
                <TableCell><Badge variant={event.outcome === 'success' ? 'secondary' : event.outcome === 'error' ? 'destructive' : 'outline'}>{event.outcome}</Badge></TableCell>
                <TableCell className="text-muted-foreground">{event.duration_ms == null ? '—' : `${event.duration_ms} ms`}</TableCell>
                <TableCell className="text-muted-foreground"><UsageTime value={event.created_at} /></TableCell>
              </TableRow>
            ))}</TableBody>
          </Table>
        )}
      </CardContent>
    </Card>
  );
}

function MCPPolicyEditor({ workspaceId, dashboard }: { workspaceId: string; dashboard: MCPDashboard }) {
  const [expandedSections, setExpandedSections] = useState<Set<string>>(
    () => new Set(['access-controls']),
  );
  const [policy, setPolicy] = useState<UpdateMCPPolicyRequest>({
    enabled: dashboard.policy.enabled,
    enforce_read_only: dashboard.policy.enforce_read_only,
    service_accounts_enabled: dashboard.policy.service_accounts_enabled,
    allowed_toolsets: dashboard.policy.allowed_toolsets,
    allowed_scopes: dashboard.policy.allowed_scopes,
  });
  const update = useUpdateMCPPolicy(workspaceId);
  const toggleSection = (section: string) => {
    setExpandedSections((current) => {
      const next = new Set(current);
      if (next.has(section)) next.delete(section);
      else next.add(section);
      return next;
    });
  };

  const setWritesAllowed = (enabled: boolean) => {
    setPolicy((current) => ({
      ...current,
      enforce_read_only: !enabled,
      allowed_scopes: enabled
        ? ensureMCPWriteScopes(
            current.allowed_scopes,
            current.allowed_toolsets,
            dashboard.available_scopes,
          )
        : current.allowed_scopes,
    }));
  };
  const toggleToolset = (value: string, checked: boolean) => {
    setPolicy((current) => {
      const allowedToolsets = checked
        ? [...current.allowed_toolsets, value]
        : current.allowed_toolsets.filter((item) => item !== value);
      return {
        ...current,
        allowed_toolsets: allowedToolsets,
        allowed_scopes: current.enforce_read_only
          ? current.allowed_scopes
          : ensureMCPWriteScopes(
              current.allowed_scopes,
              allowedToolsets,
              dashboard.available_scopes,
            ),
      };
    });
  };
  const toggleScope = (value: string, checked: boolean) => {
    setPolicy((current) => ({
      ...current,
      allowed_scopes: checked
        ? [...current.allowed_scopes, value]
        : current.allowed_scopes.filter((item) => item !== value),
    }));
  };
  const save = async () => {
    try {
      await update.mutateAsync(policy);
      toast.success('Permissions saved');
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Could not save permissions');
    }
  };

  return (
    <div className="space-y-3">
      <MCPPolicySection
        title="AI tool access controls"
        description="Choose whether members can connect tools, approve writes, or create service accounts."
        expanded={expandedSections.has('access-controls')}
        onToggle={() => toggleSection('access-controls')}
      >
        <div className="divide-y">
          <PolicySwitch label="Allow AI tools and automations" description="Let members connect MCP-compatible tools to this workspace. Their Helpin roles and module permissions still apply." checked={policy.enabled} onCheckedChange={(checked) => setPolicy((value) => ({ ...value, enabled: checked }))} />
          <PolicySwitch label="Allow writes" description="Allow new connections to request create and update actions in the selected product areas. Existing connections must reconnect, turn off read-only during consent, and approve the write permissions." checked={!policy.enforce_read_only} onCheckedChange={setWritesAllowed} />
          <PolicySwitch label="Allow service accounts" description="Let managers create restricted credentials for workflows that run without a person signing in." checked={policy.service_accounts_enabled} onCheckedChange={(checked) => setPolicy((value) => ({ ...value, service_accounts_enabled: checked }))} />
        </div>
      </MCPPolicySection>
      <MCPPolicySection
        title="Allowed product areas"
        description={`${policy.allowed_toolsets.length} of ${dashboard.available_toolsets.length} selected. Connected tools can request a subset of these areas.`}
        expanded={expandedSections.has('product-areas')}
        onToggle={() => toggleSection('product-areas')}
      >
        <PolicyChecklist values={dashboard.available_toolsets} selected={policy.allowed_toolsets} labels={TOOLSET_LABELS} onToggle={toggleToolset} />
      </MCPPolicySection>
      <MCPPolicySection
        title="Allowed OAuth scopes"
        description={`${policy.allowed_scopes.length} of ${dashboard.available_scopes.length} selected. Users may narrow these during consent, never expand them.`}
        expanded={expandedSections.has('oauth-scopes')}
        onToggle={() => toggleSection('oauth-scopes')}
      >
        <PolicyChecklist values={dashboard.available_scopes} selected={policy.allowed_scopes} labels={SCOPE_LABELS} onToggle={toggleScope} />
      </MCPPolicySection>
      {!policy.enforce_read_only && !hasMCPWriteScope(policy.allowed_scopes) ? (
        <Alert>
          <AlertTitle>Writes are still unavailable</AlertTitle>
          <AlertDescription>Select at least one create, update, or agent-run permission. Without a write scope, new connections remain effectively read-only.</AlertDescription>
        </Alert>
      ) : null}
      <div className="flex justify-end"><Button onClick={() => void save()} disabled={update.isPending || policy.allowed_toolsets.length === 0 || policy.allowed_scopes.length === 0}>{update.isPending ? <Loading01Icon className="mr-2 h-4 w-4 animate-spin" /> : null}Save permissions</Button></div>
    </div>
  );
}

export function CreateServiceAccountDialog({ open, onOpenChange, workspaceId, dashboard, onSecret }: { open: boolean; onOpenChange: (open: boolean) => void; workspaceId: string; dashboard: MCPDashboard; onSecret: (secret: MCPServiceTokenSecret) => void }) {
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [toolsets, setToolsets] = useState(dashboard.policy.allowed_toolsets);
  const [allowWrites, setAllowWrites] = useState(false);
  const [allowReplies, setAllowReplies] = useState(false);
  const writeScopes = useMemo(() => serviceAccountWriteScopes(dashboard.policy, toolsets), [dashboard.policy, toolsets]);
  const canWrite = writeScopes.length > 0;
  const grantsWrites = allowWrites && canWrite;
  const canReply = grantsWrites && canServiceAccountReply(dashboard.policy, toolsets);
  const grantsReplies = allowReplies && canReply;
  const scopes = useMemo(() => serviceAccountScopes(dashboard.policy, toolsets, grantsWrites, grantsReplies), [dashboard.policy, toolsets, grantsWrites, grantsReplies]);
  const writeAreas = writeScopes.map((scope) => TOOLSET_LABELS[scope.split('.')[1]] ?? scope).join(', ');
  const create = useCreateMCPServicePrincipal(workspaceId);
  const submit = async () => {
    const request: CreateMCPServicePrincipalRequest = { name: name.trim(), description: description.trim() || undefined, toolsets, scopes, read_only: !grantsWrites };
    try {
      const result = await create.mutateAsync(request);
      onOpenChange(false);
      onSecret(result.secret);
      setName(''); setDescription(''); setAllowWrites(false); setAllowReplies(false);
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Could not create service account');
    }
  };
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader><DialogTitle>Create service account</DialogTitle><DialogDescription>Accounts are read-only unless you allow updates for a workflow that needs to create or change records.</DialogDescription></DialogHeader>
        <div className="space-y-4">
          <div className="space-y-2"><Label htmlFor="service-name">Name</Label><Input id="service-name" value={name} onChange={(event) => setName(event.target.value)} placeholder="Release notes workflow" maxLength={100} /></div>
          <div className="space-y-2"><Label htmlFor="service-description">Description</Label><Textarea id="service-description" value={description} onChange={(event) => setDescription(event.target.value)} placeholder="Where this credential is used" /></div>
          <div className="space-y-2"><Label>Toolsets</Label><div className="grid gap-2 sm:grid-cols-2">{dashboard.policy.allowed_toolsets.map((value) => <CheckRow key={value} label={TOOLSET_LABELS[value] ?? value} checked={toolsets.includes(value)} onCheckedChange={(checked) => setToolsets((items) => checked ? [...items, value] : items.filter((item) => item !== value))} />)}</div></div>
          <div className="flex items-start justify-between gap-5">
            <div>
              <Label htmlFor="service-allow-writes">Allow updates</Label>
              <p id="service-allow-writes-description" className="mt-1 text-sm text-muted-foreground">
                {canWrite
                  ? `Create and update records in ${writeAreas}. It cannot delete records, publish Help Center content, or start agent runs.`
                  : dashboard.policy.enforce_read_only
                    ? 'Enable “Allow writes” under Permissions to allow updates.'
                    : 'None of the selected toolsets has a write permission allowed under Permissions.'}
              </p>
            </div>
            <Switch id="service-allow-writes" aria-describedby="service-allow-writes-description" checked={grantsWrites} disabled={!canWrite} onCheckedChange={setAllowWrites} />
          </div>
          {canReply ? (
            <div className="flex items-start justify-between gap-5">
              <div>
                <Label htmlFor="service-allow-replies">Allow sending replies</Label>
                <p id="service-allow-replies-description" className="mt-1 text-sm text-muted-foreground">
                  Reply to customers and start conversations by email, as you. Leave off for workflows that only organize conversations.
                </p>
              </div>
              <Switch id="service-allow-replies" aria-describedby="service-allow-replies-description" checked={grantsReplies} onCheckedChange={setAllowReplies} />
            </div>
          ) : null}
          <p className="text-xs text-muted-foreground">The token inherits your current Helpin membership and can be revoked immediately.</p>
        </div>
        <DialogFooter><Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button><Button onClick={() => void submit()} disabled={!name.trim() || toolsets.length === 0 || scopes.length === 0 || create.isPending}>{create.isPending ? <Loading01Icon className="mr-2 h-4 w-4 animate-spin" /> : null}Create</Button></DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function ServiceAccountAccessDialog({ workspaceId, dashboard, principal, onClose }: {
  workspaceId: string;
  dashboard: MCPDashboard;
  principal: MCPServicePrincipal;
  onClose: () => void;
}) {
  const [editing, setEditing] = useState(false);
  const [toolsets, setToolsets] = useState(principal.toolsets);
  const [scopes, setScopes] = useState(principal.scopes);
  const update = useUpdateMCPServiceAccess(workspaceId, principal.id);
  const { policy } = dashboard;
  const canEdit = dashboard.can_manage && dashboard.can_use_mcp && dashboard.service_tokens_enabled && policy.service_accounts_enabled
    && principal.status === 'active' && (!principal.expires_at || Date.parse(principal.expires_at) > Date.now());
  const edit = editing && canEdit;
  const allowedScopes = serviceAccountScopes(policy, toolsets, true, true);
  // Preserve grants made through the API, including explicitly approved publish and agent-run scopes.
  for (const scope of principal.scopes) {
    if (!allowedScopes.includes(scope) && policy.allowed_scopes.includes(scope) && !policy.enforce_read_only && hasMCPWriteGrant([scope], toolsets)) {
      allowedScopes.push(scope);
    }
  }
  const valid = toolsets.length > 0 && scopes.length > 0
    && toolsets.every((value) => policy.allowed_toolsets.includes(value))
    && scopes.every((value) => allowedScopes.includes(value));
  const readOnly = !hasMCPWriteScope(scopes);

  const save = async () => {
    try {
      await update.mutateAsync({ toolsets, scopes, read_only: readOnly });
      toast.success('Service account access saved');
      onClose();
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Could not save service account access');
    }
  };

  function options(title: string, selected: string[], allowed: string[], labels: Record<string, string>, change: (values: string[]) => void) {
    return (
      <fieldset className="space-y-2">
        <legend className="font-medium">{title}</legend>
        {edit ? (
          <div className="grid gap-3 sm:grid-cols-2">
            {Array.from(new Set([...allowed, ...selected])).map((value) => (
              <CheckRow key={value} label={`${labels[value] ?? value}${allowed.includes(value) ? '' : ' (unavailable)'}`}
                checked={selected.includes(value)}
                onCheckedChange={(checked) => change(checked ? [...selected, value] : selected.filter((item) => item !== value))} />
            ))}
          </div>
        ) : (
          <ul className="list-disc space-y-1 pl-5 text-muted-foreground">
            {selected.map((value) => <li key={value}>{labels[value] ?? value}</li>)}
            {selected.length === 0 && <li>None</li>}
          </ul>
        )}
      </fieldset>
    );
  }

  return (
    <Dialog open onOpenChange={(open) => { if (!open) onClose(); }}>
      <DialogContent className="max-h-[85dvh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{principal.name} access</DialogTitle>
          <DialogDescription>{edit ? 'Changes apply to every token for this account on its next request.' :
            `Configured access · ${principal.read_only ? 'Read-only' : 'Bounded writes'}`}</DialogDescription>
        </DialogHeader>
        {options('Toolsets', edit ? toolsets : principal.toolsets, policy.allowed_toolsets, TOOLSET_LABELS, setToolsets)}
        {options('Permissions', edit ? scopes : principal.scopes, allowedScopes, SCOPE_LABELS, setScopes)}
        {edit && !valid && <p className="text-sm text-muted-foreground">Select at least one toolset and permission. Clear unavailable selections before saving.</p>}
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>{edit ? 'Cancel' : 'Close'}</Button>
          {edit ? <Button disabled={!valid || update.isPending} onClick={() => void save()}>Save access</Button> :
            canEdit && <Button onClick={() => {
              setToolsets(principal.toolsets);
              setScopes(principal.read_only ? principal.scopes.filter((scope) => !isMCPWriteScope(scope)) : principal.scopes);
              setEditing(true);
            }}>Edit access</Button>}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function RotateTokenDialog({ principal, workspaceId, onOpenChange, onSecret }: { principal: MCPServicePrincipal | null; workspaceId: string; onOpenChange: (open: boolean) => void; onSecret: (secret: MCPServiceTokenSecret) => void }) {
  const rotate = useRotateMCPServiceToken(workspaceId, principal?.id ?? '');
  const create = async () => {
    try { const secret = await rotate.mutateAsync(); onOpenChange(false); onSecret(secret); }
    catch (error) { toast.error(error instanceof Error ? error.message : 'Could not create token'); }
  };
  return <Dialog open={Boolean(principal)} onOpenChange={onOpenChange}><DialogContent><DialogHeader><DialogTitle>Create another token</DialogTitle><DialogDescription>This creates a new secret for {principal?.name}. Existing tokens remain active until revoked.</DialogDescription></DialogHeader><DialogFooter><Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button><Button onClick={() => void create()} disabled={rotate.isPending}>{rotate.isPending ? <Loading01Icon className="mr-2 h-4 w-4 animate-spin" /> : null}Create token</Button></DialogFooter></DialogContent></Dialog>;
}

function OneTimeSecretDialog({ secret, onClose }: { secret: MCPServiceTokenSecret | null; onClose: () => void }) {
  const [copied, setCopied] = useState(false);
  const copy = async () => { if (!secret) return; await navigator.clipboard.writeText(secret.token); setCopied(true); toast.success('Token copied'); };
  return <Dialog open={Boolean(secret)} onOpenChange={(open) => { if (!open) { setCopied(false); onClose(); } }}><DialogContent><DialogHeader><DialogTitle>Copy this token now</DialogTitle><DialogDescription>Helpin stores only a hash. This secret cannot be shown again after you close this dialog.</DialogDescription></DialogHeader>{secret ? <div className="space-y-3"><div className="break-all rounded-lg border bg-muted/40 p-3 font-mono text-xs">{secret.token}</div><Button className="w-full" variant="outline" onClick={() => void copy()}><Copy01Icon className="mr-2 h-4 w-4" />{copied ? 'Copied' : 'Copy token'}</Button></div> : null}<DialogFooter><Button onClick={onClose}>I saved the token</Button></DialogFooter></DialogContent></Dialog>;
}

function PolicySwitch({ label, description, checked, onCheckedChange }: { label: string; description: string; checked: boolean; onCheckedChange: (checked: boolean) => void }) {
  return <div className="flex items-start justify-between gap-5 py-4 first:pt-0 last:pb-0"><div><p className="text-sm font-medium">{label}</p><p className="mt-1 text-sm text-muted-foreground">{description}</p></div><Switch checked={checked} onCheckedChange={onCheckedChange} /></div>;
}

function MCPPolicySection({ title, description, expanded, onToggle, children }: { title: string; description: string; expanded: boolean; onToggle: () => void; children: ReactNode }) {
  return (
    <section className="overflow-hidden rounded-lg border border-border/70 bg-card">
      <button type="button" className="flex w-full items-center gap-4 px-5 py-4 text-left transition-colors hover:bg-muted/40" aria-expanded={expanded} onClick={onToggle}>
        <div className="min-w-0 flex-1">
          <p className="text-sm font-medium">{title}</p>
          <p className="mt-0.5 text-sm text-muted-foreground">{description}</p>
        </div>
        <ArrowDown01Icon className={cn('h-4 w-4 shrink-0 text-muted-foreground transition-transform duration-200', expanded && 'rotate-180')} />
      </button>
      <div className="accordion-animate" data-open={expanded}>
        <div><div className="border-t px-5 py-4">{children}</div></div>
      </div>
    </section>
  );
}

function PolicyChecklist({ values, selected, labels, onToggle }: { values: string[]; selected: string[]; labels: Record<string, string>; onToggle: (value: string, checked: boolean) => void }) {
  return <div className="grid gap-3 sm:grid-cols-2">{values.map((value) => <CheckRow key={value} label={labels[value] ?? value} checked={selected.includes(value)} onCheckedChange={(checked) => onToggle(value, checked)} />)}</div>;
}

function CheckRow({ label, checked, onCheckedChange }: { label: string; checked: boolean; onCheckedChange: (checked: boolean) => void }) {
  return <label className="flex cursor-pointer items-center gap-2.5 text-sm"><Checkbox checked={checked} onCheckedChange={(value) => onCheckedChange(value === true)} /><span>{label}</span></label>;
}

function EmptyState({ title, description }: { title: string; description: string }) {
  return <div className="px-5 py-10 text-center"><p className="text-sm font-medium">{title}</p><p className="mx-auto mt-1 max-w-md text-sm text-muted-foreground">{description}</p></div>;
}

function MCPSettingsSkeleton() {
  return <div className="space-y-4"><Skeleton className="h-8 w-56" /><Skeleton className="h-9 w-96 max-w-full" /><div className="grid gap-4 lg:grid-cols-2"><Skeleton className="h-72" /><Skeleton className="h-72" /></div></div>;
}

function UsageTime({ value, showExactTime = true }: { value: string; showExactTime?: boolean }) {
  const now = useNow();
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return <>Unknown</>;
  return <time dateTime={value} title={showExactTime ? date.toLocaleString() : undefined}>{formatDistance(date, now, { addSuffix: true })}</time>;
}
