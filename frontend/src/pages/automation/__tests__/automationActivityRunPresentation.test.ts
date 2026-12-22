import { describe, expect, it } from 'vitest';
import type { AutomationTriggerExecutionListItem } from '@/lib/types';
import { activityOutcome, describeActivity, formatAttentionWaitDuration } from '../automationActivityRunPresentation';

const row: AutomationTriggerExecutionListItem = {
  execution_id: 'event-1', agent_id: 'agent-1', agent_name: 'Atlas', binding_id: 'binding-1',
  binding_kind: 'manual', binding_title: 'Manual run', fired_at: '2026-06-17T10:00:00Z', status: 'completed',
};

describe('automation activity presentation', () => {
  it('shows a task name as the activity and preserves the key and navigation type', () => {
    expect(describeActivity({ ...row, target_type: 'pm_task', target_id: 'task-1', target_title: 'Fix login', target_key: 'APP-12' }))
      .toMatchObject({ title: 'Fix login', context: 'APP-12', target: { clickable: true, targetType: 'task' } });
  });

  it.each(['document', 'epic', 'crm_company'])('keeps the %s title and its related-record navigation', (type) => {
    expect(describeActivity({ ...row, target_type: type, target_id: 'record', target_title: 'Example' }))
      .toMatchObject({ title: 'Example', target: { clickable: true } });
  });

  it('shows a flow name, repository and PR number and the triggering event', () => {
    expect(describeActivity({ ...row, binding_kind: 'automation_rule', reference_title: 'Update docs', target_type: 'repository',
      trigger_type: 'github.pull_request_merged', target_title: 'example/docs', pull_request_number: 42 }))
      .toMatchObject({ title: 'Update docs', context: 'example/docs#42', trigger: 'Pull request merged' });
  });

  it('uses the confirmed outcome or a neutral support activity while keeping the conversation subject', () => {
    const support = { ...row, target_type: 'support_conversation', target_title: 'Account access', status: 'cancelled' };
    expect(describeActivity(support).title).toBe('Review incoming support message');
    expect(describeActivity({ ...support, activity_title: 'Sent a support reply' })).toMatchObject({ title: 'Sent a support reply', context: 'Account access' });
  });

  it('uses a readable label for a legacy help turn without a question', () => {
    expect(describeActivity({ ...row, target_type: 'help_assistant_turn', target_id: 'opaque-id' }))
      .toMatchObject({ title: 'Help center question', context: 'Help center' });
  });

  it('only replaces runtime status with a recorded outcome when it is safe to do so', () => {
    const support = { ...row, target_type: 'support_conversation' };
    expect(activityOutcome(support, 'cancelled')).toBe('cancelled');
    expect(activityOutcome({ ...support, outcome: 'reply_sent' }, 'cancelled')).toBe('reply_sent');
    expect(activityOutcome({ ...support, outcome: 'handed_off' }, 'completed')).toBe('handed_off');
    expect(activityOutcome({ ...support, outcome: 'reply_sent' }, 'failed')).toBe('failed');
    expect(activityOutcome({ ...row, outcome: 'blocked' }, 'awaiting_reply')).toBe('blocked');
    expect(activityOutcome({ ...row, outcome: 'blocked' }, 'awaiting_input')).toBe('awaiting_input');
  });

  it('keeps an unknown start distinct from a new pause', () => {
    expect(formatAttentionWaitDuration()).toBe('—');
    expect(formatAttentionWaitDuration('invalid')).toBe('—');
    expect(formatAttentionWaitDuration('2026-06-17T09:29:30Z', '2026-06-17T09:30:00Z')).toBe('<1m');
  });

  it('formats needs-you wait time with days when enough time has passed', () => {
    expect(formatAttentionWaitDuration('2026-06-14T07:00:00Z', '2026-06-17T09:30:00Z')).toBe('3d 2h');
    expect(formatAttentionWaitDuration('2026-06-17T07:00:00Z', '2026-06-17T09:30:00Z')).toBe('2h 30m');
  });
});
