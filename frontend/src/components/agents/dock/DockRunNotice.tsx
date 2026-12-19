import { QuietTextAction } from '@/components/design-system/quiet';
import { usePermissions, useWorkspaceAccess } from '@/hooks/queries/useSession';
import { AlertCircleIcon, ArrowReloadHorizontalIcon } from '@/lib/icons';
import type { AgentRun } from '@/lib/pmTypes';
import { buildExternalMCPSettingsPath, externalToolsAccess } from '@/lib/settingsSections';

function ReviewConnection({ workspaceId, slug }: { workspaceId: string; slug?: string }) {
  const { data, isLoading } = useWorkspaceAccess(workspaceId);
  const permissions = usePermissions(data);
  if (isLoading) return null;
  if (!slug || !permissions.canManageSettings || !externalToolsAccess(
    permissions.canManageSettings, permissions.permissionSet, permissions.modules,
  ).mcp) {
    return <span className="text-quiet-text-secondary">Ask a workspace admin to check the connection.</span>;
  }
  return (
    <a
      href={buildExternalMCPSettingsPath(slug)}
      target="_blank"
      rel="noopener noreferrer"
      className="inline-flex min-h-8 items-center text-quiet-text-primary underline decoration-quiet-divider-strong underline-offset-4 hover:decoration-current focus-visible:outline-2 focus-visible:outline-ring"
    >
      Review connection
    </a>
  );
}

function skippedConnections(run: AgentRun) {
  const names = [run.output_summary?.agent_runtime_omitted_mcp_servers, run.output_summary?.agent_runtime_unavailable_mcp_servers]
    .flatMap((value): unknown[] => Array.isArray(value) ? value : [])
    .filter((name): name is string => typeof name === 'string' && /^[a-z0-9][a-z0-9_-]{0,55}$/.test(name));
  return [...new Set(names)];
}

// Runtime errors can contain private URLs and response bodies. Only extract
// the workspace alias from known startup errors, never render the diagnostic.
function failureReason(error: string) {
  const connection = /^(?:connect MCP server|list MCP tools from) "([a-z0-9][a-z0-9_-]{0,55})":/i.exec(error)?.[1];
  if (connection) {
    const denied = /forbidden|unauthorized|\b40[13]\b/i.test(error);
    return { connection, text: denied
      ? `The ${connection} connection denied access. Check its permissions before retrying.`
      : `The agent couldn’t reach ${connection}. Check the connection or try again later.` };
  }
  if (/rate limit|too many requests|\b429\b/i.test(error)) {
    return { text: 'The service reached its request limit. Wait a minute and try again.' };
  }
  if (/timeout|timed out|deadline exceeded/i.test(error)) {
    return { text: 'The request timed out. Try again or ask for a smaller part of the task.' };
  }
  return { text: 'Try sending your message again. If this keeps happening, ask a workspace admin for help.' };
}

export function DockRunNotice({ run, answered, workspaceId, slug, onRetry }: {
  run: AgentRun;
  answered: boolean;
  workspaceId: string;
  slug?: string;
  onRetry?: () => void;
}) {
  const failed = run.status === 'failed';
  if (run.status === 'cancelled') return null;
  const skipped = skippedConnections(run);
  if (!failed && !skipped.length) return null;
  const failure = failed ? failureReason(run.error_message ?? '') : null;
  const working = run.status === 'running' || run.status === 'queued';
  return (
    <div role={failed ? 'alert' : 'status'} className="flex items-start gap-2 py-2 text-body text-quiet-text-secondary">
      <AlertCircleIcon aria-hidden="true" className={failed ? 'mt-0.5 size-4 shrink-0 text-destructive' : 'mt-0.5 size-4 shrink-0'} />
      <div className="min-w-0 space-y-1 [overflow-wrap:anywhere]">
        {failure && (
          <>
            <p className="font-medium text-quiet-text-primary">{answered ? 'The agent couldn’t finish this request' : 'The agent stopped before answering'}</p>
            <p>{failure.text}</p>
            {!failure.connection && <p>If you requested changes, check what went through before retrying.</p>}
          </>
        )}
        {skipped.length > 0 && (
          <p>
            {working ? 'The agent is working without ' : 'The agent couldn’t use '}
            <span className="font-medium text-quiet-text-primary">{skipped.join(', ')}</span>.
            {' '}If you need data from {skipped.length === 1 ? 'this connection' : 'these connections'}, try again after access is restored.
          </p>
        )}
        <div className="flex flex-wrap items-center gap-x-4">
          {failed && onRetry && (
            <QuietTextAction type="button" className="min-h-8 gap-1.5 text-body font-medium text-quiet-text-primary underline-offset-4 hover:underline focus-visible:underline" onClick={onRetry}>
              <ArrowReloadHorizontalIcon className="size-3.5" aria-hidden="true" />
              Retry
            </QuietTextAction>
          )}
          {(failure?.connection || skipped.length > 0) && <ReviewConnection workspaceId={workspaceId} slug={slug} />}
        </div>
      </div>
    </div>
  );
}
