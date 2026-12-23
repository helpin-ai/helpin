import { buildAutomationFlowsPath } from '@/lib/automationUi';
import type { AutomationTriggerExecutionListItem } from '@/lib/types';

export function normalizeActivityTargetType(value?: string | null) {
  const normalized = value?.trim().toLowerCase().replace(/^pm_/, '') ?? '';
  if (normalized === 'doc') return 'document';
  return normalized;
}

export function activityTargetTypeLabel(targetType: string) {
  switch (normalizeActivityTargetType(targetType)) {
    case 'task':
      return 'Task';
    case 'epic':
      return 'Epic';
    case 'document':
      return 'Document';
    case 'support_conversation':
      return 'Conversation';
    case 'support_coverage_gap':
      return 'Coverage gap';
    case 'crm_contact':
      return 'Contact';
    case 'crm_company':
      return 'Company';
    case 'crm_deal':
      return 'Deal';
    case 'repository':
      return 'Repository';
    case 'workspace':
      return 'Workspace';
    default:
      return targetType ? titleCaseWords(targetType) : 'Target';
  }
}

export function activityTargetIsClickable(targetType: string) {
  return [
    'task',
    'epic',
    'document',
    'support_conversation',
    'crm_contact',
    'crm_company',
    'crm_deal',
  ].includes(normalizeActivityTargetType(targetType));
}

export function formatAttentionWaitDuration(startIso?: string, endIso?: string) {
  if (!startIso) return '—';
  const start = new Date(startIso).getTime();
  const end = endIso ? new Date(endIso).getTime() : Date.now();
  if (!Number.isFinite(start) || !Number.isFinite(end)) return '—';

  const totalMins = Math.max(0, Math.floor((end - start) / 60000));
  if (totalMins === 0) return '<1m';
  const days = Math.floor(totalMins / 1440);
  const hours = Math.floor((totalMins % 1440) / 60);
  const mins = totalMins % 60;

  if (days > 0) {
    return hours > 0 ? `${days}d ${hours}h` : `${days}d`;
  }
  if (hours > 0) {
    return `${hours}h ${mins.toString().padStart(2, '0')}m`;
  }
  return `${mins}m`;
}

function titleCaseWords(value: string) {
  return value
    .replace(/_/g, ' ')
    .split(' ')
    .filter(Boolean)
    .map((word) => word.charAt(0).toUpperCase() + word.slice(1))
    .join(' ');
}

export function formatDuration(startIso?: string, endIso?: string) {
  if (!startIso || !endIso) return '\u2014';
  const ms = new Date(endIso).getTime() - new Date(startIso).getTime();
  if (Number.isNaN(ms) || ms < 0) return '\u2014';
  const totalSecs = Math.floor(ms / 1000);
  if (totalSecs < 60) return `${totalSecs}s`;
  const mins = Math.floor(totalSecs / 60);
  const secs = totalSecs % 60;
  if (mins < 60) return `${mins}m ${secs.toString().padStart(2, '0')}s`;
  const hours = Math.floor(mins / 60);
  const remMins = mins % 60;
  return `${hours}h ${remMins.toString().padStart(2, '0')}m`;
}

export function startOfDay(isoString?: string) {
  if (!isoString) return '';
  const date = new Date(isoString);
  if (Number.isNaN(date.getTime())) return '';
  date.setHours(0, 0, 0, 0);
  return date.toISOString();
}

export function formatDayGroupLabel(isoString: string) {
  const date = new Date(isoString);
  if (Number.isNaN(date.getTime())) return 'Unknown day';
  const today = new Date();
  today.setHours(0, 0, 0, 0);
  const diffDays = Math.round((today.getTime() - date.getTime()) / 86_400_000);
  const absolute = date.toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
  if (diffDays === 0) return `Today · ${absolute}`;
  if (diffDays === 1) return `Yesterday · ${absolute}`;
  return date.toLocaleDateString(undefined, {
    weekday: 'short',
    month: 'short',
    day: 'numeric',
    year: date.getFullYear() === today.getFullYear() ? undefined : 'numeric',
  });
}

export function buildExecutionFlowHref(item: AutomationTriggerExecutionListItem, workspaceSlug?: string) {
  if (item.reference_type === 'automation_rule' && item.reference_id) {
    return buildAutomationFlowsPath(workspaceSlug, {
      show_rule: item.reference_id,
      show_rule_title: item.reference_title || item.binding_title || item.trigger_title || 'Flow',
    });
  }
  if (item.manage_path) return item.manage_path;
  if (item.reference_id) {
    return buildAutomationFlowsPath(workspaceSlug, { target_id: item.reference_id });
  }
  return undefined;
}

export const activityTriggerNames: Record<string, string> = {
  support_chat: 'Support message',
  support_inactivity_follow_up: 'Follow-up timer',
  help_assistant: 'Help center question',
  'github.pull_request_merged': 'Pull request merged',
  cron: 'Schedule',
  dock_chat: 'Manual chat',
  'task.state_entered': 'Task state changed',
  manual: 'Manual',
};

// Keep runtime state for drill-down and filtering. Only explicit outcomes may
// override a finished support session or an idle chat in the timeline.
export function activityOutcome(item: AutomationTriggerExecutionListItem, status: string) {
  if (item.run_status === 'paused' && item.pause_reason === 'manual') return 'manual_pause';
  if (status === 'awaiting_reply' && item.outcome === 'blocked') return 'blocked';
  if (item.target_type === 'support_conversation' &&
      ['cancelled', 'completed', 'awaiting_reply'].includes(status)) {
    if (item.outcome === 'handed_off' || item.outcome === 'reply_sent') return item.outcome;
    if (item.results?.some(result => result.entity_type === 'support_conversation' &&
      result.action === 'Replied in' && result.entity_id === item.target_id)) return 'reply_sent';
  }
  return status;
}

export function activityAction(item: AutomationTriggerExecutionListItem, status: string) {
  switch (status) {
    case 'manual_pause': return item.manual_resume ? 'Resume' : 'Review';
    case 'awaiting_approval': return 'Review';
    case 'awaiting_auth': return 'Sign in';
    case 'awaiting_input': return item.last_step === 'request_user_input' ? 'Respond' : 'Review';
  }
}

export function describeActivity(item: AutomationTriggerExecutionListItem) {
  const targetType = normalizeActivityTargetType(item.target_type);
  const target = {
    targetType,
    typeLabel: activityTargetTypeLabel(targetType),
    key: item.target_key?.trim(),
    title: item.target_title?.trim(),
    clickable: Boolean(item.target_id) && activityTargetIsClickable(targetType),
  };
  const flow =
    item.binding_kind === 'automation_rule'
      ? item.reference_title?.trim() || item.binding_title?.trim() || 'Flow'
      : '';
  const trigger =
    activityTriggerNames[item.trigger_type || ''] ||
    item.trigger_title ||
    (item.trigger_type && titleCaseWords(item.trigger_type.replaceAll('.', ' '))) ||
    item.binding_title ||
    'Manual';
  let title = item.activity_title;
  let context = [target.key, target.title].filter(Boolean).join(' · ') || (targetType ? target.typeLabel : '');
  if (item.trigger_type === 'support_chat' && target.title) {
    title = target.title;
  } else if (target.targetType === 'support_conversation') {
    title ||=
      item.trigger_type === 'support_inactivity_follow_up'
        ? 'Check whether to follow up'
        : 'Review incoming support message';
  } else if (target.targetType === 'help_assistant_turn') {
    title ||= 'Help center question';
    context = 'Help center';
  } else if (item.trigger_type === 'dock_chat') {
    title = item.chat_title || title || 'Ask Agent chat';
  } else if (flow) {
    title ||= flow;
    if (item.pull_request_number)
      context = target.title
        ? `${target.title}#${item.pull_request_number}`
        : `Pull request #${item.pull_request_number}`;
  } else if (target.title && target.targetType !== 'workspace') {
    title ||= target.title;
    if (title === target.title) context = target.key || target.typeLabel;
  }
  if (!title && item.binding_kind === 'manual') {
    title =
      item.agent_name && item.agent_name !== 'Unknown agent' ? `Run ${item.agent_name}` : 'Manual agent run';
  }
  title ||= trigger;
  return { title, context, target, trigger, flow };
}
