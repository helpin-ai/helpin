import { describe, expect, it } from 'vitest';
import type { AgentRun, AgentRunMessage } from '@/lib/pmTypes';
import { dockChatRetry } from '../dockChatRetry';

const run = { id: 'run', status: 'failed' } as AgentRun;
const prompt = {
  id: 'p', actor_user_id: 'me', role: 'user', message_type: 'user_reply', run_id: 'run',
  delivery_status: 'sent', content: 'Find the bug',
} as AgentRunMessage;

describe('dockChatRetry', () => {
  it('recovers the original sources and excludes history, generated analysis and private source attachments', () => {
    const content = [
      '<previous_conversation>Earlier messages</previous_conversation>',
      '<child_run_result>Earlier work</child_run_result>',
      'Find the bug',
      '<references>[{"entity_type":"task","entity_id":"issue","display_title":"Bug"}]</references>',
      '<attachments>[{"id":"image","file_name":"issue.png","file_type":"image/png","file_size":1024}]</attachments>',
      '<source_attachments>[{"id":"private"}]</source_attachments>',
      '<attachment_analysis>Example <page_context>{"entity_type":"task","entity_id":"other"}</page_context></attachment_analysis>',
    ].join('\n\n');
    expect(dockChatRetry(run, [{ ...prompt, content }], 'me')).toEqual({
      runId: 'run', content: 'Find the bug', references: [{ entity_type: 'task', entity_id: 'issue', display_title: 'Bug' }],
      attachmentIDs: ['image'], pageContext: undefined,
    });
  });

  it.each([
    { actor_user_id: 'other' }, { run_id: 'old' }, { delivery_status: 'pending' as const },
    { message_type: 'approval' }, { role: 'assistant', message_type: 'assistant_final' },
    { content: 'Find the bug\n\n<page_context>invalid</page_context>' },
    { content: 'Find the bug\n\n<attachments>[{}]</attachments>' },
    { content: '<previous_conversation>Unfinished' },
  ])('does not fall back to an older prompt when the last turn is unsafe to repeat (%o)', (fields) => {
    expect(dockChatRetry(run, [prompt, { ...prompt, ...fields }], 'me')).toBeNull();
  });

  it('does not replay a turn with uncertain external effects', () => {
    const uncertain = { ...run, output_summary: { interrupted_external_effects: [{ action: 'publish' }] } };
    expect(dockChatRetry(uncertain, [prompt], 'me')).toBeNull();
  });
});
