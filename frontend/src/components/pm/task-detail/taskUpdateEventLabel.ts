import type { AgentPresetKey, AgentRun, TaskUpdateEntry } from '@/lib/pmTypes';
import { getAgentRunDisplayStatus } from '@/components/pm/agentRunConstants';
import { activityReferenceId, readableTaskAction, taskActionValues } from '@/components/pm/activityValues';
import { truncateText } from '@/lib/utils';

export interface TaskUpdateAgentPresentation {
  agentName: string;
  agentPresetKey?: AgentPresetKey;
  runId?: string;
  title: string;
  detail?: string;
  automated: boolean;
}

function sentenceCase(value: string) {
  return value ? `${value[0].toUpperCase()}${value.slice(1)}` : value;
}

function readableActorName(entry: TaskUpdateEntry) {
  return entry.actor?.full_name?.trim() || entry.actor?.email?.trim() || '';
}

function metadataString(entry: TaskUpdateEntry, key: string) {
  const value = entry.activity?.metadata?.[key];
  return typeof value === 'string' ? value.trim() : '';
}

function readableAgentName(entry: TaskUpdateEntry) {
  return metadataString(entry, 'agent_name') || entry.agent_name?.trim() || 'Agent';
}

function readableAgentPresetKey(entry: TaskUpdateEntry) {
  const value = metadataString(entry, 'agent_preset_key');
  return value ? value as AgentPresetKey : undefined;
}

function runTriggerSource(run?: AgentRun) {
  const trigger = run?.input?.trigger;
  if (!trigger || typeof trigger !== 'object' || Array.isArray(trigger)) return '';
  const source = (trigger as Record<string, unknown>).source;
  return typeof source === 'string' ? source : '';
}

export function normalizeRunAction(value: string) {
  const normalized = value.trim().toLowerCase().replace(/[ -]+/g, '_');
  const aliases: Record<string, string> = {
    approve: 'approved',
    cancel: 'cancelled',
    canceled: 'cancelled',
    request_changes: 'changes_requested',
    requested_changes: 'changes_requested',
    add_note: 'note_added',
    note: 'note_added',
    resume: 'resumed',
  };
  return aliases[normalized] ?? normalized;
}

function conciseRunError(value?: string) {
  const normalized = value?.replace(/\s+/g, ' ').trim();
  if (!normalized) return undefined;
  if (/heartbeat timeout/i.test(normalized)) return 'Heartbeat timeout';
  if (/context deadline exceeded|deadline exceeded/i.test(normalized)) return 'Run timed out';
  if (/authentication required|not authenticated/i.test(normalized)) return 'Sign-in required';

  const technicalMetadata = normalized.search(/\s+\((?:type|scheduledEventID|startedEventID|identity|retryState):/i);
  const summary = technicalMetadata > 0 ? normalized.slice(0, technicalMetadata) : normalized;
  return truncateText(summary, 96);
}

export function deliveryTargetLabel(value: string) {
  const normalized = value.trim().replace(/\.git$/i, '').replace(/\/$/, '');
  if (!normalized) return '';

  try {
    const url = new URL(normalized);
    const path = url.pathname.replace(/^\//, '').replace(/\.git$/i, '').replace(/\/$/, '');
    const githubPullRequest = url.hostname === 'github.com'
      ? path.match(/^([^/]+\/[^/]+)\/pull\/(\d+)/i)
      : null;
    if (githubPullRequest) return `${githubPullRequest[1]} · PR #${githubPullRequest[2]}`;
    if (url.hostname === 'github.com' && path) return path.split('/').slice(0, 2).join('/');
    return url.hostname;
  } catch {
    return truncateText(normalized, 64);
  }
}

function namedRun(agentName: string) {
  return agentName === 'Agent' ? 'the agent run' : `${agentName}’s run`;
}

function lifecycleTitle(run: AgentRun, agentName: string, automated: boolean) {
  const status = getAgentRunDisplayStatus(run);
  if (automated) {
    switch (status) {
      case 'queued': return `${agentName} automated run queued`;
      case 'running': return `${agentName} is running via automation`;
      case 'completed': return `${agentName} completed an automated run`;
      case 'failed': return `${agentName} automated run failed`;
      case 'cancelled': return `${agentName} automated run was cancelled`;
      case 'awaiting_input': return `${agentName} automated run is waiting for input`;
      case 'awaiting_reply': return `${agentName} automated run is waiting for a reply`;
      case 'awaiting_approval': return `${agentName} automated run is waiting for approval`;
      case 'awaiting_auth': return `${agentName} automated run is waiting for sign-in`;
      default: return `${agentName} automated run ${status.replace(/_/g, ' ')}`;
    }
  }

  const agentSuffix = agentName === 'Agent' ? '' : ` · ${agentName}`;
  switch (status) {
    case 'queued': return `Agent run queued${agentSuffix}`;
    case 'running': return `Agent run started${agentSuffix}`;
    case 'completed': return `Agent run completed${agentSuffix}`;
    case 'failed': return `Agent run failed${agentSuffix}`;
    case 'cancelled': return `Agent run cancelled${agentSuffix}`;
    case 'awaiting_input': return `Agent run waiting for input${agentSuffix}`;
    case 'awaiting_reply': return `Agent run waiting for a reply${agentSuffix}`;
    case 'awaiting_approval': return `Agent run waiting for approval${agentSuffix}`;
    case 'awaiting_auth': return `Agent run waiting for sign-in${agentSuffix}`;
    default: return `Agent run ${status.replace(/_/g, ' ')}${agentSuffix}`;
  }
}

function automatedActivityTitle(action: string, agentName: string) {
  const run = namedRun(agentName);
  switch (action) {
    case 'started': return `${agentName} started a run via automation`;
    case 'completed': return `${agentName} completed an automated run`;
    case 'failed': return `${agentName} automated run failed`;
    case 'cancelled': return `${run} was cancelled via automation`;
    case 'approved': return `${run} was approved via automation`;
    case 'changes_requested': return `${run} received an automated change request`;
    case 'note_added': return `${run} received an automated note`;
    case 'paused': return `${run} was paused by automation`;
    case 'resumed': return `${agentName} resumed a run via automation`;
    default: return `${run} ${action.replace(/_/g, ' ')} via automation`;
  }
}

function activityTitle(action: string, agentName: string, actorName: string) {
  const run = namedRun(agentName);
  if (actorName) {
    switch (action) {
      case 'started': return `${actorName} started ${run}`;
      case 'completed': return `${actorName} completed ${run}`;
      case 'failed': return `${actorName} marked ${run} as failed`;
      case 'cancelled': return `${actorName} cancelled ${run}`;
      case 'approved': return `${actorName} approved ${run}`;
      case 'changes_requested': return `${actorName} requested changes on ${run}`;
      case 'note_added': return `${actorName} added a note to ${run}`;
      case 'paused': return `${actorName} paused ${run}`;
      case 'resumed': return `${actorName} resumed ${run}`;
      default: return `${actorName} updated ${run} · ${action.replace(/_/g, ' ')}`;
    }
  }

  switch (action) {
    case 'started': return `${agentName} started a run`;
    case 'completed': return `${agentName} completed a run`;
    case 'failed': return `${agentName} run failed`;
    case 'cancelled': return `${run} was cancelled`;
    case 'approved': return `${run} was approved`;
    case 'changes_requested': return `${run} received a change request`;
    case 'note_added': return `${run} received a note`;
    case 'paused': return `${run} was paused`;
    case 'resumed': return `${agentName} resumed a run`;
    default: return `${run} ${action.replace(/_/g, ' ')}`;
  }
}

export function taskUpdateAgentPresentation(
  entry: TaskUpdateEntry,
  linkedRun?: AgentRun,
): TaskUpdateAgentPresentation | null {
  const isRunEntry = entry.kind === 'agent_run' && !!entry.agent_run;
  const isRunActivity = entry.kind === 'change' && entry.activity?.field_name === 'agent_run';
  if (!isRunEntry && !isRunActivity) return null;

  const run = entry.agent_run ?? linkedRun;
  const agentName = readableAgentName(entry);
  const action = normalizeRunAction(entry.activity?.new_value ?? 'updated');
  const source = metadataString(entry, 'trigger_source') || runTriggerSource(run);
  // A run's trigger identifies its launch. Later approvals, notes and cancellations have their own actor.
  const lifecycle = isRunEntry || ['started', 'completed', 'failed'].includes(action);
  const automated = source === 'automation_rule' && lifecycle;
  const runId = entry.agent_run?.id || metadataString(entry, 'run_id') || undefined;
  const detail = isRunActivity && normalizeRunAction(entry.activity?.new_value ?? '') === 'note_added'
    ? metadataString(entry, 'note_snippet') || undefined
    : conciseRunError(entry.agent_run?.error_message);

  return {
    agentName,
    agentPresetKey: readableAgentPresetKey(entry),
    runId,
    title: isRunEntry
      ? lifecycleTitle(entry.agent_run!, agentName, automated)
      : automated
        ? automatedActivityTitle(action, agentName)
        : activityTitle(action, agentName, readableActorName(entry)),
    detail,
    automated,
  };
}

export function taskUpdateEventLabel(entry: TaskUpdateEntry, linkedRun?: AgentRun) {
  const agentPresentation = taskUpdateAgentPresentation(entry, linkedRun);
  if (agentPresentation) return agentPresentation.title;
  if (entry.kind === 'git' && entry.git_link) {
    if (entry.git_link.pr_number) return `Pull request #${entry.git_link.pr_number} · ${entry.git_link.pr_status ?? 'linked'}`;
    if (entry.git_link.commit_sha) return `Commit ${entry.git_link.commit_sha.slice(0, 7)} linked`;
    return `Branch ${entry.git_link.branch ?? ''} linked`;
  }

  const activity = entry.activity;
  if (!activity) return 'Task updated';
  if (activity.field_name === 'delivery_target' && activity.new_value) {
    const target = deliveryTargetLabel(activity.new_value);
    return target ? `Delivery target changed · ${target}` : 'Delivery target changed';
  }
  const field = activity.field_name ?? '';
  const oldLabel = metadataString(entry, 'old_label');
  const newLabel = metadataString(entry, 'new_label');
  if (['label', 'owner', 'follower'].includes(field)) {
    const removed = activity.action.endsWith('_removed');
    const value = (removed ? oldLabel : newLabel) || '(unavailable)';
    if (activity.action.endsWith('_added') || removed) return `${removed ? 'Removed' : 'Added'} ${field} ${value}`;
    return sentenceCase(`${field} changed${oldLabel && newLabel ? ` · ${oldLabel} → ${newLabel}` : newLabel ? ` to ${newLabel}` : ''}`);
  }
  if (field === 'workflow_state_id' && newLabel) {
    return oldLabel && oldLabel !== newLabel
      ? `Moved this task from ${oldLabel} to ${newLabel}`
      : `Moved this task to ${newLabel}`;
  }
  if (field.endsWith('_id') || field.endsWith('_ids')) {
    // Legacy events often already contain a readable action. Never replace
    // it with the raw foreign keys retained in the audit record.
    if (activity.action.includes(' ') && !activityReferenceId.test(activity.action)) return sentenceCase(activity.action);
    const name = field.replace(/_ids?$/, '').replace(/_/g, ' ');
    if (oldLabel && !activity.new_value) return `Cleared ${name} · ${oldLabel}`;
    return sentenceCase(`${name} changed${oldLabel && newLabel ? ` · ${oldLabel} → ${newLabel}` : newLabel ? ` to ${newLabel}` : ''}`);
  }
  if (field === 'name' && activity.new_value) {
    return activity.old_value ? `Renamed this task from “${activity.old_value}” to “${activity.new_value}”` : `Renamed this task to “${activity.new_value}”`;
  }
  if (field === 'description') return 'Updated the description';
  if (activity.field_name && activity.new_value) {
    const fieldLabel = activity.field_name.replace(/_/g, ' ');
    const before = oldLabel || activity.old_value;
    const after = newLabel || activity.new_value;
    if (activityReferenceId.test(after) || (before && activityReferenceId.test(before))) return sentenceCase(`updated ${fieldLabel}`);
    return sentenceCase(`${fieldLabel} changed${before ? ` · ${before} → ${after}` : ` to ${after}`}`);
  }
  return sentenceCase(readableTaskAction(activity.action.includes(' ') ? activity.action : activity.action.replace(/_/g, ' ')));
}

export function taskChangePresentation(entry: TaskUpdateEntry) {
  const activity = entry.activity;
  const label = taskUpdateEventLabel(entry);
  if (!activity) return { label, emphasizedValues: [] };
  const triaged = activity.metadata?.source === 'pm_triage';
  const actor = triaged ? undefined : entry.actor;
  const actorName = triaged ? 'Triage' : readableActorName(entry)
    || (activity.actor_id ? 'Unknown user' : 'System');
  const oldLabel = metadataString(entry, 'old_label');
  const newLabel = metadataString(entry, 'new_label');
  const values = [actorName, oldLabel, newLabel, ...taskActionValues(activity.action)];
  if (activity.field_name === 'description') values.push('description');
  if (activity.field_name === 'delivery_target' && activity.new_value) values.push(deliveryTargetLabel(activity.new_value));
  if (activity.field_name && !/(_ids?$|^(description|label|owner|follower)$)/.test(activity.field_name)) {
    values.push(activity.old_value ?? '', activity.new_value ?? '');
  }
  // Flow actions already include the rule name as their subject.
  if (!actor && /^Flow '.+' /.test(label)) {
    return { label, emphasizedValues: [label.slice(6, label.lastIndexOf("'"))] };
  }
  const actionFirst = /^(added|removed|moved|created|assigned|set|cleared|changed|renamed|updated|marked|unblocked|archived|reordered|made)\b/i.test(label);
  return {
    label: actionFirst ? `${actorName} ${label[0].toLowerCase()}${label.slice(1)}` : `${actorName} · ${label}`,
    humanActor: actor,
    emphasizedValues: values,
  };
}

export function filterRedundantAgentLifecycleEntries(entries: TaskUpdateEntry[]) {
  const terminalActionsByRun = new Map<string, string>();

  for (const entry of entries) {
    if (entry.kind !== 'change' || entry.activity?.field_name !== 'agent_run') continue;
    const runId = metadataString(entry, 'run_id');
    const action = normalizeRunAction(entry.activity.new_value ?? '');
    if (runId && ['completed', 'failed', 'cancelled'].includes(action)) {
      terminalActionsByRun.set(runId, action);
    }
  }

  return entries.filter((entry) => {
    if (entry.kind !== 'agent_run' || !entry.agent_run) return true;
    return terminalActionsByRun.get(entry.agent_run.id) !== entry.agent_run.status;
  });
}
