import { beforeEach, describe, expect, it, vi } from 'vitest';

import { api } from '@/lib/api';
import { dockChatService } from '@/lib/services/dockChatService';

vi.mock('@/lib/api', () => ({
  api: {
    put: vi.fn(),
    post: vi.fn(),
  },
}));

it('marks only one result in the current workspace as seen', () => {
  void dockChatService.markSessionSeen('workspace-1', 'chat', 'chat-1', 'answer-2');
  expect(api.put).toHaveBeenCalledWith('/dock/seen/chat/chat-1?workspace_id=workspace-1', { result_id: 'answer-2' });
});

describe('dockChatService.createChat', () => {
  beforeEach(() => {
    vi.mocked(api.post).mockReset();
  });

  it('persists an execution choice on the initial chat creation request', () => {
    void dockChatService.createChat('workspace-1', '', undefined, undefined, true);

    expect(api.post).toHaveBeenCalledWith('/dock/chats?workspace_id=workspace-1', {
      title: '',
      execution_enabled: true,
    });
  });

  it('keeps new chats non-executing by default', () => {
    void dockChatService.createChat('workspace-1');

    expect(api.post).toHaveBeenCalledWith('/dock/chats?workspace_id=workspace-1', {
      title: '',
    });
  });
});
