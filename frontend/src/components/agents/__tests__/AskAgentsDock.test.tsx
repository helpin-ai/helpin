// @vitest-environment jsdom
import { isViewingNotificationTarget } from '@/lib/notificationView';
import React, { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { AskAgentsDock } from '../AskAgentsDock';
import { FlowBuilderDrawer } from '@/components/automation/FlowBuilderDrawer';
import { PageContextProvider } from '@/components/command-bar/pageContext';
import { TooltipProvider } from '@/components/ui/tooltip';
import { useWorkspaceStore } from '@/stores/workspaceStore';
import { useAuthStore } from '@/stores/authStore';
import { useDockStore } from '@/stores/dockStore';
import type { DockChat, DockChatDetail, DockRunSummary } from '@/lib/dockTypes';
import type { CommandBarPageContext, CommandBarPlanSummary } from '@/lib/pmTypes';
import type { FlowTemplateManifest } from '@/lib/pmTypes';

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
(globalThis as typeof globalThis & { ResizeObserver: typeof ResizeObserver }).ResizeObserver = class ResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
};
Object.defineProperty(URL, 'createObjectURL', { configurable: true, value: vi.fn(() => 'blob:clipboard-preview') });
Object.defineProperty(URL, 'revokeObjectURL', { configurable: true, value: vi.fn() });

const mocks = vi.hoisted(() => ({
  useWorkspaceAccess: vi.fn(),
  useAskAgentDefaults: vi.fn(),
  useDockPins: vi.fn(),
  aiPicker: vi.fn(() => null),
	toastError: vi.fn(),
	toastSuccess: vi.fn(),
  listChats: vi.fn(),
  markSessionSeen: vi.fn(),
  findSupportConversationChat: vi.fn(),
  findCoverageGapChat: vi.fn(),
  createChat: vi.fn(),
  getChat: vi.fn(),
  updateChat: vi.fn(),
  sendMessage: vi.fn(),
  chatRunSteering: vi.fn(),
  steerChatRun: vi.fn(),
  listMessages: vi.fn(),
  generateTitle: vi.fn(),
  getChatRun: vi.fn(),
  listChatRunEvents: vi.fn(),
  listChatRunInteractions: vi.fn(),
  resolveInteraction: vi.fn(),
  cancelChatRun: vi.fn(),
  pauseChatRun: vi.fn(),
  resumeChatRun: vi.fn(),
  listRuns: vi.fn(),
  getRunSnapshot: vi.fn(),
  listRunEvents: vi.fn(),
  listRunInteractions: vi.fn(),
  resolveRunInteraction: vi.fn(),
  sendRunMessage: vi.fn(),
  continueRun: vi.fn(),
  cancelRun: vi.fn(),
  startRunAuth: vi.fn(),
  cancelRunAuth: vi.fn(),
	getPublicShare: vi.fn(),
	createPublicShare: vi.fn(),
	revokePublicShare: vi.fn(),
  getPlan: vi.fn(),
  searchEntities: vi.fn(),
  uploadEditorFile: vi.fn(),
}));

// Profile queries have their own provider-backed tests; keep these dock tests
// focused on transcript, message correlation, and composer behavior.
vi.mock('@/components/agents/AIConnectionPicker', () => ({ AIConnectionPicker: mocks.aiPicker }));
vi.mock('@/hooks/queries/useAskAgentDefaults', () => ({ useAskAgentDefaults: mocks.useAskAgentDefaults }));
vi.mock('@/hooks/queries/useSession', async (importOriginal) => ({
  ...await importOriginal<typeof import('@/hooks/queries/useSession')>(),
  useWorkspaceAccess: mocks.useWorkspaceAccess,
}));
vi.mock('@/hooks/queries/useAIProfiles', () => ({ useAIProfiles: () => ({ data: [] }) }));
vi.mock('@/hooks/useWorkspaceMembers', () => ({
  useWorkspaceMembers: () => ({ members: [], loading: false }),
}));
// Voice capture is covered by the provider-backed DockInput voice tests.
vi.mock('@/hooks/useVoiceComposer', () => ({
  useVoiceComposer: () => ({ busy: false, microphone: null, feedback: null, cancel: vi.fn() }),
}));

vi.mock('@/components/agents/dock/useDockPins', () => ({ useDockPins: mocks.useDockPins }));

vi.mock('@/lib/helpin', () => ({ resetHelpinIdentity: vi.fn() }));

vi.mock('sonner', () => ({
	toast: {
		error: mocks.toastError,
		success: mocks.toastSuccess,
	},
}));

vi.mock('@/lib/services/dockChatService', () => ({
  dockChatService: {
    listChats: mocks.listChats,
    markSessionSeen: mocks.markSessionSeen,
    findSupportConversationChat: mocks.findSupportConversationChat,
    findCoverageGapChat: mocks.findCoverageGapChat,
    createChat: mocks.createChat,
    createFlowBuilder: mocks.createChat,
    getChat: mocks.getChat,
    updateChat: mocks.updateChat,
    sendMessage: mocks.sendMessage,
    chatRunSteering: mocks.chatRunSteering,
    steerChatRun: mocks.steerChatRun,
    listMessages: mocks.listMessages,
    generateTitle: mocks.generateTitle,
    getChatRun: mocks.getChatRun,
    listChatRunEvents: mocks.listChatRunEvents,
    listChatRunInteractions: mocks.listChatRunInteractions,
    resolveInteraction: mocks.resolveInteraction,
    cancelChatRun: mocks.cancelChatRun,
    pauseChatRun: mocks.pauseChatRun,
    resumeChatRun: mocks.resumeChatRun,
    listRuns: mocks.listRuns,
    getRunSnapshot: mocks.getRunSnapshot,
    listRunEvents: mocks.listRunEvents,
    listRunInteractions: mocks.listRunInteractions,
    resolveRunInteraction: mocks.resolveRunInteraction,
    sendRunMessage: mocks.sendRunMessage,
    continueRun: mocks.continueRun,
    runSteering: vi.fn().mockResolvedValue({ data: [], error: null }),
    cancelRun: mocks.cancelRun,
    startRunAuth: mocks.startRunAuth,
    cancelRunAuth: mocks.cancelRunAuth,
	getPublicShare: mocks.getPublicShare,
	createPublicShare: mocks.createPublicShare,
	revokePublicShare: mocks.revokePublicShare,
  },
}));

vi.mock('@/lib/services/commandBarService', () => ({
  commandBarService: {
    getPlan: mocks.getPlan,
  },
}));

vi.mock('@/components/docs/entitySearch', () => ({
  entityTypeLabel: (type: string) => ({
    task: 'Task', document: 'Doc', epic: 'Epic', contact: 'Contact', deal: 'Deal',
  })[type] ?? type,
  searchDocsEntityItems: mocks.searchEntities,
}));

vi.mock('@/hooks/useEditorImageUpload', () => ({
  uploadEditorFile: mocks.uploadEditorFile,
}));

const CHAT: DockChat = {
  id: 'chat-1',
  workspace_id: 'ws-1',
  user_id: 'user-1',
  title: 'Sprint questions',
  visibility: 'private',
  active_run_id: null,
  created_at: '2026-08-01T00:00:00Z',
  updated_at: '2026-08-01T00:00:00Z',
};

const DOCK_RUN: DockRunSummary = {
  run: {
    id: 'agent-run-1',
    workspace_id: 'ws-1',
    agent_id: 'agent-review',
    target_type: 'task',
    target_id: 'task-42',
    target_info: { task_key: 'HLP-42', title: 'Polish the agent dock' },
    status: 'paused',
    pause_reason: 'human_approval',
    updated_at: '2026-08-09T12:00:00Z',
  } as never,
  agent: { id: 'agent-review', name: 'Review Agent', preset_key: 'task_reviewer' },
  attention_kind: 'approval',
  last_activity_at: '2026-08-09T12:00:00Z',
};

function dockRunWithStatus(
  id: string,
  title: string,
  status: 'queued' | 'running' | 'paused' | 'completed' | 'failed' | 'cancelled',
  attentionKind?: DockRunSummary['attention_kind'],
): DockRunSummary {
  return {
    ...DOCK_RUN,
    run: {
      ...DOCK_RUN.run,
      id,
      status,
      pause_reason: attentionKind ? 'human_approval' : 'none',
      target_info: { task_key: id.toUpperCase(), title },
    } as never,
    agent: { ...DOCK_RUN.agent, id: `agent-${id}`, name: title },
    attention_kind: attentionKind,
    last_activity_at: `2026-08-09T12:00:0${id.length}Z`,
  };
}

function chatDetail(overrides: Partial<DockChatDetail> = {}): DockChatDetail {
  return { chat: CHAT, run: null, plan_ids: [], ...overrides };
}

let container: HTMLDivElement;
let root: Root;

beforeEach(() => {
  mocks.useWorkspaceAccess.mockReturnValue({ data: { modules: ['agents'], permissions: ['settings.read', 'settings.manage'] } });
  mocks.chatRunSteering.mockReset().mockResolvedValue({ data: [], error: null });
  mocks.steerChatRun.mockReset().mockImplementation(async (_ws, _chat, _run, command) => ({ data: { ...command, revision: 1, state: 'accepted' }, error: null }));
  mocks.useDockPins.mockReturnValue({ chats: [], runs: [], loading: false, pending: false, unavailable: false, togglePin: vi.fn(), removeArchivedChat: vi.fn() });
  mocks.useAskAgentDefaults.mockReturnValue({ data: { ai_profile_id: 'ask-default' }, isPending: false, isError: false, refetch: vi.fn() });
  container = document.createElement('div');
  document.body.appendChild(container);
  root = createRoot(container);
  localStorage.clear();
  sessionStorage.removeItem('helpin:agent-dock-drafts:ws-1');
  localStorage.setItem('helpin:agent-dock-selection:ws-1', JSON.stringify({ tab: 'chats', chatId: 'chat-1' }));
  useDockStore.setState({ transcriptView: 'timeline', collapsed: false, view: 'chat', tab: 'chats', workspaceId: null, activeChatId: null, activeRunId: null, chats: [], transcripts: {}, drafts: {}, lastAttentionIds: [] });
  useWorkspaceStore.setState({
    currentWorkspace: { id: 'ws-1', name: 'Acme' } as never,
  });
  useAuthStore.setState({ user: { id: 'user-1', email: 'owner@example.com' } as never });
  mocks.markSessionSeen.mockResolvedValue({ data: { seen: true }, error: null });
  mocks.listChats.mockResolvedValue({ data: { chats: [CHAT] }, error: null });
  mocks.findCoverageGapChat.mockResolvedValue({ data: null, error: null });
  mocks.findSupportConversationChat.mockResolvedValue({ data: null, error: null });
  mocks.createChat.mockResolvedValue({ data: null, error: 'not configured' });
  mocks.listRuns.mockResolvedValue({ data: { runs: [], attention_count: 0 }, error: null });
  mocks.getChat.mockResolvedValue({ data: chatDetail(), error: null });
  mocks.listMessages.mockResolvedValue({ data: { messages: [], next_before: null }, error: null });
  mocks.getChatRun.mockResolvedValue({ data: null, error: null });
  mocks.generateTitle.mockResolvedValue({ data: null, error: null });
  mocks.getRunSnapshot.mockResolvedValue({
    data: { id: 'agent-run-1', status: 'paused', pause_reason: 'human_approval', stream_state_snapshot: null },
    error: null,
  });
  mocks.listRunEvents.mockResolvedValue({ data: { events: [], next_sequence_no: 0 }, error: null });
  mocks.listRunInteractions.mockResolvedValue({ data: { interactions: [] }, error: null });
  mocks.listChatRunEvents.mockResolvedValue({ data: { events: [], next_sequence_no: 0 }, error: null });
  mocks.listChatRunInteractions.mockResolvedValue({ data: { interactions: [] }, error: null });
  mocks.getPlan.mockResolvedValue({ data: null, error: null });
  mocks.searchEntities.mockResolvedValue({ items: [], error: null });
  mocks.uploadEditorFile.mockResolvedValue({ attachmentId: 'attachment-clipboard-1', publicUrl: '/clipboard.png' });
	mocks.getPublicShare.mockResolvedValue({ data: null, error: null });
	mocks.createPublicShare.mockResolvedValue({ data: { token: 'share-token', url: 'https://helpin.ai/shared/share-token' }, error: null });
	mocks.revokePublicShare.mockResolvedValue({ data: null, error: null });
	Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: vi.fn().mockResolvedValue(undefined) } });
});

afterEach(() => {
  act(() => {
    root.unmount();
  });
  container.remove();
  document.body.innerHTML = '';
  useWorkspaceStore.setState({ currentWorkspace: null });
  useAuthStore.setState({ user: null });
  vi.clearAllMocks();
});

async function renderDock() {
  await act(async () => {
    root.render(
      <TooltipProvider>
        <PageContextProvider>
          <AskAgentsDock />
        </PageContextProvider>
      </TooltipProvider>,
    );
  });
  await flush();
}

it('starts a custom flow with the Ask Agent composer under the introduction and switches to chat on submit', async () => {
  mocks.createChat.mockImplementation(() => new Promise(() => {}));
  await act(async () => {
    root.render(
      <TooltipProvider>
        <PageContextProvider>
          <FlowBuilderDrawer workspaceId="ws-1" open onOpenChange={vi.fn()} agents={[]} workflows={[]} onSaved={vi.fn()} initialBrief="Summarize our work every Monday" />
        </PageContextProvider>
      </TooltipProvider>,
    );
  });
  const textarea = document.body.querySelector<HTMLTextAreaElement>('textarea')!;
  await waitForCondition(() => textarea.value === 'Summarize our work every Monday', 'initial flow brief was not inserted');
  expect(textarea.value).toBe('Summarize our work every Monday');
  expect(document.body.textContent).toContain('What would you like to automate?');
  expect(document.querySelector('[data-chat-composer-placement="intro"]')?.contains(textarea)).toBe(true);
  expect(document.querySelector('[data-composer-actions]')).not.toBeNull();
  await act(async () => {
    textarea.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
  });
  expect(mocks.createChat).toHaveBeenCalledTimes(1);
  expect(document.querySelector('[data-chat-composer-placement="intro"]')).toBeNull();
  expect(document.body.textContent).toContain('Summarize our work every Monday');
});

it('tracks an open flow builder for notification suppression and releases it when closed', async () => {
  const focus = vi.spyOn(document, 'hasFocus').mockReturnValue(true);
  const visibility = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible');
  const detail = chatDetail({ run: { id: 'builder-run', status: 'paused' } as DockChatDetail['run'] });
  mocks.createChat.mockResolvedValue({ data: CHAT, error: null });
  mocks.getChat.mockResolvedValue({ data: detail, error: null });
  mocks.sendMessage.mockResolvedValue({ data: detail, error: null });
  const renderBuilder = (open: boolean) => <TooltipProvider><PageContextProvider>
    <FlowBuilderDrawer workspaceId="ws-1" open={open} onOpenChange={vi.fn()} agents={[]} workflows={[]} onSaved={vi.fn()} template={{ key: 'review_merged_prs', name: 'Review merged PRs' } as FlowTemplateManifest} />
  </PageContextProvider></TooltipProvider>;
  try {
    await act(async () => root.render(renderBuilder(true)));
    await waitForCondition(() => isViewingNotificationTarget('ws-1', 'chat', CHAT.id), 'flow builder was not registered as visible');
    await waitForCondition(() => isViewingNotificationTarget('ws-1', 'run', 'builder-run'), 'flow run was not registered after loading');
    await act(async () => root.render(renderBuilder(false)));
    expect(isViewingNotificationTarget('ws-1', 'chat', CHAT.id)).toBe(false);
    expect(isViewingNotificationTarget('ws-1', 'run', 'builder-run')).toBe(false);
  } finally {
    focus.mockRestore();
    visibility.mockRestore();
  }
});

it('shows a failed template run instead of leaving the flow builder blank', async () => {
  const failed = chatDetail({ run: { id: 'failed-builder', status: 'failed', error_message: 'Required skill tool is unavailable' } as DockChatDetail['run'] });
  mocks.createChat.mockResolvedValue({ data: CHAT, error: null });
  mocks.getChat.mockResolvedValue({ data: failed, error: null });
  mocks.sendMessage.mockResolvedValue({ data: failed, error: null });
  await act(async () => {
    root.render(
      <TooltipProvider>
        <PageContextProvider>
          <FlowBuilderDrawer workspaceId="ws-1" open onOpenChange={vi.fn()} agents={[]} workflows={[]} onSaved={vi.fn()} template={{ key: 'review_merged_prs', name: 'Review merged PRs' } as FlowTemplateManifest} />
        </PageContextProvider>
      </TooltipProvider>,
    );
  });
  await waitForCondition(() => mocks.sendMessage.mock.calls.length === 1, 'template setup was not submitted');
  await waitForCondition(() => document.querySelector('[role="alert"]') !== null, 'failed template run was not shown');
  expect(document.querySelector('[role="alert"]')?.textContent).toContain('The agent couldn’t complete this request');
  expect(document.querySelector('[data-chat-composer-placement="intro"]')).toBeNull();
});

async function renderDockWithHiddenTrigger() {
  await act(async () => {
    root.render(
      <TooltipProvider>
        <PageContextProvider>
          <AskAgentsDock hideCollapsedTrigger />
        </PageContextProvider>
      </TooltipProvider>,
    );
  });
  await flush();
}

async function renderEmbeddedDock(
  requiredPageContext: CommandBarPageContext,
  onClose = vi.fn(),
  active = true,
) {
  await act(async () => {
    root.render(
      <TooltipProvider>
        <PageContextProvider>
          <AskAgentsDock
            presentation="embedded"
            requiredPageContext={requiredPageContext}
            associatedSupportConversationId={requiredPageContext.entity_type === 'support_coverage_gap' ? undefined : requiredPageContext.entity_id}
            associatedCoverageGapId={requiredPageContext.entity_type === 'support_coverage_gap' ? requiredPageContext.entity_id : undefined}
            active={active}
            onClose={onClose}
          />
        </PageContextProvider>
      </TooltipProvider>,
    );
  });
  await flush();
}

async function flush() {
  await act(async () => {
    await Promise.resolve();
  });
}

async function waitForText(text: string) {
  for (let i = 0; i < 10; i += 1) {
    if (document.body.textContent?.includes(text)) return;
    await flush();
  }
  throw new Error(`Missing text: ${text}`);
}

async function waitForCondition(condition: () => boolean, message: string) {
  for (let i = 0; i < 20; i += 1) {
    if (condition()) return;
    await act(async () => {
      await new Promise((resolve) => window.setTimeout(resolve, 0));
    });
  }
  throw new Error(message);
}

function dockTextarea(): HTMLTextAreaElement {
  const textarea = document.body.querySelector('[data-helpin-dock] textarea');
  if (!textarea) throw new Error('dock textarea not found');
  return textarea as HTMLTextAreaElement;
}

async function waitForComposerFocus() {
  for (let i = 0; i < 10; i += 1) {
    const textarea = dockTextarea();
    if (document.activeElement === textarea) return;
    await act(async () => {
      await new Promise((resolve) => window.setTimeout(resolve, 0));
    });
  }
  expect(document.activeElement).toBe(dockTextarea());
}

function setTextareaValue(textarea: HTMLTextAreaElement, value: string) {
  const setter = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')?.set;
  setter?.call(textarea, value);
  textarea.dispatchEvent(new Event('input', { bubbles: true }));
}

describe('AskAgentsDock', () => {
  it('explains a denied connection and retries the delivered question without sending the current draft', async () => {
    useWorkspaceStore.setState({ currentWorkspace: { id: 'ws-1', slug: 'acme' } as never });
    const run = { ...DOCK_RUN.run, status: 'failed' as const, pause_reason: 'none' as const,
      error_message: 'connect MCP server "logs": calling "initialize": Forbidden https://private.invalid' };
    const prompt = {
      id: 'question', role: 'user', actor_user_id: 'user-1', client_message_id: 'original', delivery_status: 'sent',
      workspace_id: 'ws-1', run_id: run.id, dock_chat_id: CHAT.id, created_at: CHAT.created_at,
      content: 'List merged PRs\n\n<page_context>{"entity_type":"task","entity_id":"t1"}</page_context>',
      message_type: 'prompt', sequence_no: 1, dock_chat_sequence: 1,
    };
    mocks.getChat.mockResolvedValue({ data: chatDetail({ run }), error: null });
    mocks.listMessages.mockResolvedValue({ data: { next_before: null, messages: [prompt] }, error: null });
    await renderDock();
    await waitForText('The logs connection denied access');
    const alert = document.querySelector('[role="alert"]')!;
    expect(alert.textContent).not.toContain('private.invalid');
    expect(alert.querySelector('a')?.getAttribute('href')).toBe('/w/acme/settings/external-tools?tab=mcp');
    expect(mocks.sendMessage).not.toHaveBeenCalled();
    await act(async () => setTextareaValue(dockTextarea(), 'My next question'));
    const next = chatDetail({ run: { ...run, id: 'next', status: 'running' } });
    mocks.getChat.mockResolvedValue({ data: next, error: null });
    mocks.sendMessage.mockResolvedValue({ data: next, error: null });
    await act(async () => alert.querySelector('button')!.click());
    expect(mocks.sendMessage).toHaveBeenCalledTimes(1);
    const [workspaceId, chatId, request] = mocks.sendMessage.mock.calls[0];
    expect([workspaceId, chatId]).toEqual(['ws-1', 'chat-1']);
    expect(request).toMatchObject({
      retry_of_run_id: run.id, content: 'List merged PRs', page_context: { entity_type: 'task', entity_id: 't1' },
    });
    expect(request.client_message_id).toBeTruthy();
    expect(request.client_message_id).not.toBe('original');
    expect(dockTextarea().value).toBe('My next question');
    expect(document.querySelector('[role="alert"]')).toBeNull();
  });

  it('replaces live progress with a failure and recovers a delayed delivery acknowledgement', async () => {
    const run = { ...DOCK_RUN.run, status: 'running' as const, pause_reason: 'none' as const };
    const prompt = {
      id: 'question', role: 'user', actor_user_id: 'user-1', delivery_status: 'pending', run_id: run.id,
      content: 'Find recent changes', message_type: 'prompt', sequence_no: 1, dock_chat_sequence: 1, created_at: CHAT.created_at,
    };
    mocks.getChat.mockResolvedValue({ data: chatDetail({ run }), error: null });
    mocks.listMessages.mockResolvedValue({ data: { messages: [prompt] }, error: null });
    await renderDock();
    await waitForText('Find recent changes');
    expect(document.querySelector('[role="alert"]')).toBeNull();
    mocks.getChat.mockResolvedValue({ data: chatDetail({ run: { ...run, status: 'failed', error_message: 'context deadline exceeded' } }), error: null });
    mocks.listMessages.mockResolvedValue({ data: { messages: [{ ...prompt, delivery_status: 'sent' }] }, error: null });
    await act(async () => {
      window.dispatchEvent(new CustomEvent('agent_run-updated', { detail: { entity_id: run.id } }));
      await new Promise((resolve) => setTimeout(resolve, 150));
    });
    await waitForCondition(() => !!document.querySelector('[role="alert"] button'), 'Retry did not appear');
    expect(document.querySelector('[role="alert"]')?.textContent).toContain('The request timed out');
    expect(document.querySelector('[data-agent-live-status-region]')).toBeNull();
    expect(mocks.sendMessage).not.toHaveBeenCalled();
  });

  it('shows a private failure without exposing the diagnostic or replaying another person’s prompt', async () => {
    const run = { ...DOCK_RUN.run, status: 'failed' as const, error_message: 'unknown failure with private diagnostic' };
    mocks.getChat.mockResolvedValue({ data: chatDetail({ run }), error: null });
    mocks.listMessages.mockResolvedValue({ data: { messages: [{
      id: 'question', role: 'user', actor_user_id: 'user-2', delivery_status: 'sent', run_id: run.id, content: 'What changed?',
      message_type: 'prompt', sequence_no: 1, dock_chat_sequence: 1, created_at: CHAT.created_at,
    }] }, error: null });
    await renderDock();
    await waitForText('The agent stopped before answering');
    const alert = document.querySelector('[role="alert"]')!;
    expect(alert.textContent).not.toContain('private diagnostic');
    expect(alert.textContent).toContain('Try sending your message again');
    expect(alert.querySelector('button')).toBeNull();
  });

  it('shows skipped tools without calling a successful answer a failure or linking restricted settings', async () => {
    useWorkspaceStore.setState({ currentWorkspace: { id: 'ws-1', slug: 'acme' } as never });
    mocks.useWorkspaceAccess.mockReturnValue({ data: { modules: ['agents'], permissions: ['settings.read'] } });
    const run = { ...DOCK_RUN.run, status: 'completed' as const, output_summary: {
      agent_runtime_omitted_mcp_servers: ['calendar'], agent_runtime_unavailable_mcp_servers: ['logs', 'calendar', 'https://private.invalid'],
    } };
    mocks.getChat.mockResolvedValue({ data: chatDetail({ run }), error: null });
    await renderDock();
    await waitForText('Ask a workspace admin to check the connection');
    expect(document.body.textContent).toContain('The agent couldn’t use calendar, logs.');
    expect(document.body.textContent).not.toContain('private.invalid');
    expect(document.body.textContent).not.toContain('Review connection');
    expect(document.querySelector('[role="alert"]')).toBeNull();
  });

  it('shows a private Slack chat with its source, parent quote, and normal timeline', async () => {
    const permalink = 'https://example.slack.com/archives/C123/p1710000000000001';
    const chat: DockChat = {
      ...CHAT, title: 'Slack · Review checklist', slack_thread: true, slack_channel_label: '#team',
      slack_permalink: permalink, slack_parent_excerpt: 'The checklist has two open items.', slack_parent_author: 'Alex',
    };
    mocks.listChats.mockResolvedValue({ data: { chats: [chat] }, error: null });
    mocks.getChat.mockResolvedValue({ data: chatDetail({ chat }), error: null });
    const turn = { workspace_id: 'ws-1', run_id: 'run-1', dock_chat_id: chat.id, created_at: '2026-08-01T00:00:00Z' };
    mocks.listMessages.mockResolvedValue({ data: { next_before: null, messages: [
      { ...turn, id: 'question', role: 'user', content: 'Which items are blocked?', message_type: 'prompt', sequence_no: 1, dock_chat_sequence: 1 },
      { ...turn, id: 'work:answer', role: 'assistant', content: '', message_type: 'status', sequence_no: 2, dock_chat_sequence: 2,
        dock_work_summary: { message_id: 'answer', duration_ms: 3000, activity_count: 2 } },
      { ...turn, id: 'answer', role: 'assistant', content: 'The invite flow is blocked.', message_type: 'assistant_final', sequence_no: 3, dock_chat_sequence: 3 },
    ] }, error: null });
    await renderDock();
    await waitForText('The invite flow is blocked.');
    expect(document.querySelector('blockquote')?.textContent).toContain('The checklist has two open items.');
    expect(document.querySelector('blockquote strong')?.textContent).toBe('Alex');
    expect(document.querySelector('[data-dock-work-disclosure] button')?.textContent).toContain('Work completed');
    const header = document.querySelector('[data-dock-header]')!;
    const link = header.querySelector('a[aria-label="Open Slack thread"]');
    expect(link?.getAttribute('href')).toBe(permalink);
    expect(link?.getAttribute('target')).toBe('_blank');
    expect(link?.nextElementSibling?.getAttribute('aria-label')).toBe('Conversation view');
    expect(header.textContent).toContain('Review checklist · Slack #team');
    expect(document.querySelector('[aria-label="Review checklist · Slack #team, Idle"]')).not.toBeNull();
    expect(document.querySelector('textarea')?.placeholder).toBe('Continue privately in Helpin…');
  });

  it('explains a failed Slack turn without a source link or recorded work', async () => {
    const chat: DockChat = { ...CHAT, title: 'Slack · done', slack_thread: true, active_run_status: 'failed' };
    const run = { ...DOCK_RUN.run, status: 'failed' as const };
    const reason = 'The agent needs a tool that is unavailable.';
    mocks.listChats.mockResolvedValue({ data: { chats: [chat] }, error: null });
    mocks.getChat.mockResolvedValue({ data: chatDetail({ chat, run, slack_failure_reason: reason }), error: null });
    await renderDock();
    await waitForText(reason);
    expect(document.querySelector('[data-dock-header]')?.textContent).toContain('Thread link unavailable');
    expect(document.querySelector('a[aria-label="Open Slack thread"]')).toBeNull();
    expect(document.querySelector('[aria-label="Slack · done, Failed"]')).not.toBeNull();
    expect(document.querySelector('[role="alert"]')?.textContent).toContain('Agent failed before answering');
    expect(document.querySelector('[data-dock-work-disclosure]')).toBeNull();
  });

  it.each(['icon', 'attention', 'notification'])('opens an off-page Ask Agent approval through its %s', async (entry) => {
    const run = { ...DOCK_RUN.run, id: 'ask-run', dock_chat_id: 'older-chat', target_type: 'workspace', target_info: undefined };
    const chat = { ...CHAT, id: 'older-chat', title: 'Earlier investigation', active_run_id: run.id };
    mocks.listRuns.mockResolvedValue({ data: { runs: [{ ...DOCK_RUN, run }], attention_count: 1 }, error: null });
    mocks.getChat.mockImplementation(async (_workspaceId, chatId) => ({ data: chatId === chat.id ? chatDetail({ chat, run }) : chatDetail(), error: null }));
    mocks.getChatRun.mockResolvedValue({ data: run, error: null });
    mocks.listChatRunInteractions.mockResolvedValue({ data: { interactions: [{
      id: 'ask-approval', interaction_kind: 'approval_request', status: 'pending',
      request_schema_version: '1', request_payload: { title: 'Approve earlier investigation' },
    }] }, error: null });
    await renderDock();
    const icon = document.body.querySelector<HTMLButtonElement>('[aria-label="Open Ask Agent conversation, Approve"]');
    expect(icon).not.toBeNull();
    expect(icon?.querySelector('[data-agent-dock-trigger-status-dot]')?.getAttribute('style')).toContain('217, 119, 6');
    expect(document.body.querySelector('[aria-label="1 agent need your attention"]')).not.toBeNull();
    await act(async () => {
      if (entry === 'notification') window.dispatchEvent(new CustomEvent('helpin:ask-agents', { detail: { chatId: chat.id } }));
      else if (entry === 'attention') document.body.querySelector<HTMLButtonElement>('[aria-label="1 agent need your attention"]')?.click();
      else icon?.click();
    });
    await waitForText('Approve earlier investigation');
    expect(useDockStore.getState().activeChatId).toBe(chat.id);
    expect(useDockStore.getState().tab).toBe('chats');
    expect(mocks.getChat).toHaveBeenCalledWith('ws-1', chat.id, expect.any(AbortSignal));
    expect(mocks.getRunSnapshot).not.toHaveBeenCalled();
    expect(document.body.querySelector('[data-dock-interaction-overlay]')?.textContent).toContain('Approve earlier investigation');
  });

  it('keeps the first message visible while a newly created chat starts its run', async () => {
    const createdChat = { ...CHAT, id: 'chat-new', title: '', active_run_id: null };
    let resolveSend: ((value: { data: DockChatDetail; error: null }) => void) | undefined;
    mocks.createChat.mockResolvedValue({ data: createdChat, error: null });
    mocks.sendMessage.mockImplementation(() => new Promise((resolve) => {
      resolveSend = resolve;
    }));

    await renderDock();
    await act(async () => {
      window.dispatchEvent(new CustomEvent('helpin:ask-agents', {
        detail: { mode: 'compose', intent: 'new_chat' },
      }));
    });

    await act(async () => {
      setTextareaValue(dockTextarea(), 'Investigate the workspace');
      dockTextarea().dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    });
    await waitForCondition(() => mocks.sendMessage.mock.calls.length === 1, 'new chat message was not sent');

    expect(document.body.textContent).toContain('Investigate the workspace');
    expect(document.body.textContent).not.toContain('Ask a question about your workspace, or describe work for an agent to do.');

    const composerBeforeAcceptance = dockTextarea();
    const scrollBeforeAcceptance = document.querySelector('[data-agent-dock-chat-scroll]');
    expect(document.body.textContent).not.toContain('Loading chat…');
    mocks.listChats.mockResolvedValue({ data: { chats: [createdChat] }, error: null });
    await act(async () => {
      resolveSend?.({ data: chatDetail({ chat: createdChat }), error: null });
    });
    expect(dockTextarea()).toBe(composerBeforeAcceptance);
    expect(document.querySelector('[data-agent-dock-chat-scroll]')).toBe(scrollBeforeAcceptance);
    expect(document.body.textContent).toContain('Investigate the workspace');
    expect(document.body.textContent).not.toContain('Loading chat…');
    await act(async () => window.dispatchEvent(new CustomEvent('helpin:ask-agents', {
      detail: { mode: 'compose', intent: 'new_chat' },
    })));
    expect(dockTextarea()).not.toBe(composerBeforeAcceptance);
    expect(document.body.textContent).not.toContain('Investigate the workspace');
  });

  it('renders a cached transcript immediately and keeps it when refresh fails', async () => {
    useDockStore.setState({
      workspaceId: 'ws-1',
      chats: [CHAT],
      activeChatId: CHAT.id,
      transcripts: {
        [CHAT.id]: {
          detail: chatDetail(),
          messages: [{ id: 'cached-message', role: 'assistant', content: 'Cached answer', created_at: '2026-08-18T12:00:00Z' }],
          nextBefore: null,
        },
      },
    } as never);
    mocks.getChat.mockResolvedValue({ data: null, error: 'Network unavailable' });
    mocks.listMessages.mockResolvedValue({ data: null, error: 'Network unavailable' });

    await renderDock();
    await waitForText('Cached answer');
    expect(document.body.textContent).not.toContain('Loading chat…');
    await waitForText('Couldn’t refresh this conversation');
    expect(document.body.textContent).toContain('Retry');
  });

  it('shows attachment types before opening a file picker', async () => {
    await renderDock();
    await waitForText('Sprint questions');

    await act(async () => {
      document.body.querySelector<HTMLButtonElement>('[aria-label="Attach files"]')?.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, button: 0 }));
    });

    await waitForText('Images & videos');
    await waitForText('Documents');

    const menu = document.body.querySelector<HTMLElement>('[data-slot="dropdown-menu-content"]');
    expect(menu?.className).toContain('z-[70]');
    const formatLabels = Array.from(menu?.querySelectorAll<HTMLElement>('.text-muted-foreground') ?? []);
    expect(formatLabels).toHaveLength(2);
    expect(formatLabels.every((element) => element.className.includes('whitespace-nowrap'))).toBe(true);
  });

  it('labels the attachment control with a visible tooltip', async () => {
    await renderDock();
    await waitForText('Sprint questions');

    const attachButton = document.body.querySelector<HTMLButtonElement>('[aria-label="Attach files"]');
    const tooltipTrigger = attachButton?.closest<HTMLElement>('[data-slot="tooltip-trigger"]');
    expect(tooltipTrigger).not.toBeNull();

    await act(async () => {
      tooltipTrigger?.dispatchEvent(new PointerEvent('pointermove', { bubbles: true, pointerType: 'mouse' }));
      await new Promise((resolve) => window.setTimeout(resolve, 350));
    });
    const tooltip = Array.from(document.body.querySelectorAll<HTMLElement>('[data-slot="tooltip-content"]'))
      .find((element) => element.textContent?.includes('Attach files'));
    expect(tooltip?.className).toContain('z-[70]');
  });

  it('uploads images pasted into the Ask composer', async () => {
    await renderDock();
    await waitForText('Sprint questions');

    const firstImage = new File(['clipboard image'], 'screenshot.png', { type: 'image/png' });
    const secondImage = new File(['clipboard image'], 'diagram.webp', { type: 'image/webp' });
    const textFile = new File(['ignore me'], 'notes.txt', { type: 'text/plain' });
    mocks.uploadEditorFile
      .mockResolvedValueOnce({ attachmentId: 'attachment-clipboard-1', publicUrl: '/clipboard-1.png' })
      .mockResolvedValueOnce({ attachmentId: 'attachment-clipboard-2', publicUrl: '/clipboard-2.webp' });
    const paste = new Event('paste', { bubbles: true, cancelable: true });
    Object.defineProperty(paste, 'clipboardData', { value: { files: [firstImage, textFile, secondImage] } });

    await act(async () => {
      dockTextarea().dispatchEvent(paste);
    });
    await waitForCondition(() => mocks.uploadEditorFile.mock.calls.length === 2, 'Pasted images were not uploaded');

    expect(paste.defaultPrevented).toBe(true);
    expect(mocks.uploadEditorFile).toHaveBeenNthCalledWith(1, firstImage, expect.objectContaining({
      workspaceId: 'ws-1',
      entityType: 'editor_upload',
      private: true,
    }));
    expect(mocks.uploadEditorFile).toHaveBeenNthCalledWith(2, secondImage, expect.any(Object));
    await waitForText('screenshot.png');
    await waitForText('diagram.webp');
  });

  it('leaves ordinary text paste to the Ask composer', async () => {
    await renderDock();
    await waitForText('Sprint questions');

    const paste = new Event('paste', { bubbles: true, cancelable: true });
    Object.defineProperty(paste, 'clipboardData', { value: { files: [], getData: () => 'Pasted text' } });
    await act(async () => {
      dockTextarea().dispatchEvent(paste);
    });

    expect(paste.defaultPrevented).toBe(false);
    expect(mocks.uploadEditorFile).not.toHaveBeenCalled();
  });

  it('turns a long text paste into a private text attachment', async () => {
    await renderDock();
    await waitForText('Sprint questions');

    const longText = 'A'.repeat(10_001);
    const paste = new Event('paste', { bubbles: true, cancelable: true });
    Object.defineProperty(paste, 'clipboardData', { value: { files: [], getData: (type: string) => type === 'text/plain' ? longText : '' } });
    await act(async () => {
      dockTextarea().dispatchEvent(paste);
    });
    await waitForCondition(() => mocks.uploadEditorFile.mock.calls.length === 1, 'Long pasted text was not attached');

    const pastedFile = mocks.uploadEditorFile.mock.calls[0]?.[0] as File;
    expect(paste.defaultPrevented).toBe(true);
    expect(pastedFile.name).toBe('Pasted text.txt');
    expect(pastedFile.type).toBe('text/plain');
    expect(await pastedFile.text()).toBe(longText);
    await waitForCondition(
      () => document.body.querySelector<HTMLButtonElement>('button[title="Send"]')?.disabled === false,
      'Attachment-only message did not enable Send',
    );
  });


  it('stays hidden when collapsed in support but opens from the global sidebar event', async () => {
    useDockStore.setState({ collapsed: true });
    await renderDockWithHiddenTrigger();
    expect(document.body.querySelector('[aria-label="Agent dock"]')).toBeNull();

    await act(async () => {
      window.dispatchEvent(new CustomEvent('helpin:ask-agents', { detail: { mode: 'runs' } }));
    });
    await waitForCondition(
      () => document.body.querySelector('[aria-label="Agent runs and chats"]') !== null,
      'global Ask Agents panel did not open',
    );
    expect(useDockStore.getState().collapsed).toBe(false);
  });

  it('opens a saved gap thread with source links without executing a run', async () => {
    useWorkspaceStore.setState({ currentWorkspace: { id: 'ws-1', name: 'Acme', slug: 'workspace' } as never });
    const gapChat: DockChat = { ...CHAT, coverage_gap_id: 'gap-1', initial_context: {
      content: 'Customers need invoice corrections. The help center has no correction process.',
      captured_at: '2026-09-30T10:00:00Z',
      references: [{ entity_type: 'support_conversation', entity_id: 'conv-42', display_title: 'Invoice correction request' }],
    } };
    mocks.listChats.mockResolvedValue({ data: { chats: [gapChat] }, error: null });
    mocks.getChat.mockResolvedValue({ data: chatDetail({ chat: gapChat }), error: null });
    await renderEmbeddedDock({ entity_type: 'support_coverage_gap', entity_id: 'gap-1', display_title: 'Invoice corrections' });
    await waitForCondition(() => document.body.textContent?.includes('The help center has no correction process.') ?? false, 'saved findings missing');
    expect(document.body.querySelector('a[href="/w/workspace/support/conv-42"]')).not.toBeNull();
    expect(document.body.textContent).toContain('Prepare a fix');
    expect(document.body.querySelector('[aria-label="Remove document context"]')).toBeNull();
    expect(document.body.querySelector('[data-dock-context-chip]')?.textContent).toBe('Coverage gap');
    expect(document.body.querySelector('textarea')).not.toBeNull();
    expect(mocks.createChat).not.toHaveBeenCalled();
    expect(mocks.sendMessage).not.toHaveBeenCalled();
  });

  it('reopens the chat associated with the active support conversation', async () => {
    const supportContext: CommandBarPageContext = {
      entity_type: 'support_conversation',
      entity_id: 'conv-42',
      display_title: 'Refund request',
    };
    const associatedChat = { ...CHAT, id: 'chat-support', support_conversation_id: 'conv-42' };
    mocks.listChats.mockResolvedValue({ data: { chats: [CHAT, associatedChat] }, error: null });
		mocks.getChat.mockImplementation(async (_workspaceId, chatId) => ({
			data: chatDetail({ chat: chatId === associatedChat.id ? associatedChat : CHAT }),
			error: null,
		}));

    await renderEmbeddedDock(supportContext);
    await waitForCondition(
      () => mocks.getChat.mock.calls.some((call) => call[1] === 'chat-support'),
      'associated support chat was not selected',
    );

		expect(useDockStore.getState().activeChatId).toBe('chat-1');
    expect(mocks.createChat).not.toHaveBeenCalled();
  });

  it('describes support-specific agent capabilities in an empty conversation chat', async () => {
    const supportContext: CommandBarPageContext = {
      entity_type: 'support_conversation',
      entity_id: 'conv-42',
      display_title: 'Refund request',
    };
    const associatedChat = { ...CHAT, support_conversation_id: 'conv-42' };
    mocks.listChats.mockResolvedValue({ data: { chats: [associatedChat] }, error: null });

    await renderEmbeddedDock(supportContext);
    await waitForText('Ask about this conversation, draft a reply, investigate the issue, or have an agent take the next step.');
    await waitForText('Draft a reply');
    await waitForText('Investigate the issue');
    await waitForText('Add context');
    expect(document.body.textContent).not.toContain('Press / to open');
  });

  it('keeps the first support message visible while creating and starting the chat', async () => {
    const context: CommandBarPageContext = {
      entity_type: 'support_conversation', entity_id: 'conv-new', display_title: 'New request',
    };
    const chat = { ...CHAT, id: 'chat-new', title: '', support_conversation_id: 'conv-new' };
    let create!: () => void;
    let accept!: () => void;
    let finishInitialFetch!: () => void;
    mocks.createChat.mockImplementation(() => new Promise((resolve) => {
      create = () => resolve({ data: chat, error: null });
    }));
    mocks.getChat.mockImplementation(() => new Promise((resolve) => {
      finishInitialFetch = () => resolve({ data: chatDetail({ chat }), error: null });
    }));
    mocks.sendMessage.mockImplementation((_workspace, _chat, payload) => new Promise((resolve) => {
      accept = () => resolve({ data: chatDetail({
        chat: { ...chat, active_run_id: 'support-run-1' },
        run: { id: 'support-run-1', status: 'running', pause_reason: 'none' } as never,
        accepted_message: {
          id: 'accepted-1', workspace_id: 'ws-1', run_id: 'support-run-1', dock_chat_id: chat.id,
          dock_chat_sequence: 1, client_message_id: payload.client_message_id,
          role: 'user', content: payload.content, message_type: 'prompt', sequence_no: 1,
          created_at: new Date().toISOString(), delivery_status: 'sent',
        },
      }), error: null });
    }));
    await renderEmbeddedDock(context);
    await act(async () => {
      setTextareaValue(dockTextarea(), 'Investigate this customer request');
      dockTextarea().dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    });
    expect(document.body.textContent).toContain('Investigate this customer request');
    expect(document.querySelector('[data-agent-live-status-region]')).not.toBeNull();
    await act(async () => create());
    await waitForCondition(() => mocks.sendMessage.mock.calls.length === 1, 'message was not sent');
    expect(document.body.textContent).toContain('Investigate this customer request');
    expect(document.querySelector('[data-agent-live-status-region]')).not.toBeNull();
    await waitForCondition(() => !!finishInitialFetch, 'initial chat was not fetched');
    await act(async () => accept());
    await act(async () => finishInitialFetch());
    await waitForCondition(() => mocks.getChatRun.mock.calls.some((call) => call[1] === chat.id), 'run was not subscribed');
    expect(document.body.textContent).toContain('Investigate this customer request');
    expect(document.querySelector('[data-agent-live-status-region]')).not.toBeNull();
  });

  it('preserves the first support message for retry when chat creation fails', async () => {
    await renderEmbeddedDock({
      entity_type: 'support_conversation', entity_id: 'conv-new', display_title: 'New request',
    });
    mocks.createChat.mockResolvedValue({ data: null, error: 'Unavailable' });
    await act(async () => {
      setTextareaValue(dockTextarea(), 'Investigate this customer request');
      dockTextarea().dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    });
    expect(document.body.textContent).toContain('Investigate this customer request');
    expect(document.body.textContent).toContain('Retry');
    expect(mocks.sendMessage).not.toHaveBeenCalled();
  });

  it('keeps an unsent support conversation chat local until the first message', async () => {
    const supportContext: CommandBarPageContext = {
      entity_type: 'support_conversation',
      entity_id: 'conv-new',
      display_title: 'New request',
    };
    await renderEmbeddedDock(supportContext);
    await waitForCondition(() => mocks.findSupportConversationChat.mock.calls.length === 1, 'support chat was not looked up');

    expect(mocks.findSupportConversationChat).toHaveBeenCalledWith('ws-1', 'conv-new');
    expect(mocks.createChat).not.toHaveBeenCalled();
		expect(dockTextarea()).not.toBeNull();

		const createdChat = { ...CHAT, id: 'chat-new', title: '', support_conversation_id: 'conv-new' };
		mocks.createChat.mockResolvedValue({ data: createdChat, error: null });
		mocks.sendMessage.mockResolvedValue({ data: chatDetail({ chat: createdChat }), error: null });
		await act(async () => {
			setTextareaValue(dockTextarea(), 'Investigate this request');
			dockTextarea().dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
		});
		await waitForCondition(() => mocks.sendMessage.mock.calls.length === 1, 'support draft message was not sent');

		expect(mocks.createChat).toHaveBeenCalledWith('ws-1', '', 'conv-new', 'support', false);
		expect(mocks.sendMessage).toHaveBeenCalledWith('ws-1', 'chat-new', expect.objectContaining({
			content: 'Investigate this request',
			page_context: supportContext,
		}));
  });

	it('keeps a fresh global draft independent while the support sidebar is mounted', async () => {
		const supportContext: CommandBarPageContext = {
			entity_type: 'support_conversation',
			entity_id: 'conv-42',
			display_title: 'Refund request',
		};
		const associatedChat = { ...CHAT, id: 'chat-support', support_conversation_id: 'conv-42' };
		mocks.listChats.mockResolvedValue({ data: { chats: [CHAT, associatedChat] }, error: null });

		await act(async () => {
			root.render(
				<TooltipProvider>
					<PageContextProvider>
						<AskAgentsDock />
						<AskAgentsDock
							presentation="embedded"
							requiredPageContext={supportContext}
							associatedSupportConversationId="conv-42"
							active
						/>
					</PageContextProvider>
				</TooltipProvider>,
			);
		});
		await flush();
		act(() => {
			useDockStore.setState({ drafts: { 'global:draft': 'stale unsent text' } });
		});

		await act(async () => {
			window.dispatchEvent(new CustomEvent('helpin:ask-agents', {
				detail: { mode: 'compose', intent: 'new_chat' },
			}));
		});

		expect(useDockStore.getState()).toMatchObject({ activeChatId: null, tab: 'chats', collapsed: false });
		expect(useDockStore.getState().drafts['global:draft']).toBeUndefined();
		expect(document.body.textContent).toContain('New chat');
	});

  it('embeds the full chat without a floating trigger and sends mandatory support context', async () => {
    const supportContext: CommandBarPageContext = {
      entity_type: 'support_conversation',
      entity_id: 'conv-42',
      display_title: 'Refund request',
    };
    mocks.listChats.mockResolvedValue({
      data: { chats: [{ ...CHAT, support_conversation_id: 'conv-42' }] },
      error: null,
    });
    mocks.sendMessage.mockResolvedValue({ data: chatDetail(), error: null });
    await renderEmbeddedDock(supportContext);
    await waitForText('Sprint questions');

    expect(document.body.querySelector('[data-helpin-dock-presentation="embedded"]')).not.toBeNull();
    expect(document.body.querySelector('[aria-label="Agent dock"]')).toBeNull();
    expect(document.body.textContent).toContain('Refund request');

    const textarea = dockTextarea();
    await act(async () => {
      setTextareaValue(textarea, 'Draft a helpful response');
      textarea.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    });
    await flush();

    expect(mocks.sendMessage).toHaveBeenCalledWith('ws-1', 'chat-1', expect.objectContaining({
      content: 'Draft a helpful response',
      page_context: supportContext,
    }));
  });

  it('switches the embedded composer to the next support conversation chat', async () => {
    const firstContext: CommandBarPageContext = {
      entity_type: 'support_conversation',
      entity_id: 'conv-1',
      display_title: 'First conversation',
    };
    const nextContext: CommandBarPageContext = {
      entity_type: 'support_conversation',
      entity_id: 'conv-2',
      display_title: 'Next conversation',
    };
    const firstChat = { ...CHAT, support_conversation_id: 'conv-1' };
    const nextChat = { ...CHAT, id: 'chat-2', title: 'Next questions', support_conversation_id: 'conv-2' };
    mocks.listChats.mockResolvedValue({ data: { chats: [firstChat, nextChat] }, error: null });
    mocks.sendMessage.mockResolvedValue({ data: chatDetail(), error: null });
    await renderEmbeddedDock(firstContext);
    await waitForText('First conversation');

    await renderEmbeddedDock(nextContext);
    await waitForText('Next conversation');
		expect(useDockStore.getState().activeChatId).toBe('chat-1');
    const nextTextarea = dockTextarea();

    await act(async () => {
      setTextareaValue(nextTextarea, 'Use the new conversation');
      nextTextarea.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    });
    await flush();

    expect(mocks.sendMessage).toHaveBeenCalledWith('ws-1', 'chat-2', expect.objectContaining({
      page_context: nextContext,
    }));
  });

	it('ignores a late associated-chat response after the support conversation changes', async () => {
		const firstContext: CommandBarPageContext = {
			entity_type: 'support_conversation', entity_id: 'conv-1', display_title: 'First conversation',
		};
		const nextContext: CommandBarPageContext = {
			entity_type: 'support_conversation', entity_id: 'conv-2', display_title: 'Next conversation',
		};
		const staleChat = { ...CHAT, id: 'chat-stale', support_conversation_id: 'conv-1' };
		const nextChat = { ...CHAT, id: 'chat-next', title: 'Next questions', support_conversation_id: 'conv-2' };
		let resolveFirst: ((value: { data: typeof staleChat; error: null }) => void) | undefined;
		mocks.listChats.mockResolvedValue({ data: { chats: [CHAT] }, error: null });
		mocks.findSupportConversationChat.mockImplementation(async (_workspaceId, conversationId) => {
			if (conversationId === 'conv-1') {
				return new Promise((resolve) => { resolveFirst = resolve; });
			}
			return { data: nextChat, error: null };
		});

		await renderEmbeddedDock(firstContext);
		await waitForCondition(() => resolveFirst !== undefined, 'first associated chat request did not start');
		await renderEmbeddedDock(nextContext);
		await waitForText('Next conversation');

		await act(async () => {
			resolveFirst?.({ data: staleChat, error: null });
		});
		await flush();

		expect(useDockStore.getState().chats.some((chat) => chat.id === 'chat-stale')).toBe(false);
		expect(document.body.textContent).toContain('Next conversation');
	});

	it('shows a loading structure instead of the new-chat action while switching support conversations', async () => {
		const firstContext: CommandBarPageContext = {
			entity_type: 'support_conversation', entity_id: 'conv-1', display_title: 'First conversation',
		};
		const nextContext: CommandBarPageContext = {
			entity_type: 'support_conversation', entity_id: 'conv-2', display_title: 'Next conversation',
		};
		const firstChat = { ...CHAT, support_conversation_id: 'conv-1' };
		let resolveNext: ((value: { data: DockChat; error: null }) => void) | undefined;
		mocks.listChats.mockResolvedValue({ data: { chats: [firstChat] }, error: null });
		mocks.findSupportConversationChat.mockImplementation(async () => new Promise((resolve) => { resolveNext = resolve; }));

		await renderEmbeddedDock(firstContext);
		await renderEmbeddedDock(nextContext);
		await waitForCondition(() => resolveNext !== undefined, 'next associated chat request did not start');

		expect(document.body.textContent).toContain('Opening conversation chat…');
		expect(document.body.textContent).not.toContain('Start a conversation');
		expect(document.body.textContent).not.toContain('New chat');

		await act(async () => {
			resolveNext?.({ data: { ...CHAT, id: 'chat-next', support_conversation_id: 'conv-2' }, error: null });
		});
	});

	it('hides untouched support drafts from the global chat roster', async () => {
		mocks.listChats.mockResolvedValue({
			data: {
				chats: [
					CHAT,
					{ ...CHAT, id: 'empty-support-chat', title: '', support_conversation_id: 'conv-empty', active_run_id: null, last_message_at: null },
				],
			},
			error: null,
		});

		await renderDock();
		await waitForText('Sprint questions');

		expect(document.body.textContent).not.toContain('Untitled chat');
	});
  it.each([true, false])('opens the latest chat via the / key (restored selection: %s)', async (restored) => {
    if (!restored) localStorage.removeItem('helpin:agent-dock-selection:ws-1');
    useDockStore.setState({ collapsed: true });
    await renderDock();
    await waitForText('Ask Agent');
    expect(mocks.listChats).toHaveBeenCalledTimes(restored ? 1 : 0);

    await act(async () => {
      document.dispatchEvent(new KeyboardEvent('keydown', { key: '/', bubbles: true }));
    });
    await waitForText('Sprint questions');
    expect(useDockStore.getState().collapsed).toBe(false);
    expect(useDockStore.getState().activeChatId).toBe(CHAT.id);
  });

  it('opens a composer via the / key when the deferred history is empty', async () => {
    localStorage.removeItem('helpin:agent-dock-selection:ws-1');
    useDockStore.setState({ collapsed: true });
    mocks.listChats.mockResolvedValue({ data: { chats: [] }, error: null });
    await renderDock();
    await act(async () => {
      document.dispatchEvent(new KeyboardEvent('keydown', { key: '/', bubbles: true }));
    });
    await flush();
    expect(mocks.listChats).toHaveBeenCalledTimes(1);
    expect(dockTextarea().disabled).toBe(false);
    await act(async () => { setTextareaValue(dockTextarea(), 'Unsent draft'); });
    await act(async () => { useDockStore.getState().setChats([CHAT]); });
    expect(dockTextarea().value).toBe('Unsent draft');
    expect(useDockStore.getState().activeChatId).toBeNull();
  });

  it('loads chats and shows the active chat view with an enabled composer', async () => {
    await renderDock();
    await waitForText('Sprint questions');
    expect(mocks.listChats).toHaveBeenCalled();
    expect(mocks.getChat).toHaveBeenCalledWith('ws-1', 'chat-1', expect.any(AbortSignal));
    expect(document.querySelector('[role="tab"][aria-selected="true"]')?.textContent).toBe('All');
    expect(document.querySelector('[data-session-group="idle"] [aria-current="true"]')?.textContent).toContain(CHAT.title);
    expect(document.body.textContent).not.toContain('Ask Agent · Conversation');
    const scrollContainer = document.body.querySelector<HTMLElement>('[data-agent-dock-chat-scroll]');
    expect(scrollContainer?.className).toContain('min-h-0');
    expect(scrollContainer?.className).not.toContain('max-h-[60vh]');
    const textarea = dockTextarea();
    expect(textarea.disabled).toBe(false);
  });

  it('scrolls an active chat to its latest message when selected again', async () => {
    await renderDock();
    await waitForText('Sprint questions');

    const scrollContainer = document.body.querySelector<HTMLElement>('[data-agent-dock-chat-scroll]');
    expect(scrollContainer).not.toBeNull();
    Object.defineProperties(scrollContainer!, {
      scrollHeight: { configurable: true, value: 1_000 },
      clientHeight: { configurable: true, value: 300 },
      scrollTop: { configurable: true, writable: true, value: 200 },
    });

    await act(async () => {
      scrollContainer?.dispatchEvent(new Event('scroll', { bubbles: true }));
      await Promise.resolve();
    });
    expect(scrollContainer?.scrollTop).toBe(200);

    const activeChatButton = document.body.querySelector<HTMLButtonElement>('[aria-label="Sprint questions, Idle"]');
    expect(activeChatButton).not.toBeNull();
    await act(async () => {
      activeChatButton?.click();
      await Promise.resolve();
    });

    expect(scrollContainer?.scrollTop).toBe(1_000);
  });

  it('groups chats by explicit lifecycle without guessing pauses from the age of an unknown run', async () => {
    const recent = new Date().toISOString();
    const chats: DockChat[] = [
      { ...CHAT, id: 'chat-running', title: 'Running chat', active_run_id: 'run-running', active_run_status: 'running' },
      { ...CHAT, id: 'chat-paused', title: 'Paused chat', active_run_id: 'run-paused', active_run_status: 'paused' },
      { ...CHAT, id: 'chat-fallback-paused', title: 'Fallback paused chat', active_run_id: 'run-fallback-paused', updated_at: recent },
      { ...CHAT, id: 'chat-stopped', title: 'Stopped chat', active_run_id: 'run-stopped', active_run_status: 'completed' },
      { ...CHAT, id: 'chat-timeout', title: 'Timed out chat', active_run_id: 'run-timeout' },
    ];
    mocks.listChats.mockResolvedValue({ data: { chats }, error: null });

    await renderDock();
    await waitForText('Stopped chat');

    const group = (title: string) => document.querySelector(`[aria-label="${title}"]`)?.closest('section')?.dataset.sessionGroup;
    expect(group('Running chat, Working')).toBe('working');
    expect(group('Paused chat, Paused')).toBe('idle');
    expect(group('Fallback paused chat, Idle')).toBe('idle');
    expect(group('Stopped chat, Idle')).toBe('idle');
    expect(group('Timed out chat, Idle')).toBe('idle');
  });

  it('marks only a rendered final answer seen and keeps selection as it moves from Done to Idle', async () => {
    const run = { ...DOCK_RUN.run, status: 'paused' as const, pause_reason: 'awaiting_user_message' as const };
    const chat = { ...CHAT, active_run_id: run.id, active_run_status: run.status, active_run_pause_reason: run.pause_reason,
      result: { id: 'answer', at: CHAT.updated_at, unseen: true } };
    mocks.listChats.mockResolvedValue({ data: { chats: [chat] }, error: null });
    mocks.getChat.mockResolvedValue({ data: chatDetail({ chat, run }), error: null });
    mocks.listMessages.mockResolvedValue({ data: { messages: [{
      id: 'answer', role: 'assistant', run_id: run.id, content: 'Finished the sprint review.',
      message_type: 'assistant_final', sequence_no: 2, dock_chat_sequence: 2, created_at: CHAT.updated_at,
    }] }, error: null });
    await renderDock();
    await waitForText('Finished the sprint review.');
    expect(document.querySelector('[data-session-group="done"] [aria-current="true"]')).not.toBeNull();
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 420)); });
    expect(mocks.markSessionSeen).toHaveBeenCalledWith('ws-1', 'chat', CHAT.id, 'answer');
    expect(document.querySelector('[data-session-group="idle"] [aria-current="true"]')).not.toBeNull();
    expect(document.querySelector('[data-session-group="done"]')).toBeNull();
    expect(useDockStore.getState().activeChatId).toBe(CHAT.id);
  });

  it('keeps an unread result when the transcript has not caught up', async () => {
    const chat = { ...CHAT, active_run_status: 'completed', result: { id: 'newer', at: CHAT.updated_at, unseen: true } };
    mocks.listChats.mockResolvedValue({ data: { chats: [chat] }, error: null });
    mocks.listMessages.mockResolvedValue({ data: { messages: [{
      id: 'older', role: 'assistant', content: 'Earlier answer', message_type: 'assistant_final',
      sequence_no: 2, dock_chat_sequence: 2, created_at: CHAT.updated_at,
    }] }, error: null });
    await renderDock();
    await waitForText('Earlier answer');
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 420)); });
    expect(mocks.markSessionSeen).not.toHaveBeenCalled();
    expect(document.querySelector('[data-session-group="done"] [aria-current="true"]')).not.toBeNull();
  });

  it('leaves a completed run unread while browsing sessions and clears it after viewing the run', async () => {
    const completed = dockRunWithStatus('finished', 'Completed review', 'completed');
    completed.result = { id: 'completion', at: completed.last_activity_at, unseen: true };
    mocks.listRuns.mockResolvedValue({ data: { runs: [completed], attention_count: 0 }, error: null });
    mocks.getRunSnapshot.mockResolvedValue({ data: { id: 'finished', status: 'completed', stream_state_snapshot: null }, error: null });
    await renderDock();
    await waitForText('Sprint questions');
    const sessions = document.querySelector<HTMLButtonElement>('[aria-label="Back to sessions"]')!;
    await act(async () => { sessions.click(); });
    expect(document.querySelector('[data-sessions="true"]')).not.toBeNull();
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 420)); });
    expect(mocks.markSessionSeen).not.toHaveBeenCalled();
    expect(document.querySelector('.agent-dock-attention-badge')).toBeNull();
    const row = document.querySelector<HTMLButtonElement>('[data-session-group="done"] .agent-dock-roster-row > button')!;
    await act(async () => { row.click(); });
    expect(document.querySelector('[data-sessions="true"]')).toBeNull();
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 420)); });
    expect(mocks.markSessionSeen).toHaveBeenCalledWith('ws-1', 'run', 'finished', 'completion');
    expect(document.querySelector('[data-session-group="idle"] [aria-current="true"]')?.textContent).toContain('Completed review');
  });

  it('does not mark a rendered answer seen while reading older messages or browsing the mobile list', async () => {
    const chat = { ...CHAT, active_run_status: 'completed', result: { id: 'answer', at: CHAT.updated_at, unseen: true } };
    mocks.listChats.mockResolvedValue({ data: { chats: [chat] }, error: null });
    mocks.listMessages.mockResolvedValue({ data: { messages: [{
      id: 'answer', role: 'assistant', content: 'New answer', message_type: 'assistant_final',
      sequence_no: 2, dock_chat_sequence: 2, created_at: CHAT.updated_at,
    }] }, error: null });
    await renderDock();
    await waitForText('New answer');
    const scroll = document.querySelector<HTMLElement>('[data-agent-dock-chat-scroll]')!;
    Object.defineProperties(scroll, {
      scrollHeight: { configurable: true, value: 1_000 },
      clientHeight: { configurable: true, value: 300 },
      scrollTop: { configurable: true, writable: true, value: 200 },
    });
    await act(async () => { scroll.dispatchEvent(new Event('scroll')); });
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 420)); });
    expect(mocks.markSessionSeen).not.toHaveBeenCalled();
    await act(async () => {
      scroll.scrollTop = 700;
      scroll.dispatchEvent(new Event('scroll'));
      document.querySelector<HTMLButtonElement>('[aria-label="Back to sessions"]')!.click();
    });
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 420)); });
    expect(mocks.markSessionSeen).not.toHaveBeenCalled();
    expect(document.querySelector('[data-session-group="done"]')).not.toBeNull();
  });

  it('applies the authoritative paused status from chat detail when the list omits it', async () => {
    const listedChat = { ...CHAT, active_run_id: 'run-paused' };
    const pausedRun = { id: 'run-paused', status: 'paused', pause_reason: 'awaiting_user_message' } as never;
    mocks.listChats.mockResolvedValue({ data: { chats: [listedChat] }, error: null });
    mocks.getChat.mockResolvedValue({ data: chatDetail({ chat: listedChat, run: pausedRun }), error: null });

    await renderDock();
    await waitForCondition(
      () => useDockStore.getState().chats[0]?.active_run_status === 'paused',
      'Paused chat detail was not projected into the roster',
    );

    expect(document.body.querySelector('[aria-label="Sprint questions, Idle"]')).not.toBeNull();
    expect(useDockStore.getState().chats[0]?.active_run_status).toBe('paused');
  });

  it('refreshes chat lifecycle state when a run update arrives', async () => {
    await renderDock();
    await waitForText('Sprint questions');
    expect(mocks.listChats).toHaveBeenCalledTimes(1);

    await act(async () => {
      window.dispatchEvent(new CustomEvent('agent_run-updated', { detail: { entity_id: 'run-1' } }));
      await new Promise((resolve) => window.setTimeout(resolve, 220));
    });

    expect(mocks.listChats).toHaveBeenCalledTimes(2);
  });

  it('opens chat actions above the dock and archives a conversation', async () => {
    let finishArchive!: (result: { data: DockChat; error: null }) => void;
    mocks.updateChat.mockReturnValue(new Promise((resolve) => { finishArchive = resolve; }));
    mocks.listRuns.mockResolvedValue({ data: { runs: [{
      ...DOCK_RUN, run: { ...DOCK_RUN.run, dock_chat_id: CHAT.id },
    }] }, error: null });
    await renderDock();
    await waitForText('Sprint questions');

    expect(document.querySelectorAll('.agent-dock-stack-item')).toHaveLength(1);
    const trigger = document.body.querySelector<HTMLButtonElement>('[aria-label="Actions for Sprint questions"]');
    expect(trigger).not.toBeNull();
    expect(trigger?.className).toContain('absolute');
    expect(trigger?.className).toContain('group-hover:opacity-100');
    const chatRow = trigger?.closest('.agent-dock-roster-row');
    const timestamp = chatRow?.querySelector('[data-agent-dock-chat-time]');
    // The timestamp overlays the row's end and fades out when actions show.
    expect(timestamp?.className).toContain('absolute');
    expect(timestamp?.className).toContain('group-hover:opacity-0');
    await act(async () => {
      trigger?.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, button: 0 }));
    });
    await waitForText('Rename');

    const menu = document.body.querySelector<HTMLElement>('[data-slot="dropdown-menu-content"]');
    expect(menu?.className).toContain('z-[70]');
    expect(menu?.textContent).toContain('Rename');
    expect(menu?.textContent).toContain('Archive');

    const archive = Array.from(menu?.querySelectorAll<HTMLElement>('[data-slot="dropdown-menu-item"]') ?? [])
      .find((item) => item.textContent === 'Archive');
    await act(async () => {
      archive?.click();
    });
    await flush();

    expect(mocks.updateChat).toHaveBeenCalledWith('ws-1', 'chat-1', { archived: true });
    await act(async () => useDockStore.getState().setCollapsed(true));
    expect(document.querySelectorAll('.agent-dock-stack-item')).toHaveLength(0);
    expect(document.querySelector('.agent-dock-attention-badge')).toBeNull();
    expect(useDockStore.getState().chats).toEqual([]);
    await act(async () => finishArchive({ data: { ...CHAT, archived_at: '2026-08-10T00:00:00Z' }, error: null }));
  });

  it('sends a message through the dock chat service', async () => {
    mocks.sendMessage.mockResolvedValue({
      data: chatDetail({
        chat: { ...CHAT, active_run_id: 'run-1' },
        run: { id: 'run-1', status: 'running', pause_reason: 'none' } as never,
      }),
      error: null,
    });
    await renderDock();
    await waitForText('Sprint questions');

    const textarea = dockTextarea();
    await act(async () => {
      setTextareaValue(textarea, 'list open tasks');
    });
    await act(async () => {
      textarea.dispatchEvent(
        new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }),
      );
    });
    await flush();

    expect(mocks.sendMessage).toHaveBeenCalledWith(
      'ws-1',
      'chat-1',
      expect.objectContaining({
        content: 'list open tasks',
        client_message_id: expect.stringMatching(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i),
      }),
    );
    expect(mocks.generateTitle).not.toHaveBeenCalled();
  });

  it('keeps an identical optimistic message visible until its own id is accepted', async () => {
    mocks.listMessages.mockResolvedValue({
      data: {
        messages: [{
          id: 'message-old', workspace_id: 'ws-1', run_id: 'run-old', dock_chat_id: 'chat-1',
          dock_chat_sequence: 1, client_message_id: '11111111-1111-4111-8111-111111111111',
          role: 'user', content: 'yes', message_type: 'prompt', sequence_no: 1,
          created_at: '2026-08-01T00:00:01Z', delivery_status: 'sent',
        }],
        next_before: null,
      },
      error: null,
    });
    mocks.sendMessage.mockResolvedValue({ data: chatDetail(), error: null });

    await renderDock();
    await waitForText('yes');
    const textarea = dockTextarea();
    await waitForCondition(() => !textarea.disabled, 'Dock composer did not become ready');
    await act(async () => {
      setTextareaValue(textarea, 'yes');
    });
    await act(async () => {
      textarea.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    });
	await flush();
	expect(mocks.sendMessage).toHaveBeenCalledTimes(1);
	expect(mocks.sendMessage.mock.calls[0]?.[2]?.client_message_id).not.toBe('11111111-1111-4111-8111-111111111111');
    await waitForCondition(
      () => document.body.textContent?.includes('Sending…') === true,
      'The repeated optimistic message was removed by the older identical message',
    );
  });

  it.each([
    { label: 'the first message', existingMessages: [] },
    {
      label: 'an ongoing conversation',
      existingMessages: [{
        id: 'message-existing', workspace_id: 'ws-1', run_id: 'run-old', dock_chat_id: 'chat-1',
        dock_chat_sequence: 1, client_message_id: 'existing-client-id',
        role: 'user', content: 'Earlier question', message_type: 'prompt', sequence_no: 1,
        created_at: '2026-08-01T00:00:01Z', delivery_status: 'sent',
      }],
    },
  ])('never renders the accepted server row beside the optimistic echo for $label', async ({ existingMessages }) => {
    mocks.listMessages.mockResolvedValue({
      data: { messages: existingMessages, next_before: null },
      error: null,
    });
    let acceptMessage: (() => void) | undefined;
    mocks.sendMessage.mockImplementation((_workspaceId, _chatId, payload) => new Promise((resolve) => {
      acceptMessage = () => resolve({
        data: chatDetail({
          accepted_message: {
            id: 'message-accepted', workspace_id: 'ws-1', run_id: 'run-1', dock_chat_id: 'chat-1',
            dock_chat_sequence: existingMessages.length + 1, client_message_id: payload.client_message_id,
            role: 'user', content: 'Unique optimistic handoff message', message_type: 'prompt',
            sequence_no: existingMessages.length + 1, created_at: '2026-08-15T10:00:00Z', delivery_status: 'sent',
          },
        }),
        error: null,
      });
    }));

    await renderDock();
    await waitForText('Sprint questions');
    const textarea = dockTextarea();
    await act(async () => {
      setTextareaValue(textarea, 'Unique optimistic handoff message');
    });
    await act(async () => {
      textarea.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true }));
    });
    await waitForCondition(() => mocks.sendMessage.mock.calls.length === 1, 'Message was not submitted');
    await waitForText('Unique optimistic handoff message');
    expect(document.body.textContent).toContain('Sending…');

    const observedCounts = [1];
    const observer = new MutationObserver(() => {
      observedCounts.push((document.body.textContent?.match(/Unique optimistic handoff message/g) ?? []).length);
    });
    observer.observe(document.body, { childList: true, subtree: true, characterData: true });

    await act(async () => acceptMessage?.());
    await waitForCondition(
      () => !document.body.textContent?.includes('Sending…'),
      'Accepted message remained optimistic',
    );
    observer.disconnect();

    expect(Math.max(...observedCounts)).toBe(1);
    expect((document.body.textContent?.match(/Unique optimistic handoff message/g) ?? [])).toHaveLength(1);
  });

  it('generates a semantic title after the first message without blocking send', async () => {
    const untitled = { ...CHAT, title: '' };
    const titled = { ...CHAT, title: 'Prioritize open tasks', active_run_id: 'run-1' };
    mocks.listChats.mockResolvedValue({ data: { chats: [untitled] }, error: null });
    mocks.getChat.mockResolvedValue({ data: chatDetail({ chat: untitled }), error: null });
    mocks.sendMessage.mockResolvedValue({
      data: chatDetail({
        chat: { ...untitled, active_run_id: 'run-1' },
        run: { id: 'run-1', status: 'running', pause_reason: 'none' } as never,
      }),
      error: null,
    });
    mocks.generateTitle.mockImplementation(async () => {
      mocks.listChats.mockResolvedValue({ data: { chats: [titled] }, error: null });
      return { data: titled, error: null };
    });

    await renderDock();
    await waitForText('Untitled chat');
    const textarea = dockTextarea();
    await waitForCondition(() => !textarea.disabled, 'Dock composer did not become ready');
    await act(async () => {
      setTextareaValue(textarea, 'Which open tasks should we prioritize this week?');
      textarea.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    });
    await waitForCondition(() => mocks.generateTitle.mock.calls.length === 1, 'Semantic title request was not sent');

    expect(mocks.generateTitle).toHaveBeenCalledWith('ws-1', 'chat-1', expect.objectContaining({
      content: 'Which open tasks should we prioritize this week?',
    }));
    await waitForText('Prioritize open tasks');
    const titleWords = Array.from(document.body.querySelectorAll<HTMLElement>('.agent-dock-title-word'));
    expect(titleWords.length).toBeGreaterThan(0);
    expect(titleWords.some((word) => word.style.animationDelay === '110ms')).toBe(true);
  });

  it('attaches a searched task reference to the message payload', async () => {
    mocks.searchEntities.mockResolvedValue({
      items: [{
        entityType: 'task',
        entityId: 'task-42',
        title: 'Polish the agent dock',
        displayId: 'HLP-42',
        meta: 'HLP-42 · Platform',
      }],
      error: null,
    });
    mocks.sendMessage.mockResolvedValue({ data: chatDetail(), error: null });
    await renderDock();
    await waitForText('Add context');

    const addReference = Array.from(document.body.querySelectorAll<HTMLButtonElement>('button'))
      .find((button) => button.textContent?.includes('Add context'));
    await act(async () => {
      addReference?.click();
      await new Promise((resolve) => window.setTimeout(resolve, 220));
    });
    await waitForText('Polish the agent dock');
    await flush();
    expect(document.querySelector('[data-helpin-dock]')?.getAttribute('aria-hidden')).toBeNull();

    const taskResult = Array.from(document.body.querySelectorAll<HTMLButtonElement>('button'))
      .find((button) => button.textContent?.includes('Polish the agent dock'));
    await act(async () => {
      taskResult?.click();
    });
    await waitForText('HLP-42 · Polish the agent dock');

    const textarea = dockTextarea();
    await act(async () => {
      setTextareaValue(textarea, 'Use this task as context');
      textarea.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    });
    await flush();

    expect(mocks.sendMessage).toHaveBeenCalledWith('ws-1', 'chat-1', expect.objectContaining({
      content: 'Use this task as context',
      references: [{
        entity_type: 'task',
        entity_id: 'task-42',
        display_title: 'HLP-42 · Polish the agent dock',
      }],
    }));
  });

  it('shows a stop button for an active run and cancels through the chat service', async () => {
    mocks.getChat.mockResolvedValue({
      data: chatDetail({
        chat: { ...CHAT, active_run_id: 'run-1' },
        run: { id: 'run-1', status: 'running', pause_reason: 'none' } as never,
      }),
      error: null,
    });
    mocks.getChatRun.mockResolvedValue({
      data: { id: 'run-1', status: 'running', stream_state_snapshot: null },
      error: null,
    });
    mocks.cancelChatRun.mockResolvedValue({
      data: { id: 'run-1', status: 'cancelled', pause_reason: 'none' },
      error: null,
    });

    await renderDock();
    await waitForText('Sprint questions');

    const liveStatus = document.body.querySelector('[data-helpin-dock] [data-agent-live-status]');
    const scrollContainer = document.body.querySelector('[data-helpin-dock] [data-agent-dock-chat-scroll]');
    expect(liveStatus?.textContent).toContain('Working…');
    expect(scrollContainer?.contains(liveStatus)).toBe(true);
    expect(document.body.querySelector('[data-agent-live-status-region]')?.contains(liveStatus)).toBe(true);

    const stopButtons = document.body.querySelectorAll('[data-helpin-dock] [aria-label="Stop agent"]');
    expect(stopButtons).toHaveLength(1);
    const stopButton = stopButtons[0];
    expect(stopButton).not.toBeNull();
    await act(async () => {
      (stopButton as HTMLButtonElement).click();
    });
    await flush();

    expect(mocks.cancelChatRun).toHaveBeenCalledWith('ws-1', 'chat-1', 'run-1');
  });

  it('pauses an active chat run without cancelling it', async () => {
    mocks.getChat.mockResolvedValue({
      data: chatDetail({
        chat: { ...CHAT, active_run_id: 'run-1' },
        run: { id: 'run-1', status: 'running', pause_reason: 'none' } as never,
      }),
      error: null,
    });
    mocks.getChatRun.mockResolvedValue({ data: { id: 'run-1', status: 'running', stream_state_snapshot: null }, error: null });
    mocks.pauseChatRun.mockResolvedValue({
      data: { id: 'run-1', status: 'running', pause_reason: 'none', execution_stage: 'pausing' }, error: null,
    });

    await renderDock();
    await waitForText('Sprint questions');
    const pause = document.body.querySelector<HTMLButtonElement>('[data-helpin-dock] [aria-label="Pause agent"]');
    expect(pause).not.toBeNull();
    await act(async () => pause?.click());
    await flush();

    expect(mocks.pauseChatRun).toHaveBeenCalledWith('ws-1', 'chat-1');
    expect(mocks.cancelChatRun).not.toHaveBeenCalled();
  });

  it('resumes a manually paused chat run', async () => {
    mocks.getChat.mockResolvedValue({
      data: chatDetail({
        chat: { ...CHAT, active_run_id: 'run-1' },
        run: { id: 'run-1', status: 'paused', pause_reason: 'manual' } as never,
      }),
      error: null,
    });
    mocks.getChatRun.mockResolvedValue({ data: { id: 'run-1', status: 'paused', stream_state_snapshot: null }, error: null });
    mocks.resumeChatRun.mockResolvedValue({
      data: { id: 'run-1', status: 'paused', pause_reason: 'manual', execution_stage: 'resuming' }, error: null,
    });

    await renderDock();
    await waitForText('Sprint questions');
    expect(dockTextarea().disabled).toBe(true);
    const resume = document.body.querySelector<HTMLButtonElement>('[data-helpin-dock] [aria-label="Resume agent"]');
    expect(resume).not.toBeNull();
    await act(async () => resume?.click());
    await flush();

    expect(mocks.resumeChatRun).toHaveBeenCalledWith('ws-1', 'chat-1');
    expect(mocks.cancelChatRun).not.toHaveBeenCalled();
  });

  it('keeps a persisted cancellation visibly pending and prevents repeat stop requests', async () => {
    mocks.getChat.mockResolvedValue({
      data: chatDetail({
        chat: { ...CHAT, active_run_id: 'run-1' },
        run: {
          id: 'run-1',
          status: 'running',
          pause_reason: 'none',
          execution_stage: 'cancelling',
        } as never,
      }),
      error: null,
    });
    mocks.getChatRun.mockResolvedValue({
      data: { id: 'run-1', status: 'running', stream_state_snapshot: null },
      error: null,
    });

    await renderDock();
    await waitForText('Sprint questions');

    const stoppingButton = document.body.querySelector<HTMLButtonElement>(
      '[data-helpin-dock] [aria-label="Stopping agent"]',
    );
    expect(stoppingButton).not.toBeNull();
    expect(stoppingButton?.disabled).toBe(true);
    expect(mocks.cancelChatRun).not.toHaveBeenCalled();
  });

  it('lets a teammate stop an active shared chat', async () => {
    const sharedChat: DockChat = {
      ...CHAT,
      visibility: 'module',
      module_id: 'support',
      active_run_id: 'run-1',
    };
    useAuthStore.setState({ user: { id: 'user-2', email: 'teammate@example.com' } as never });
    mocks.listChats.mockResolvedValue({ data: { chats: [sharedChat] }, error: null });
    mocks.getChat.mockResolvedValue({
      data: chatDetail({
        chat: sharedChat,
        run: { id: 'run-1', status: 'running', pause_reason: 'none' } as never,
      }),
      error: null,
    });
    mocks.getChatRun.mockResolvedValue({
      data: { id: 'run-1', status: 'running', stream_state_snapshot: null },
      error: null,
    });
    mocks.cancelChatRun.mockResolvedValue({
      data: { id: 'run-1', status: 'cancelled', pause_reason: 'none' },
      error: null,
    });

    await renderDock();
    await waitForText('Visible to teammates in Support');

    const stopButton = document.body.querySelector<HTMLButtonElement>(
      '[data-helpin-dock] [aria-label="Stop agent"]',
    );
    expect(stopButton).not.toBeNull();
    await act(async () => stopButton?.click());
    await flush();

    expect(mocks.cancelChatRun).toHaveBeenCalledWith('ws-1', 'chat-1', 'run-1');
  });

  it('renders an inline error with retry when sending fails', async () => {
    mocks.sendMessage.mockResolvedValue({ data: null, error: 'network unreachable' });
    await renderDock();
    await waitForText('Sprint questions');

    const textarea = dockTextarea();
    await act(async () => {
      setTextareaValue(textarea, 'list open tasks');
      textarea.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    });
    await flush();
	const firstClientMessageID = mocks.sendMessage.mock.calls[0]?.[2]?.client_message_id;

    await waitForText('network unreachable');
    const retry = Array.from(document.body.querySelectorAll('[data-helpin-dock] button'))
      .find((button) => button.textContent === 'Retry');
    expect(retry).not.toBeUndefined();

    mocks.sendMessage.mockResolvedValue({
      data: chatDetail({
        chat: { ...CHAT, active_run_id: 'run-1' },
        run: { id: 'run-1', status: 'running', pause_reason: 'none' } as never,
      }),
      error: null,
    });
    await act(async () => {
      (retry as HTMLButtonElement).click();
    });
    await flush();

    expect(mocks.sendMessage).toHaveBeenCalledTimes(2);
    expect(mocks.sendMessage).toHaveBeenLastCalledWith(
      'ws-1',
      'chat-1',
      expect.objectContaining({ content: 'list open tasks' }),
    );
	expect(mocks.sendMessage.mock.calls[1]?.[2]?.client_message_id).toBe(firstClientMessageID);
  });

  it('loads persisted chat history independently of the active backing run', async () => {
    mocks.listMessages.mockResolvedValue({
      data: {
        messages: [
          {
            id: 'message-old-user', workspace_id: 'ws-1', run_id: 'run-old', dock_chat_id: 'chat-1',
            dock_chat_sequence: 1, role: 'user', content: 'What changed?', message_type: 'prompt',
            sequence_no: 1, created_at: '2026-08-01T00:00:01Z', delivery_status: 'sent',
          },
          {
            id: 'message-old-assistant', workspace_id: 'ws-1', run_id: 'run-old', dock_chat_id: 'chat-1',
            dock_chat_sequence: 2, runtime_message_id: 'runtime-old-answer', role: 'assistant',
            content: 'The earlier run completed successfully.', message_type: 'assistant_turn',
            sequence_no: 2, created_at: '2026-08-01T00:00:02Z', delivery_status: 'sent',
          },
        ],
        next_before: null,
      },
      error: null,
    });

    await renderDock();
    await waitForText('The earlier run completed successfully.');

    expect(mocks.listMessages).toHaveBeenCalledWith('ws-1', 'chat-1', undefined, 50, expect.any(AbortSignal));
  });

  it('keeps earlier assistant progress and the final reply outside working groups in Detailed view', async () => {
    useDockStore.setState({ transcriptView: 'detailed' });
    mocks.listMessages.mockResolvedValue({
      data: {
        messages: [
          {
            id: 'message-user', workspace_id: 'ws-1', run_id: 'run-old', dock_chat_id: 'chat-1',
            dock_chat_sequence: 1, role: 'user', content: 'Investigate the issue.', message_type: 'prompt',
            sequence_no: 1, created_at: '2026-08-01T00:00:01Z', delivery_status: 'sent',
          },
          {
            id: 'message-progress', workspace_id: 'ws-1', run_id: 'run-old', dock_chat_id: 'chat-1',
            dock_chat_sequence: 2, role: 'assistant', content: 'I will inspect another file.', message_type: 'assistant_turn',
            sequence_no: 2, created_at: '2026-08-01T00:00:02Z', delivery_status: 'sent',
          },
          {
            id: 'message-final', workspace_id: 'ws-1', run_id: 'run-old', dock_chat_id: 'chat-1',
            dock_chat_sequence: 3, role: 'assistant', content: 'The issue is caused by stale pagination state.', message_type: 'assistant_turn',
            sequence_no: 3, created_at: '2026-08-01T00:00:03Z', delivery_status: 'sent',
          },
        ],
        next_before: null,
      },
      error: null,
    });

    await renderDock();
    await waitForText('I will inspect another file.');
    await waitForText('The issue is caused by stale pagination state.');

    const workingGroup = document.querySelector('[data-agent-working-group]');
    expect(workingGroup).toBeNull();
    expect(document.body.textContent).toContain('I will inspect another file.');
    expect(document.body.textContent).toContain('The issue is caused by stale pagination state.');
  });

  it('renders earlier history as a compact outlined button with an icon', async () => {
    mocks.listMessages.mockResolvedValue({
      data: { messages: [], next_before: 51 },
      error: null,
    });

    await renderDock();
    await waitForText('Load earlier messages');

    const loadEarlier = Array.from(document.body.querySelectorAll<HTMLButtonElement>('button'))
      .find((button) => button.textContent?.trim() === 'Load earlier messages');
    expect(loadEarlier?.dataset.variant).toBe('outline');
    expect(loadEarlier?.dataset.size).toBe('xs');
    expect(loadEarlier?.querySelector('svg')).not.toBeNull();
  });

  it('shows a spinner while earlier history is loading', async () => {
    mocks.listMessages
      .mockResolvedValueOnce({ data: { messages: [], next_before: 51 }, error: null })
      .mockImplementationOnce(() => new Promise(() => {}));

    await renderDock();
    await waitForText('Load earlier messages');
    const loadEarlier = Array.from(document.body.querySelectorAll<HTMLButtonElement>('button'))
      .find((button) => button.textContent?.trim() === 'Load earlier messages');

    await act(async () => {
      loadEarlier?.click();
      await Promise.resolve();
    });

    expect(loadEarlier?.disabled).toBe(true);
    expect(loadEarlier?.textContent).toContain('Loading…');
    expect(loadEarlier?.querySelector('svg')?.classList.contains('animate-spin')).toBe(true);
  });

  it('refreshes a delegated agent after the parent replies and retains it through a failed refresh', async () => {
    const parent = { id: 'run-1', status: 'paused', pause_reason: 'awaiting_user_message' } as never;
    mocks.getChat.mockImplementation(async () => ({ data: chatDetail({
      chat: { ...CHAT, active_run_id: 'run-1' }, run: parent, plan_ids: ['review-plan'],
    }), error: null }));
    const child = {
      id: 'review-run', status: 'running', pause_reason: 'none', input: {}, output_summary: {},
      created_at: '2026-08-14T08:23:21Z', updated_at: '2026-08-14T08:23:21Z',
    };
    const reviewPlan: CommandBarPlanSummary = {
      id: 'review-plan', status: 'running', plan_kind: 'one_shot_command', prompt: 'Review support conversations',
      steps: [{ agent_id: 'reviewer', agent_name: 'Support reviewer', instructions: 'Review the latest 100 conversations' }],
      run_ids_by_step: { 0: 'review-run' }, current_step_index: 0, run_count: 1,
      created_at: child.created_at, updated_at: child.updated_at, runs: [child as never],
    };
    mocks.getPlan.mockResolvedValue({ data: { plan: reviewPlan }, error: null });
    mocks.getRunSnapshot.mockResolvedValue({ data: child, error: null });
    mocks.listMessages.mockResolvedValue({ data: { messages: [{
      id: 'request', workspace_id: 'ws-1', run_id: 'run-1', dock_chat_id: 'chat-1',
      dock_chat_sequence: 1, role: 'user', content: 'Review the latest 100 conversations', message_type: 'prompt',
      sequence_no: 1, created_at: '2026-08-14T08:23:00Z', delivery_status: 'sent',
    }, {
      id: 'handoff', workspace_id: 'ws-1', run_id: 'run-1', dock_chat_id: 'chat-1',
      dock_chat_sequence: 2, role: 'assistant', content: 'I started the reviewer.', message_type: 'assistant_final',
      sequence_no: 2, created_at: '2026-08-14T08:23:40Z', delivery_status: 'sent',
    }], next_before: null }, error: null });
    await renderDock();
    await waitForText('Support reviewer is running · Ask Agent is waiting');
    expect(document.querySelector('[data-agent-dock-sub-agent-runs]')?.textContent).toContain('Running');

    mocks.getPlan.mockResolvedValue({ data: { plan: { ...reviewPlan,
      runs: [{ ...child, status: 'paused', pause_reason: 'human_approval' }],
    } }, error: null });
    await act(async () => window.dispatchEvent(new CustomEvent('agent_run-updated', {
      detail: { entity_id: 'review-run', update_kind: 'lifecycle' },
    })));
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 200)); });
    await waitForText('Support reviewer needs approval · Ask Agent is waiting');

    mocks.getPlan.mockResolvedValue({ data: null, error: 'temporarily unavailable' });
    await act(async () => window.dispatchEvent(new CustomEvent('agent_run-updated', {
      detail: { entity_id: 'review-run', update_kind: 'lifecycle' },
    })));
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 200)); });
    expect(mocks.getPlan.mock.calls.length).toBeGreaterThan(1);
    expect(document.querySelector('[data-agent-dock-sub-agent-runs]')?.textContent).toContain('Support reviewer');

    mocks.getPlan.mockResolvedValue({ data: { plan: { ...reviewPlan, status: 'completed',
      runs: [{ ...child, status: 'completed' }],
    } }, error: null });
    // No child socket event: the fallback poll must settle the visible row.
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 5_100)); });
    expect(document.querySelector('[data-agent-dock-sub-agent-runs]')?.textContent).toContain('Completed');
    expect(document.body.textContent).not.toContain('Ask Agent is waiting');
  }, 10_000);

  it('loads an older failed sub-agent attempt from its visible result marker', async () => {
    mocks.listMessages.mockResolvedValue({
      data: {
        messages: [
          {
            id: 'message-launch', workspace_id: 'ws-1', run_id: 'run-old', dock_chat_id: 'chat-1',
            dock_chat_sequence: 63, role: 'assistant', content: 'I am launching Beacon.',
            message_type: 'assistant_turn', sequence_no: 63,
            created_at: '2026-08-14T08:23:20Z', delivery_status: 'sent',
          },
          {
            id: 'message-result', workspace_id: 'ws-1', run_id: 'run-old', dock_chat_id: 'chat-1',
            dock_chat_sequence: 64, role: 'user',
            content: '<child_run_result>{"plan_id":"plan-old","status":"failed","error":"Model unavailable under current pricing","runs":[]}</child_run_result>',
            message_type: 'message', sequence_no: 64,
            created_at: '2026-08-14T08:23:31Z', delivery_status: 'sent',
          },
          {
            id: 'message-after', workspace_id: 'ws-1', run_id: 'run-old', dock_chat_id: 'chat-1',
            dock_chat_sequence: 65, role: 'assistant', content: 'Beacon could not start.',
            message_type: 'assistant_turn', sequence_no: 65,
            created_at: '2026-08-14T08:23:52Z', delivery_status: 'sent',
          },
        ],
        next_before: 63,
      },
      error: null,
    });
    const failedPlan: CommandBarPlanSummary = {
      id: 'plan-old',
      status: 'failed',
      plan_kind: 'one_shot_command',
      prompt: 'Create a CRM deal',
      page_context: { entity_type: 'crm_contact', entity_id: 'contact-1' },
      steps: [{
        agent_id: 'agent-beacon',
        agent_name: 'Beacon',
        target: { entity_type: 'crm_contact', entity_id: 'contact-1' },
        instructions: 'Create the deal',
      }],
      run_ids_by_step: {},
      current_step_index: 0,
      run_count: 0,
      created_at: '2026-08-14T08:23:21Z',
      updated_at: '2026-08-14T08:23:31Z',
      runs: [],
    };
    mocks.getPlan.mockResolvedValue({ data: { plan: failedPlan }, error: null });

    await renderDock();
    await waitForText('Failed to start');

    expect(mocks.getPlan).toHaveBeenCalledWith('ws-1', 'plan-old');
    expect(document.body.textContent).toContain('Beacon');
    expect(document.body.textContent).not.toContain('<child_run_result>');
  });

  it('reconciles immediately when a message continues on the same run', async () => {
    const run = { id: 'run-1', status: 'paused', pause_reason: 'awaiting_user_message' } as never;
    const detail = chatDetail({
      chat: { ...CHAT, active_run_id: 'run-1' },
      run,
    });
    mocks.getChat.mockResolvedValue({ data: detail, error: null });
    mocks.getChatRun.mockResolvedValue({
      data: { id: 'run-1', status: 'paused', pause_reason: 'awaiting_user_message', stream_state_snapshot: null },
      error: null,
    });
    mocks.sendMessage.mockImplementation(async () => {
      const continued = { id: 'run-1', status: 'running', pause_reason: 'none' } as NonNullable<DockChatDetail['run']>;
      mocks.getChatRun.mockResolvedValue({ data: { ...continued, stream_state_snapshot: null }, error: null });
      return { data: { ...detail, run: continued }, error: null };
    });

    await renderDock();
    await waitForText('Sprint questions');
    const snapshotCallsBeforeSend = mocks.getChatRun.mock.calls.length;
    const eventCallsBeforeSend = mocks.listChatRunEvents.mock.calls.length;

    const textarea = dockTextarea();
    await act(async () => {
      setTextareaValue(textarea, 'continue this run');
    });
    await act(async () => {
      textarea.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    });
    expect(mocks.sendMessage).toHaveBeenCalledTimes(1);
    await waitForCondition(
      () => mocks.getChatRun.mock.calls.length > snapshotCallsBeforeSend && mocks.listChatRunEvents.mock.calls.length > eventCallsBeforeSend,
      'the continued run should reconcile its snapshot and events',
    );

    expect(mocks.getChatRun.mock.calls.length).toBeGreaterThan(snapshotCallsBeforeSend);
    expect(mocks.listChatRunEvents.mock.calls.length).toBeGreaterThan(eventCallsBeforeSend);
  });

  it('opens with a prefilled draft from the helpin:ask-agents event', async () => {
    useDockStore.setState({ collapsed: true });
    await renderDock();
    await act(async () => {
      window.dispatchEvent(
        new CustomEvent('helpin:ask-agents', { detail: { query: 'enrich this contact' } }),
      );
    });
    await waitForText('Sprint questions');
    await act(async () => {
      await new Promise((resolve) => window.setTimeout(resolve, 0));
    });
    expect(dockTextarea().value).toBe('enrich this contact');
  });

  it('switches to the chat list and back', async () => {
    await renderDock();
    await waitForText('Sprint questions');

    const agentsButton = Array.from(document.body.querySelectorAll('[data-helpin-dock] button')).find(
      (b) => b.textContent === 'Agent runs',
    );
    expect(agentsButton).toBeTruthy();
    await act(async () => {
      (agentsButton as HTMLButtonElement).click();
    });
    expect(useDockStore.getState().tab).toBe('agents');

    const chatsButton = Array.from(document.body.querySelectorAll('[data-helpin-dock] button')).find(
      (b) => b.textContent === 'Chats',
    );
    await act(async () => {
      (chatsButton as HTMLButtonElement).click();
    });
    await waitForText('Sprint questions');
    expect(useDockStore.getState().tab).toBe('chats');
  });

  it('selects execution before creating a local chat on its first message', async () => {
    await renderDock();
    await waitForText('Sprint questions');

    const newButton = Array.from(document.body.querySelectorAll('[data-helpin-dock] button')).find(
      (b) => b.textContent?.includes('New chat or task'),
    );
    const controls = document.body.querySelector('.agent-dock-roster-controls');
    const tabs = document.body.querySelector('.agent-dock-tab-list');
    expect(document.body.querySelector('.agent-dock-new-chat-footer')).toBeNull();
    expect(controls?.contains(newButton ?? null)).toBe(true);
    expect(newButton).toBeTruthy();
    expect(tabs).not.toBeNull();
    expect(newButton!.compareDocumentPosition(tabs!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(newButton?.className).not.toContain('bg-[#1c1b19]');
    expect(newButton?.className).toContain('border-[#e6e3dd]');
    expect(newButton?.querySelector('.ask-agent-new-chat-mark')).toBeNull();
    await act(async () => {
      (newButton as HTMLButtonElement).click();
    });
    await waitForText('New chat');
    expect(mocks.createChat).not.toHaveBeenCalled();
    expect(useDockStore.getState().activeChatId).toBeNull();
    const executionPicker = document.body.querySelector<HTMLButtonElement>('[aria-label="Code and Python tools disabled"]');
    expect(executionPicker).not.toBeNull();
    await act(async () => {
      executionPicker?.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, button: 0 }));
    });
    await flush();
    const executionChoice = Array.from(document.body.querySelectorAll<HTMLElement>('[role="menuitemcheckbox"]')).find(
      (item) => item.textContent?.includes('Code & Python'),
    );
    expect(executionChoice).toBeTruthy();
    await act(async () => executionChoice?.click());
    expect(document.body.querySelector('[aria-label="Code and Python tools enabled"]')).not.toBeNull();

    const createdChat: DockChat = { ...CHAT, id: 'chat-2', title: '' };
    mocks.createChat.mockResolvedValue({ data: createdChat, error: null });
    mocks.sendMessage.mockResolvedValue({ data: chatDetail({ chat: createdChat }), error: null });
    const textarea = dockTextarea();
    await act(async () => {
      setTextareaValue(textarea, 'Investigate the signup issue');
      textarea.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    });
    await waitForCondition(() => mocks.sendMessage.mock.calls.length === 1, 'draft chat message was not sent');
    expect(mocks.createChat).toHaveBeenCalledWith('ws-1', '', undefined, null, true);
    expect(mocks.sendMessage).toHaveBeenCalledWith('ws-1', 'chat-2', expect.objectContaining({ content: 'Investigate the signup issue' }));
  });

  it('shows plain-language visibility and lets the owner share with the workspace', async () => {
    const sharedChat: DockChat = { ...CHAT, visibility: 'workspace' };
    mocks.updateChat.mockResolvedValue({ data: sharedChat, error: null });
    await renderDock();
    await waitForText('Sprint questions');

    const visibilityButton = document.body.querySelector<HTMLButtonElement>(
      '[aria-label="Only you can see this. Change who can see this chat"]',
    );
    expect(visibilityButton).not.toBeNull();
    await act(async () => {
      visibilityButton?.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, button: 0 }));
    });
    await waitForText('Who can see this chat?');
    expect(document.body.textContent).not.toContain('Customers and external users can never see Ask Agent chats.');

    const workspaceItem = Array.from(document.body.querySelectorAll<HTMLElement>('[role="menuitem"]'))
      .find((item) => item.textContent?.includes('Everyone at Acme'));
    expect(workspaceItem).toBeTruthy();
    await act(async () => workspaceItem?.click());
    await flush();

    expect(mocks.updateChat).toHaveBeenCalledWith('ws-1', 'chat-1', { visibility: 'workspace' });
    expect(document.body.textContent).toContain('Visible to everyone at Acme');
  });

  it('lets another teammate continue a shared module chat', async () => {
    const sharedChat: DockChat = { ...CHAT, visibility: 'module', module_id: 'support' };
    useAuthStore.setState({ user: { id: 'user-2', email: 'teammate@example.com' } as never });
    mocks.listChats.mockResolvedValue({ data: { chats: [sharedChat] }, error: null });
    mocks.getChat.mockResolvedValue({ data: chatDetail({ chat: sharedChat }), error: null });
    mocks.sendMessage.mockResolvedValue({ data: chatDetail({ chat: sharedChat }), error: null });

    await renderDock();
    await waitForText('Visible to teammates in Support');

    expect(document.body.querySelector('textarea')).not.toBeNull();
    expect(document.body.textContent).not.toContain('Only its creator can continue it.');
    expect(document.body.querySelector('[aria-label*="Change who can see this chat"]')).toBeNull();
    expect(document.body.querySelector('[aria-label="Actions for Sprint questions"]')).not.toBeNull();

    const textarea = dockTextarea();
    await act(async () => {
      setTextareaValue(textarea, 'I will continue this conversation.');
      textarea.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    });
    await flush();

    expect(mocks.sendMessage).toHaveBeenCalledWith(
      'ws-1',
      'chat-1',
      expect.objectContaining({ content: 'I will continue this conversation.' }),
    );
  });

  it('shows attention in the collapsed dock trigger', async () => {
    useDockStore.setState({ collapsed: true });
    mocks.listRuns.mockResolvedValue({ data: { runs: [DOCK_RUN], attention_count: 1 }, error: null });

    await renderDock();
    await waitForText('1 need you');

    expect(document.body.textContent).toContain('Ask Agent');
    expect(document.body.textContent).toContain('1 agent need your attention');
  });

  it('clears a chat from the dock after its question is answered', async () => {
    useDockStore.setState({ collapsed: true });
    const run = { ...DOCK_RUN.run, id: 'ask-run', dock_chat_id: CHAT.id, pause_reason: 'human_input' };
    const chat = { ...CHAT, active_run_id: run.id, active_run_status: 'paused' as const };
    const attention = { ...DOCK_RUN, run, attention_kind: 'input' as const };
    let answered = false;
    mocks.listChats.mockResolvedValue({ data: { chats: [chat] }, error: null });
    mocks.listRuns.mockImplementation(async () => ({ data: { runs: answered ? [] : [attention], attention_count: answered ? 0 : 1 }, error: null }));
    mocks.getChat.mockResolvedValue({ data: chatDetail({ chat, run }), error: null });
    mocks.getChatRun.mockResolvedValue({ data: run, error: null });
    mocks.sendMessage.mockImplementation(async () => {
      answered = true;
      return { data: chatDetail({ chat: { ...chat, active_run_status: 'running' }, run: { ...run, status: 'running', pause_reason: 'none' } }), error: null };
    });

    await renderDock();
    await waitForText('1 need you');
    await act(async () => document.body.querySelector<HTMLButtonElement>('[aria-label="1 agent need your attention"]')?.click());
    await waitForCondition(() => !dockTextarea().disabled, `chat answer composer was not ready: ${dockTextarea().placeholder}`);
    await act(async () => {
      setTextareaValue(dockTextarea(), 'Use the current project');
      dockTextarea().dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    });
    await waitForCondition(() => answered && !document.body.querySelector('[aria-label="1 agent need your attention"]'), 'answered chat remained in dock');
    expect(document.body.querySelector('[aria-label^="Open Ask Agent conversation"]')).toBeNull();
  });

  it('keeps completed and other inactive agents out of the minimized dock', async () => {
    useDockStore.setState({ collapsed: true });
    mocks.listRuns.mockResolvedValue({
      data: {
        runs: [
          dockRunWithStatus('completed', 'Completed review', 'completed'),
          dockRunWithStatus('failed', 'Failed review', 'failed'),
          dockRunWithStatus('cancelled', 'Cancelled review', 'cancelled'),
          dockRunWithStatus('paused', 'Passively paused review', 'paused'),
          dockRunWithStatus('queued', 'Queued review', 'queued'),
          dockRunWithStatus('running', 'Running review', 'running'),
          DOCK_RUN,
        ],
        attention_count: 1,
      },
      error: null,
    });

    await renderDock();
    await waitForText('1 need you');

    expect(document.body.querySelector('[aria-label^="Open QUEUED"]')).toBeTruthy();
    expect(document.body.querySelector('[aria-label^="Open RUNNING"]')).toBeTruthy();
    expect(document.body.querySelector('[aria-label^="Open HLP-42"]')).toBeTruthy();
    const statusDots = Array.from(document.body.querySelectorAll<HTMLElement>('[data-agent-dock-trigger-status-dot]'));
    expect(statusDots).toHaveLength(3);
    expect(statusDots.every((dot) => dot.className.includes('h-2.5') && dot.className.includes('w-2.5'))).toBe(true);
    expect(document.body.querySelector('[aria-label^="Open COMPLETED"]')).toBeNull();
    expect(document.body.querySelector('[aria-label^="Open FAILED"]')).toBeNull();
    expect(document.body.querySelector('[aria-label^="Open CANCELLED"]')).toBeNull();
    expect(document.body.querySelector('[aria-label^="Open PAUSED"]')).toBeNull();
  });

  it('routes each collapsed dock segment to its own destination', async () => {
    useDockStore.setState({ collapsed: true, tab: 'chats' });
    mocks.listRuns.mockResolvedValue({ data: { runs: [DOCK_RUN], attention_count: 1 }, error: null });
    await renderDock();
    await waitForText('Ask Agent');

    const runButton = document.body.querySelector<HTMLButtonElement>('[aria-label^="Open HLP-42"]');
    expect(runButton).toBeTruthy();
    await act(async () => { runButton?.click(); });
    expect(useDockStore.getState()).toMatchObject({ collapsed: false, tab: 'agents', activeRunId: 'agent-run-1' });

    const closeButton = document.body.querySelector<HTMLButtonElement>('[aria-label="Minimize"]');
    await act(async () => {
      closeButton?.click();
      await new Promise((resolve) => window.setTimeout(resolve, 0));
    });

    const askButton = document.body.querySelector<HTMLButtonElement>('[aria-label="Ask Agent"]');
    await act(async () => {
      askButton?.click();
      await new Promise((resolve) => window.setTimeout(resolve, 0));
    });
    expect(useDockStore.getState()).toMatchObject({ collapsed: false, tab: 'chats' });
    await waitForComposerFocus();
  });

  it('keeps agent status and full-session actions out of chat headers', async () => {
    useDockStore.setState({ tab: 'chats', activeRunId: 'agent-run-1' });
    mocks.listRuns.mockResolvedValue({ data: { runs: [DOCK_RUN], attention_count: 1 }, error: null });
    await renderDock();
    await waitForText('Sprint questions');

    const header = document.body.querySelector('[data-dock-header]');
    expect(header?.textContent).not.toContain('Approve');
    expect(header?.querySelector('[aria-label="Open full agent session"]')).toBeNull();
    expect(header?.querySelector('[aria-label="Conversation actions"]')).not.toBeNull();
  });

	it.each([false, true])('shares the displayed chat with a background agent run selected: %s', async (hasBackgroundRun) => {
		if (hasBackgroundRun) {
			useDockStore.setState({ tab: 'chats', activeRunId: 'agent-run-1' });
			mocks.listRuns.mockResolvedValue({ data: { runs: [DOCK_RUN], attention_count: 1 }, error: null });
		}
		await renderDock();
		await waitForText('Sprint questions');
		const trigger = document.body.querySelector<HTMLButtonElement>('[aria-label="Conversation actions"]');
		await act(async () => trigger?.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, button: 0 })));
		await waitForText('Share publicly');
		const share = Array.from(document.body.querySelectorAll<HTMLElement>('[role="menuitem"]'))
			.find((item) => item.textContent === 'Share publicly');
		await act(async () => share?.click());
		await flush();
		expect(mocks.getPublicShare).toHaveBeenCalledWith('ws-1', 'dock_chat', 'chat-1');
		expect(mocks.createPublicShare).toHaveBeenCalledWith('ws-1', 'dock_chat', 'chat-1');
		expect(navigator.clipboard.writeText).toHaveBeenCalledWith('https://helpin.ai/shared/share-token');
	});

	it('shows the API error when public link creation fails', async () => {
		mocks.createPublicShare.mockResolvedValue({ data: null, error: 'failed to manage public link' });
		await renderDock();
		await waitForText('Sprint questions');
		const trigger = document.body.querySelector<HTMLButtonElement>('[aria-label="Conversation actions"]');
		await act(async () => trigger?.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, button: 0 })));
		await waitForText('Share publicly');
		const share = Array.from(document.body.querySelectorAll<HTMLElement>('[role="menuitem"]'))
			.find((item) => item.textContent === 'Share publicly');
		await act(async () => share?.click());
		await flush();
		expect(mocks.toastError).toHaveBeenCalledWith('failed to manage public link');
	});

	it('shows public sharing in the agent run header menu', async () => {
		localStorage.setItem('helpin:agent-dock-selection:ws-1', JSON.stringify({ tab: 'agents', runId: 'agent-run-1' }));
		useDockStore.setState({ tab: 'agents', activeRunId: 'agent-run-1' });
		mocks.listRuns.mockResolvedValue({ data: { runs: [DOCK_RUN], attention_count: 1 }, error: null });
		await renderDock();
		await waitForText('HLP-42');
		const trigger = document.body.querySelector<HTMLButtonElement>('[aria-label="Agent run actions"]');
		expect(trigger).not.toBeNull();
		await act(async () => trigger?.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, button: 0 })));
		await waitForText('Share publicly');
		expect(mocks.getPublicShare).toHaveBeenCalledWith('ws-1', 'agent_run', 'agent-run-1');
		const share = Array.from(document.body.querySelectorAll<HTMLElement>('[role="menuitem"]'))
			.find((item) => item.textContent === 'Share publicly');
		await act(async () => share?.click());
		await flush();
		expect(mocks.createPublicShare).toHaveBeenCalledWith('ws-1', 'agent_run', 'agent-run-1');
	});

  it('presents the dock close control as a minimized action with a tooltip', async () => {
    await renderDock();
    await waitForText('Sprint questions');

    const minimizeButton = document.body.querySelector<HTMLButtonElement>('[aria-label="Minimize"]');
    expect(minimizeButton).not.toBeNull();
    expect(minimizeButton?.getAttribute('data-slot')).toBe('tooltip-trigger');
    expect(document.body.querySelector('[data-dock-header] [aria-label="Close agent dock"]')).toBeNull();

    await act(async () => {
      minimizeButton?.dispatchEvent(new PointerEvent('pointermove', { bubbles: true, pointerType: 'mouse' }));
      await new Promise((resolve) => window.setTimeout(resolve, 350));
    });
    const tooltip = Array.from(document.body.querySelectorAll<HTMLElement>('[data-slot="tooltip-content"]'))
      .find((element) => element.textContent?.includes('Minimize'));
    expect(tooltip?.className).toContain('z-[70]');
  });

  it('maximizes and restores the dock without changing its active conversation', async () => {
    await renderDock();
    await waitForText('Sprint questions');

    const panel = document.body.querySelector<HTMLElement>('#agent-dock-panel');
    const maximizeButton = document.body.querySelector<HTMLButtonElement>('[aria-label="Maximize agent dock"]');
    expect(panel?.getAttribute('data-maximized')).toBeNull();
    expect(maximizeButton).not.toBeNull();

    await act(async () => {
      maximizeButton?.click();
      await Promise.resolve();
    });

    expect(panel?.getAttribute('data-maximized')).toBe('true');
    expect(panel?.className).toContain('h-full');
    expect(document.body.querySelector('[aria-label="Restore agent dock"]')).not.toBeNull();
    expect(document.body.textContent).toContain('Sprint questions');

    const restoreButton = document.body.querySelector<HTMLButtonElement>('[aria-label="Restore agent dock"]');
    await act(async () => {
      restoreButton?.click();
      await Promise.resolve();
    });

    expect(panel?.getAttribute('data-maximized')).toBeNull();
    expect(panel?.className).toContain('w-[min(1120px,92vw)]');
    expect(document.body.querySelector('[aria-label="Maximize agent dock"]')).not.toBeNull();
  });

  it('restores focus to the segment that opened the dock', async () => {
    useDockStore.setState({ collapsed: true });
    await renderDock();
    const askButton = document.body.querySelector<HTMLButtonElement>('[aria-label="Ask Agent"]');
    await act(async () => {
      askButton?.click();
      await new Promise((resolve) => window.setTimeout(resolve, 0));
    });
    await waitForComposerFocus();
    expect(document.body.style.overflow).toBe('hidden');

    const closeButton = document.body.querySelector<HTMLButtonElement>('[aria-label="Minimize"]');
    await act(async () => {
      closeButton?.click();
      await new Promise((resolve) => window.setTimeout(resolve, 0));
    });
    expect(document.activeElement).toBe(askButton);
    expect(document.body.style.overflow).toBe('');
  });

  it('loads the next cursor page when the chat roster nears its end', async () => {
    const olderChat: DockChat = { ...CHAT, id: 'chat-older', title: 'Older conversation' };
    mocks.listChats.mockReset();
    mocks.listChats
      .mockResolvedValueOnce({ data: { chats: [CHAT], next_cursor: 'cursor-1' }, error: null })
      .mockResolvedValueOnce({ data: { chats: [olderChat], next_cursor: null }, error: null });
    await renderDock();
    await waitForText('Sprint questions');

    const roster = document.body.querySelector<HTMLElement>('[role="tabpanel"]');
    expect(roster).toBeTruthy();
    Object.defineProperties(roster!, {
      scrollHeight: { configurable: true, value: 1_000 },
      clientHeight: { configurable: true, value: 500 },
      scrollTop: { configurable: true, value: 450 },
    });
    await act(async () => {
      roster?.dispatchEvent(new Event('scroll', { bubbles: true }));
      await Promise.resolve();
    });

    expect(mocks.listChats).toHaveBeenLastCalledWith('ws-1', 'cursor-1', 30, expect.any(AbortSignal));
    await waitForText('Older conversation');
  });

  it('loads the next cursor page when the agent roster nears its end', async () => {
    const olderRun: DockRunSummary = {
      ...DOCK_RUN,
      run: { ...DOCK_RUN.run, id: 'agent-run-older', status: 'completed' },
      agent: { ...DOCK_RUN.agent, name: 'Older agent run' },
      last_activity_at: '2026-08-10T10:00:00Z',
    };
    mocks.listRuns.mockReset();
    mocks.listRuns
      .mockResolvedValueOnce({ data: { runs: [DOCK_RUN], attention_count: 1, next_cursor: 'run-cursor-1' }, error: null })
      .mockResolvedValueOnce({ data: { runs: [olderRun], attention_count: 0, next_cursor: null }, error: null });
    localStorage.setItem('helpin:agent-dock-selection:ws-1', JSON.stringify({ tab: 'agents', runId: DOCK_RUN.run.id }));
    useDockStore.setState({ tab: 'agents', activeRunId: DOCK_RUN.run.id });
    await renderDock();
    await waitForText('Polish the agent dock');

    const roster = document.body.querySelector<HTMLElement>('[role="tabpanel"]');
    Object.defineProperties(roster!, {
      scrollHeight: { configurable: true, value: 1_000 },
      clientHeight: { configurable: true, value: 500 },
      scrollTop: { configurable: true, value: 450 },
    });
    await act(async () => {
      roster?.dispatchEvent(new Event('scroll', { bubbles: true }));
      await Promise.resolve();
    });

    expect(mocks.listRuns).toHaveBeenLastCalledWith('ws-1', 'run-cursor-1', 30, expect.any(AbortSignal));
    await waitForText('Older agent run');
  });

  it('renders and resolves an approval for a personal agent run', async () => {
    localStorage.setItem('helpin:agent-dock-selection:ws-1', JSON.stringify({ tab: 'agents', runId: 'agent-run-1' }));
    mocks.listRuns.mockResolvedValue({ data: { runs: [DOCK_RUN], attention_count: 1 }, error: null });
    mocks.listRunInteractions.mockResolvedValue({
      data: {
        interactions: [{
          id: 'run-int-1',
          interaction_kind: 'approval_request',
          status: 'pending',
          request_schema_version: '1',
          request_payload: { title: 'Approve agent action', raw_input: { action: { steps: [{ instructions: 'Review the dock' }] } } },
        }],
      },
      error: null,
    });
    mocks.resolveRunInteraction.mockResolvedValue({ data: null, error: null });

    await renderDock();
    await waitForText('HLP-42 · Polish the agent dock');
    await waitForText('Approve agent action');

    const approve = Array.from(document.body.querySelectorAll('button')).find((button) => button.textContent === 'Approve');
    await act(async () => {
      (approve as HTMLButtonElement).click();
    });
    await flush();

    expect(mocks.resolveRunInteraction).toHaveBeenCalledWith(
      'ws-1',
      'agent-run-1',
      'run-int-1',
      expect.objectContaining({ response_payload: { decision: 'approve' } }),
    );
  });

  it('overlays user questions while keeping the composer in the background', async () => {
    const run = { id: 'run-1', status: 'paused', pause_reason: 'human_input' } as never;
    mocks.getChat.mockResolvedValue({ data: chatDetail({ chat: { ...CHAT, active_run_id: 'run-1' }, run }), error: null });
    mocks.listChatRunInteractions.mockResolvedValue({ data: { interactions: [{
      id: 'question-1', interaction_kind: 'request_user_input', status: 'pending',
      request_schema_version: '1', title: 'Choose a project',
      request_payload: { questions: [{ id: 'project', question: 'Which project should I use?', options: [{ label: 'Helpin', description: 'Main project' }] }] },
    }] }, error: null });

    await renderDock();
    await waitForText('Which project should I use?');
    const overlay = document.body.querySelector('[data-dock-interaction-overlay]');
    expect(overlay?.textContent).toContain('Which project should I use?');
    expect(document.body.querySelector('[data-agent-dock-chat-scroll]')?.contains(overlay)).toBe(false);
    expect(dockTextarea()?.disabled).toBe(true);
    expect(dockTextarea()?.closest('[data-dock-interaction-background]')?.hasAttribute('inert')).toBe(true);
  });

  it('renders the approval card from the interactions fallback when events are empty', async () => {
    const run = { id: 'run-1', status: 'paused', pause_reason: 'human_approval' } as never;
    mocks.getChat.mockResolvedValue({
      data: chatDetail({ chat: { ...CHAT, active_run_id: 'run-1' }, run }),
      error: null,
    });
    mocks.listChatRunInteractions.mockResolvedValue({
      data: {
        interactions: [
          {
            id: 'int-9',
            interaction_kind: 'approval_request',
            status: 'pending',
            request_schema_version: '1',
            request_payload: {
              phase: 'dock_plan_confirm',
              title: 'Confirm fallback launch',
              raw_input: { action: { steps: [{ instructions: 'Do the thing' }] } },
            },
          },
        ],
      },
      error: null,
    });
    mocks.resolveInteraction.mockResolvedValue({ data: null, error: null });

    await renderDock();
    await waitForText('Confirm fallback launch');

    const scrollContainer = document.body.querySelector<HTMLElement>('[data-agent-dock-chat-scroll]');
    expect(scrollContainer).not.toBeNull();
    Object.defineProperties(scrollContainer!, {
      scrollHeight: { configurable: true, value: 1_000 },
      clientHeight: { configurable: true, value: 300 },
      scrollTop: { configurable: true, writable: true, value: 200 },
    });
    await act(async () => {
      scrollContainer?.dispatchEvent(new Event('scroll', { bubbles: true }));
      await Promise.resolve();
    });

    const overlay = document.body.querySelector('[data-dock-interaction-overlay]');
    expect(overlay?.textContent).toContain('Confirm fallback launch');
    expect(scrollContainer?.contains(overlay)).toBe(false);
    expect(scrollContainer?.scrollTop).toBe(200);
    expect(dockTextarea()).not.toBeNull();
    expect(scrollContainer?.closest('[data-dock-interaction-background]')?.hasAttribute('inert')).toBe(true);
    expect(document.body.textContent).not.toContain('Agent needs your approval');

    const approve = Array.from(document.body.querySelectorAll('button')).find(
      (b) => b.textContent === 'Approve',
    );
    await act(async () => {
      (approve as HTMLButtonElement).click();
    });
    await flush();

    expect(mocks.resolveInteraction).toHaveBeenCalledWith(
      'ws-1',
      'chat-1',
      'int-9',
      expect.objectContaining({ response_payload: { decision: 'approve' } }),
    );
  });

  it('renders the dock_plan_confirm card and approves through the chat resolver', async () => {
    const run = { id: 'run-1', status: 'paused', pause_reason: 'human_approval' } as never;
    mocks.getChat.mockResolvedValue({
      data: chatDetail({ chat: { ...CHAT, active_run_id: 'run-1' }, run }),
      error: null,
    });
    mocks.listChatRunEvents.mockResolvedValue({
      data: {
        events: [
          {
            id: 'ev-1',
            session_id: 'run-1',
            run_id: 'run-1',
            sequence_no: 1,
            timestamp: '2026-08-01T00:00:01Z',
            type: 'interaction.requested',
            runtime_kind: 'native_sdk',
            payload: {
              interaction_id: 'int-1',
              interaction_kind: 'approval_request',
              status: 'pending',
              request_schema_version: '1',
              request_payload: {
                kind: 'dock_plan_confirm',
                summary: 'Run Review Agent on HLP-12',
                action: {
                  steps: [
                    {
                      agent_id: 'agent-lens',
                      target: { type: 'task', id: 'task-12' },
                      instructions: 'Review the task',
                    },
                  ],
                },
              },
            },
          },
        ],
        next_sequence_no: 1,
      },
      error: null,
    });
    mocks.resolveInteraction.mockResolvedValue({ data: null, error: null });

    await renderDock();
    await waitForText('Run Review Agent on HLP-12');

    const approve = Array.from(document.body.querySelectorAll('button')).find(
      (b) => b.textContent === 'Approve',
    );
    expect(approve).toBeTruthy();
    await act(async () => {
      (approve as HTMLButtonElement).click();
    });
    await flush();

    expect(mocks.resolveInteraction).toHaveBeenCalledWith(
      'ws-1',
      'chat-1',
      'int-1',
      expect.objectContaining({ response_payload: { decision: 'approve' } }),
    );
  });
});

describe('shared dock network ownership', () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  async function renderBothDocks() {
    const context: CommandBarPageContext = { entity_type: 'support_conversation', entity_id: 'conv-42', display_title: 'Refund request' };
    await act(async () => {
      root.render(<TooltipProvider><PageContextProvider>
        <AskAgentsDock hideCollapsedTrigger />
        <AskAgentsDock presentation="embedded" requiredPageContext={context} associatedSupportConversationId="conv-42" active />
      </PageContextProvider></TooltipProvider>);
    });
    await flush();
  }

  it('shares initial lists and ignores unrelated progress across global and support docks', async () => {
    vi.useFakeTimers();
    useDockStore.setState({ collapsed: true });
    const chat = { ...CHAT, support_conversation_id: 'conv-42' };
    mocks.listChats.mockResolvedValue({ data: { chats: [chat] }, error: null });
    mocks.getChat.mockResolvedValue({ data: chatDetail({ chat }), error: null });
    await renderBothDocks();
    expect(mocks.listRuns).toHaveBeenCalledTimes(1);
    expect(mocks.listChats).toHaveBeenCalledTimes(1);
    await act(async () => {
      const detail = { entity_id: 'unrelated-run', status: 'running', update_kind: 'progress' };
      window.dispatchEvent(new CustomEvent('agent_run-updated', { detail }));
      window.dispatchEvent(new CustomEvent('coding_session-updated', { detail }));
      await vi.advanceTimersByTimeAsync(200);
    });
    expect(mocks.listRuns).toHaveBeenCalledTimes(1);
    expect(mocks.listChats).toHaveBeenCalledTimes(1);
  });

  it('coalesces lifecycle aliases into one refresh for both docks', async () => {
    vi.useFakeTimers();
    const chat = { ...CHAT, support_conversation_id: 'conv-42' };
    mocks.listChats.mockResolvedValue({ data: { chats: [chat] }, error: null });
    await renderBothDocks();
    mocks.listRuns.mockClear();
    mocks.listChats.mockClear();
    await act(async () => {
      const detail = { entity_id: 'new-run', status: 'completed', update_kind: 'lifecycle' };
      window.dispatchEvent(new CustomEvent('agent_run-updated', { detail }));
      window.dispatchEvent(new CustomEvent('coding_session-updated', { detail }));
      await vi.advanceTimersByTimeAsync(200);
    });
    expect(mocks.listRuns).toHaveBeenCalledTimes(1);
    expect(mocks.listChats).toHaveBeenCalledTimes(1);
  });

  it('does not read a collapsed paused transcript and reconciles when opened', async () => {
    vi.useFakeTimers();
    useDockStore.setState({ collapsed: true });
    const chat = { ...CHAT, active_run_id: 'idle-run', active_run_status: 'paused' as const };
    mocks.listChats.mockResolvedValue({ data: { chats: [chat] }, error: null });
    mocks.getChat.mockResolvedValue({ data: chatDetail({ chat }), error: null });
    mocks.getChatRun.mockResolvedValue({ data: { id: 'idle-run', status: 'paused', pause_reason: 'awaiting_user_message' }, error: null });
    await renderDockWithHiddenTrigger();
    await act(async () => { await vi.advanceTimersByTimeAsync(15_000); });
    expect(mocks.getChatRun).not.toHaveBeenCalled();
    expect(mocks.listChatRunEvents).not.toHaveBeenCalled();
    await act(async () => { useDockStore.setState({ collapsed: false }); });
    expect(mocks.getChatRun).toHaveBeenCalledTimes(1);
  });

  it('preserves known chat freshness for progress-classified persisted message updates', async () => {
    vi.useFakeTimers();
    useDockStore.setState({ collapsed: true });
    const chat = { ...CHAT, active_run_id: 'chat-run', active_run_status: 'running' as const };
    mocks.listChats.mockResolvedValue({ data: { chats: [chat] }, error: null });
    await renderDockWithHiddenTrigger();
    mocks.listRuns.mockClear();
    mocks.listChats.mockClear();
    mocks.listChats.mockResolvedValue({ data: { chats: [{ ...chat, title: 'Generated message title', last_message_at: '2026-09-07T00:00:00Z' }] }, error: null });
    await act(async () => {
      window.dispatchEvent(new CustomEvent('agent_run-updated', { detail: { entity_id: 'chat-run', status: 'running', update_kind: 'progress' } }));
      await vi.advanceTimersByTimeAsync(200);
    });
    expect(useDockStore.getState().chats[0].title).toBe('Generated message title');
    expect(mocks.listChats).toHaveBeenCalledTimes(1);
    expect(mocks.listRuns).not.toHaveBeenCalled();
  });

  it('refreshes the chat roster for persisted message and child-result session events', async () => {
    vi.useFakeTimers();
    useDockStore.setState({ collapsed: true });
    const chat = { ...CHAT, active_run_id: 'chat-run' };
    mocks.listChats.mockResolvedValue({ data: { chats: [chat] }, error: null });
    await renderDockWithHiddenTrigger();
    mocks.listRuns.mockClear();
    mocks.listChats.mockClear();
    await act(async () => {
      window.dispatchEvent(new CustomEvent('coding_session_event-created', { detail: { parent_id: 'chat-run', data: { type: 'assistant.message.completed' } } }));
      window.dispatchEvent(new CustomEvent('coding_session_event-created', { detail: { parent_id: 'chat-run', data: { type: 'child_run.completed' } } }));
      await vi.advanceTimersByTimeAsync(200);
    });
    expect(mocks.listChats).toHaveBeenCalledTimes(1);
    expect(mocks.listRuns).not.toHaveBeenCalled();
  });

  it('suppresses hidden roster refreshes and recovers a successor run on visibility return', async () => {
    vi.useFakeTimers();
    let visibility: DocumentVisibilityState = 'visible';
    vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility);
    useDockStore.setState({ collapsed: true });
    const chat = { ...CHAT, active_run_id: 'previous-run', active_run_status: 'completed' as const };
    mocks.listChats.mockResolvedValue({ data: { chats: [chat] }, error: null });
    await renderDockWithHiddenTrigger();
    mocks.listRuns.mockClear();
    mocks.listChats.mockClear();
    await act(async () => {
      visibility = 'hidden';
      document.dispatchEvent(new Event('visibilitychange'));
      window.dispatchEvent(new CustomEvent('agent_run-updated', { detail: { entity_id: 'successor-run', status: 'running', update_kind: 'lifecycle' } }));
      await vi.advanceTimersByTimeAsync(500);
    });
    expect(mocks.listChats).not.toHaveBeenCalled();
    expect(mocks.listRuns).not.toHaveBeenCalled();
    mocks.listChats.mockResolvedValue({ data: { chats: [{ ...chat, active_run_id: 'successor-run', active_run_status: 'running' }] }, error: null });
    await act(async () => {
      visibility = 'visible';
      document.dispatchEvent(new Event('visibilitychange'));
      await vi.advanceTimersByTimeAsync(200);
    });
    expect(mocks.listChats).toHaveBeenCalledTimes(1);
    expect(useDockStore.getState().chats[0].active_run_id).toBe('successor-run');
  });
});

describe('chat detail network recovery', () => {
  afterEach(() => { vi.useRealTimers(); vi.restoreAllMocks(); });

  it('does not refresh mounted chat details while hidden and restores remote messages and approval resolution', async () => {
    vi.useFakeTimers();
    let visibility: DocumentVisibilityState = 'visible';
    vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility);
    const chat = { ...CHAT, active_run_id: 'approval-run', active_run_status: 'paused' as const };
    const run = { id: 'approval-run', status: 'paused', pause_reason: 'human_approval' } as never;
    mocks.listChats.mockResolvedValue({ data: { chats: [chat] }, error: null });
    mocks.getChat.mockResolvedValue({ data: chatDetail({ chat, run }), error: null });
    mocks.getChatRun.mockResolvedValue({ data: run, error: null });
    mocks.listChatRunInteractions.mockResolvedValue({ data: { interactions: [{ id: 'approval-remote', interaction_kind: 'approval_request', status: 'pending', request_payload: { title: 'Approve remote action', raw_input: { action: { steps: [{ instructions: 'Review' }] } } } }] }, error: null });
    await renderDock();
    await act(async () => { await vi.advanceTimersByTimeAsync(1); });
    expect(document.body.textContent).toContain('Approve remote action');
    mocks.getChat.mockClear(); mocks.listMessages.mockClear(); mocks.getChatRun.mockClear();
    await act(async () => {
      visibility = 'hidden';
      document.dispatchEvent(new Event('visibilitychange'));
      window.dispatchEvent(new CustomEvent('agent_run-updated', { detail: { entity_id: 'approval-run', status: 'completed' } }));
      await vi.advanceTimersByTimeAsync(500);
    });
    expect(mocks.getChat).not.toHaveBeenCalled();
    expect(mocks.listMessages).not.toHaveBeenCalled();
    expect(mocks.getChatRun).not.toHaveBeenCalled();
    const completed = { id: 'approval-run', status: 'completed', pause_reason: 'none' } as never;
    mocks.getChat.mockResolvedValue({ data: chatDetail({ chat, run: completed }), error: null });
    mocks.getChatRun.mockResolvedValue({ data: completed, error: null });
    mocks.listChatRunInteractions.mockResolvedValue({ data: { interactions: [] }, error: null });
    mocks.listMessages.mockResolvedValue({ data: { messages: [{ id: 'remote-message', workspace_id: 'ws-1', run_id: 'approval-run', dock_chat_id: 'chat-1', dock_chat_sequence: 1, sequence_no: 1, role: 'assistant', content: 'Resolved from another browser', message_type: 'assistant_turn', created_at: '2026-09-07T00:00:00Z' }], next_before: null }, error: null });
    await act(async () => {
      visibility = 'visible';
      document.dispatchEvent(new Event('visibilitychange'));
      await vi.advanceTimersByTimeAsync(500);
    });
    expect(document.body.textContent).toContain('Resolved from another browser');
    expect(document.body.textContent).not.toContain('Approve remote action');
    expect(mocks.getChat).toHaveBeenCalledTimes(1);
    expect(mocks.listMessages).toHaveBeenCalledTimes(1);
  });

  it('follows a roster successor after a collapsed predecessor had populated the chat override', async () => {
    vi.useFakeTimers();
    const chat = { ...CHAT, active_run_id: 'previous-run', active_run_status: 'completed' as const };
    const previous = { id: 'previous-run', status: 'completed' } as never;
    mocks.listChats.mockResolvedValue({ data: { chats: [chat] }, error: null });
    mocks.getChat.mockResolvedValue({ data: chatDetail({ chat, run: previous }), error: null });
    mocks.getChatRun.mockResolvedValue({ data: previous, error: null });
    await renderDock();
    await act(async () => { await vi.advanceTimersByTimeAsync(1); });
    await act(async () => { useDockStore.setState({ collapsed: true }); });
    const successorChat = { ...chat, active_run_id: 'successor-run', active_run_status: 'paused' as const };
    mocks.listChats.mockResolvedValue({ data: { chats: [successorChat] }, error: null });
    await act(async () => {
      window.dispatchEvent(new CustomEvent('agent_run-updated', { detail: { entity_id: 'successor-run', status: 'paused', update_kind: 'lifecycle' } }));
      await vi.advanceTimersByTimeAsync(200);
    });
    const successor = { id: 'successor-run', status: 'paused', pause_reason: 'awaiting_user_message' } as never;
    mocks.getChat.mockResolvedValue({ data: chatDetail({ chat: successorChat, run: successor }), error: null });
    mocks.getChatRun.mockClear().mockResolvedValue({ data: successor, error: null });
    await act(async () => { useDockStore.setState({ collapsed: false }); });
    await act(async () => { await vi.advanceTimersByTimeAsync(1); });
    expect(mocks.getChatRun).toHaveBeenCalledTimes(1);
    expect(useDockStore.getState().chats[0].active_run_id).toBe('successor-run');
  });

  it('does not let a stale roster response overwrite an accepted sharing change', async () => {
    vi.useFakeTimers();
    await renderDock();
    let resolveList!: (value: { data: { chats: DockChat[] }; error: null }) => void;
    mocks.listChats.mockReturnValueOnce(new Promise((resolve) => { resolveList = resolve; }));
    await act(async () => { window.dispatchEvent(new Event('focus')); await vi.advanceTimersByTimeAsync(200); });
    mocks.updateChat.mockResolvedValue({ data: { ...CHAT, visibility: 'workspace' }, error: null });
    await act(async () => document.body.querySelector<HTMLButtonElement>('[aria-label="Only you can see this. Change who can see this chat"]')?.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, button: 0 })));
    const item = Array.from(document.body.querySelectorAll<HTMLElement>('[role="menuitem"]')).find((node) => node.textContent?.includes('Everyone at Acme'));
    await act(async () => item?.click());
    await act(async () => { resolveList({ data: { chats: [CHAT] }, error: null }); });
    expect(useDockStore.getState().chats[0].visibility).toBe('workspace');
  });
});

describe('bounded chat detail reads', () => {
  afterEach(() => { vi.useRealTimers(); vi.restoreAllMocks(); });

  it('queues only one fresh detail read while a previous recovery is pending', async () => {
    vi.useFakeTimers();
    let resolveDetail!: (value: { data: DockChatDetail; error: null }) => void;
    mocks.getChat.mockReturnValueOnce(new Promise((resolve) => { resolveDetail = resolve; })).mockResolvedValue({ data: chatDetail(), error: null });
    await renderDock();
    await act(async () => { await vi.advanceTimersByTimeAsync(1); });
    await act(async () => { window.dispatchEvent(new Event('focus')); await vi.advanceTimersByTimeAsync(101); });
    await act(async () => { window.dispatchEvent(new Event('focus')); await vi.advanceTimersByTimeAsync(101); });
    expect(mocks.getChat).toHaveBeenCalledTimes(1);
    await act(async () => { resolveDetail({ data: chatDetail(), error: null }); });
    expect(mocks.getChat).toHaveBeenCalledTimes(2);
  });

  it('times out hung chat details and recovers on focus', async () => {
    vi.useFakeTimers();
    mocks.getChat.mockReturnValueOnce(new Promise(() => {})).mockResolvedValue({ data: chatDetail(), error: null });
    await renderDock();
    await act(async () => { await vi.advanceTimersByTimeAsync(30_002); });
    expect(document.body.textContent).toContain('Couldn’t refresh this conversation');
    expect((mocks.getChat.mock.calls[0]?.[2] as AbortSignal)?.aborted).toBe(true);
    await act(async () => { window.dispatchEvent(new Event('focus')); await vi.advanceTimersByTimeAsync(101); });
    expect(mocks.getChat).toHaveBeenCalledTimes(2);
    expect(document.body.textContent).not.toContain('Couldn’t refresh this conversation');
  });
});

describe('modal-hidden dock recovery', () => {
  afterEach(() => { vi.useRealTimers(); vi.restoreAllMocks(); });
  it('drops a queued automatic detail refresh when a modal hides the dock', async () => {
    vi.useFakeTimers();
    let resolveDetail!: (value: { data: DockChatDetail; error: null }) => void;
    mocks.getChat.mockReturnValueOnce(new Promise((resolve) => { resolveDetail = resolve; }))
      .mockResolvedValue({ data: chatDetail(), error: null });
    await renderDock();
    await act(async () => { await vi.advanceTimersByTimeAsync(1); });
    await act(async () => { window.dispatchEvent(new Event('focus')); await vi.advanceTimersByTimeAsync(101); });
    expect(mocks.getChat).toHaveBeenCalledTimes(1);
    const modal = document.createElement('div');
    modal.setAttribute('role', 'dialog');
    modal.setAttribute('data-state', 'open');
    await act(async () => { document.body.appendChild(modal); });
    await act(async () => { resolveDetail({ data: chatDetail(), error: null }); await vi.advanceTimersByTimeAsync(500); });
    expect(mocks.getChat).toHaveBeenCalledTimes(1);
    expect((mocks.getChat.mock.calls[0]?.[2] as AbortSignal).aborted).toBe(true);
    await act(async () => { modal.remove(); });
    await act(async () => { await vi.advanceTimersByTimeAsync(1); });
    expect(mocks.getChat).toHaveBeenCalledTimes(2);
  });

  it('pauses snapshot and detail reads behind an external modal and recovers when it closes', async () => {
    vi.useFakeTimers();
    const chat = { ...CHAT, active_run_id: 'modal-run', active_run_status: 'running' as const };
    const run = { id: 'modal-run', status: 'running', pause_reason: 'none' } as never;
    mocks.listChats.mockResolvedValue({ data: { chats: [chat] }, error: null });
    mocks.getChat.mockResolvedValue({ data: chatDetail({ chat, run }), error: null });
    mocks.getChatRun.mockResolvedValue({ data: run, error: null });
    await renderDock();
    await act(async () => { await vi.advanceTimersByTimeAsync(1); });
    const modal = document.createElement('div');
    modal.setAttribute('role', 'dialog');
    modal.setAttribute('data-state', 'open');
    await act(async () => { document.body.appendChild(modal); });
    mocks.getChat.mockClear(); mocks.listMessages.mockClear(); mocks.getChatRun.mockClear();
    await act(async () => {
      window.dispatchEvent(new CustomEvent('agent_run-updated', { detail: { entity_id: 'modal-run', status: 'running', update_kind: 'progress' } }));
      await vi.advanceTimersByTimeAsync(15_000);
    });
    expect(mocks.getChat).not.toHaveBeenCalled();
    expect(mocks.listMessages).not.toHaveBeenCalled();
    expect(mocks.getChatRun).not.toHaveBeenCalled();
    await act(async () => { modal.remove(); });
    await act(async () => { await vi.advanceTimersByTimeAsync(1); });
    expect(mocks.getChat).toHaveBeenCalledTimes(1);
    expect(mocks.listMessages).toHaveBeenCalledTimes(1);
    expect(mocks.getChatRun).toHaveBeenCalledTimes(1);
  });
});

describe('chat detail read lifecycle', () => {
  afterEach(() => { vi.useRealTimers(); vi.restoreAllMocks(); });
  it('releases initial loading when the last queued detail-only read finishes', async () => {
    vi.useFakeTimers();
    const run = { id: 'load-run', status: 'completed', pause_reason: 'none' } as never;
    const chat = { ...CHAT, active_run_id: 'load-run', active_run_status: 'completed' as const };
    let resolveMessages!: (value: { data: { messages: []; next_before: null }; error: null }) => void;
    let resolveDetail!: (value: { data: DockChatDetail; error: null }) => void;
    mocks.listChats.mockResolvedValue({ data: { chats: [chat] }, error: null });
    mocks.getChatRun.mockResolvedValue({ data: run, error: null });
    mocks.getChat.mockResolvedValueOnce({ data: chatDetail({ chat, run }), error: null }).mockReturnValueOnce(new Promise((resolve) => { resolveDetail = resolve; }));
    mocks.listMessages.mockReturnValueOnce(new Promise((resolve) => { resolveMessages = resolve; }));
    await renderDock();
    await act(async () => { await vi.advanceTimersByTimeAsync(1); });
    await act(async () => {
      window.dispatchEvent(new CustomEvent('agent_run-updated', { detail: { entity_id: 'load-run', status: 'completed' } }));
      await vi.advanceTimersByTimeAsync(101);
    });
    await act(async () => { resolveMessages({ data: { messages: [], next_before: null }, error: null }); });
    await act(async () => { resolveDetail({ data: chatDetail({ chat }), error: null }); });
    expect(document.body.querySelector<HTMLTextAreaElement>('textarea')?.disabled).toBe(false);
  });

  it('releases initial loading while a later automatic detail batch remains pending', async () => {
    vi.useFakeTimers();
    const run = { id: 'load-run', status: 'completed', pause_reason: 'none' } as never;
    const chat = { ...CHAT, active_run_id: 'load-run', active_run_status: 'completed' as const };
    let resolveMessages!: (value: { data: { messages: []; next_before: null }; error: null }) => void;
    let resolveDetailB!: (value: { data: DockChatDetail; error: null }) => void;
    let resolveDetailC!: (value: { data: DockChatDetail; error: null }) => void;
    mocks.listChats.mockResolvedValue({ data: { chats: [chat] }, error: null });
    mocks.getChatRun.mockResolvedValue({ data: run, error: null });
    mocks.getChat
      .mockResolvedValueOnce({ data: chatDetail({ chat, run }), error: null })
      .mockReturnValueOnce(new Promise((resolve) => { resolveDetailB = resolve; }))
      .mockReturnValueOnce(new Promise((resolve) => { resolveDetailC = resolve; }));
    mocks.listMessages.mockReturnValueOnce(new Promise((resolve) => { resolveMessages = resolve; }));
    await renderDock();
    await act(async () => { await vi.advanceTimersByTimeAsync(1); });
    await act(async () => {
      window.dispatchEvent(new CustomEvent('agent_run-updated', { detail: { entity_id: 'load-run', status: 'completed' } }));
      await vi.advanceTimersByTimeAsync(101);
    });
    expect(mocks.getChat).toHaveBeenCalledTimes(2);
    await act(async () => { resolveMessages({ data: { messages: [], next_before: null }, error: null }); });
    await act(async () => {
      window.dispatchEvent(new CustomEvent('agent_run-updated', { detail: { entity_id: 'load-run', status: 'completed' } }));
      await vi.advanceTimersByTimeAsync(101);
    });
    expect(mocks.getChat).toHaveBeenCalledTimes(2);
    await act(async () => { resolveDetailB({ data: chatDetail({ chat }), error: null }); });
    expect(mocks.getChat).toHaveBeenCalledTimes(3);
    // Batch C is still pending. A later background read must not keep the
    // initial conversation loader blocking the now-available composer.
    expect(document.body.querySelector<HTMLTextAreaElement>('textarea')?.disabled).toBe(false);
    await act(async () => { resolveDetailC({ data: chatDetail({ chat }), error: null }); });
  });

  it('can load details after StrictMode reattaches the dock', async () => {
    vi.useFakeTimers();
    await act(async () => root.render(<React.StrictMode><TooltipProvider><PageContextProvider><AskAgentsDock /></PageContextProvider></TooltipProvider></React.StrictMode>));
    await act(async () => { await vi.advanceTimersByTimeAsync(1); });
    expect(mocks.getChat).toHaveBeenCalledTimes(1);
  });
});

describe('collapsed chat lifecycle presence', () => {
  afterEach(() => { vi.useRealTimers(); vi.restoreAllMocks(); });
  it('updates the collapsed avatar from roster status without fetching its old transcript', async () => {
    vi.useFakeTimers();
    const chat = { ...CHAT, active_run_id: 'presence-run', active_run_status: 'running' as const };
    const run = { id: 'presence-run', status: 'running', pause_reason: 'none' } as never;
    mocks.listChats.mockResolvedValue({ data: { chats: [chat] }, error: null });
    mocks.getChat.mockResolvedValue({ data: chatDetail({ chat, run }), error: null });
    mocks.getChatRun.mockResolvedValue({ data: run, error: null });
    await renderDock();
    await act(async () => { await vi.advanceTimersByTimeAsync(1); });
    await act(async () => { useDockStore.setState({ collapsed: true }); });
    mocks.getChatRun.mockClear();
    mocks.listChats.mockResolvedValue({ data: { chats: [{ ...chat, active_run_status: 'paused' }] }, error: null });
    await act(async () => {
      window.dispatchEvent(new CustomEvent('agent_run-updated', { detail: { entity_id: 'presence-run', status: 'paused', pause_reason: 'awaiting_user_message', update_kind: 'lifecycle' } }));
      await vi.advanceTimersByTimeAsync(200);
    });
    expect(document.body.querySelector('[aria-label="Ask Agent"] .ask-agent-avatar')?.getAttribute('data-state')).toBe('idle');
    expect(mocks.getChatRun).not.toHaveBeenCalled();
  });
});

describe('follow-up message correlation', () => {
  it.each(['event-first', 'ack-first', 'failed-send', 'lost-ack'] as const)('keeps one stable follow-up row for %s', async (order) => {
    const content = 'Diagnose this follow-up question';
    const earlier = {
      id: 'message-earlier', workspace_id: 'ws-1', run_id: 'run-1', dock_chat_id: 'chat-1',
      dock_chat_sequence: 1, client_message_id: 'earlier-client', role: 'user', content: 'Earlier question',
      message_type: 'prompt', sequence_no: 1, created_at: '2026-09-07T10:00:00Z', delivery_status: 'sent',
    };
    const chat = { ...CHAT, support_conversation_id: 'conv-42', active_run_id: 'run-1', active_run_status: 'paused' as const };
    const run = { id: 'run-1', status: 'paused', pause_reason: 'awaiting_user_message' } as never;
    mocks.listChats.mockResolvedValue({ data: { chats: [chat] }, error: null });
    mocks.getChat.mockResolvedValue({ data: chatDetail({ chat, run }), error: null });
    mocks.getChatRun.mockResolvedValue({ data: { ...run, stream_state_snapshot: {
      live_turn_segments: [{ kind: 'assistant_message', segment_id: 'earlier-answer', assistant_message: {
        message_id: 'earlier-answer', content: 'Previously visible answer', status: 'completed', tool_calls: [],
      } }],
    } }, error: null });
    mocks.listMessages.mockResolvedValue({ data: { messages: [earlier], next_before: null }, error: null });
    let accept!: () => void;
    let accepted: typeof earlier;
    mocks.sendMessage.mockImplementation((_workspace, _chat, payload) => new Promise((resolve) => {
      accepted = { ...earlier, id: 'message-followup', client_message_id: payload.client_message_id, content,
        dock_chat_sequence: 2, sequence_no: 2, message_type: 'user_reply', created_at: '2026-09-07T10:00:01Z' };
      accept = () => resolve((order === 'failed-send' || order === 'lost-ack') ? { data: null, error: 'Delivery rejected' } : { data: chatDetail({ chat, run: { ...run as object, execution_stage: 'resuming' } as never, accepted_message: accepted as never }), error: null });
    }));
    await renderEmbeddedDock({ entity_type: 'support_conversation', entity_id: 'conv-42', display_title: 'Support question' });
    await waitForCondition(() => !dockTextarea().disabled && mocks.getChatRun.mock.calls.length > 0, 'Chat not ready');
    const bubbles = () => (document.querySelector('[data-agent-dock-chat-scroll]')?.textContent ?? '').split(content).length - 1;
    const scroll = document.querySelector<HTMLElement>('[data-agent-dock-chat-scroll]')!;
    const writes: number[] = [];
    let scrollTop = 0;
    Object.defineProperties(scroll, {
      scrollHeight: { configurable: true, get: () => 500 + 100 * bubbles() },
      clientHeight: { configurable: true, value: 300 },
      scrollTop: { configurable: true, get: () => scrollTop, set: (value) => { scrollTop = value; writes.push(value); } },
    });
    await act(async () => {
      setTextareaValue(dockTextarea(), content);
      dockTextarea().dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true }));
    });
    await waitForCondition(() => !!accept, 'Send not pending');
    expect(document.body.textContent).toContain('Preparing your message');
    const expectEarlierAnswerAboveFollowup = () => {
      const text = scroll.textContent ?? '';
      expect(text).toContain('Previously visible answer');
      expect(text.indexOf('Previously visible answer')).toBeLessThan(text.indexOf(content));
    };
    expectEarlierAnswerAboveFollowup();
    const before = bubbles();
    const originalRow = [...scroll.querySelectorAll('p')].find((node) => node.textContent === content);
    expect(originalRow).toBeDefined();
    if (order === 'ack-first') {
      await act(async () => accept());
      expect(document.querySelector('[data-agent-live-status]')?.textContent).toContain('Starting…');
    }
    await act(async () => {
      window.dispatchEvent(new CustomEvent('coding_session_event-created', { detail: {
        parent_id: 'run-1', entity_id: 'msg:message-followup', data: {
          id: 'msg:message-followup', session_id: 'run-1', run_id: 'run-1', sequence_no: 2,
          timestamp: accepted.created_at, type: 'user.message.completed', runtime_kind: 'native_sdk',
          payload: { message_id: accepted.id, persisted_message_id: accepted.id, role: 'user', message_type: 'user_reply',
            content, sequence_no: 2, actor_user_id: 'user-1', client_message_id: accepted.client_message_id, delivery_status: 'pending' },
          runtime_metadata: { source: 'agent_run_message' },
        },
      } }));
    });
    const during = bubbles();
    expectEarlierAnswerAboveFollowup();
    if (order !== 'ack-first') await act(async () => accept());
    await flush();
    const after = bubbles();
    expectEarlierAnswerAboveFollowup();
    expect([before, during, after]).toEqual([1, 1, 1]);
    expect(writes).not.toContain(700);
    expect(mocks.sendMessage).toHaveBeenCalledTimes(1);
    if (order === 'failed-send' || order === 'lost-ack') {
      expect(scroll.textContent).toContain('Delivery rejected');
      expect(scroll.textContent).toContain('Retry');
      expect(scroll.textContent).not.toContain('Sending…');
      if (order === 'lost-ack') {
        mocks.listMessages.mockResolvedValue({ data: { messages: [earlier, accepted!], next_before: null }, error: null });
        const reads = mocks.listMessages.mock.calls.length;
        await act(async () => { window.dispatchEvent(new Event('focus')); await new Promise((resolve) => setTimeout(resolve, 150)); });
        await waitForCondition(() => mocks.listMessages.mock.calls.length > reads, 'Recovery did not fetch messages');
        await flush();
        expect(bubbles()).toBe(1);
        expect(scroll.textContent).not.toContain('Delivery rejected');
        expect(scroll.textContent).not.toContain('Retry');
        expect(scroll.textContent).not.toContain('Sending…');
        expect(mocks.sendMessage).toHaveBeenCalledTimes(1);
        expect(useDockStore.getState().transcripts['chat-1']?.messages.map((message) => message.id)).toContain(accepted!.id);
      }
    } else {
      expect([...scroll.querySelectorAll('p')].find((node) => node.textContent === content)).toBe(originalRow);
      expect(scroll.textContent).not.toContain('Sending…');
    }
  });
});


describe('inherited AI route disclosure', () => {
  it('submits an explicitly selected profile with the first chat message', async () => {
    mocks.sendMessage.mockResolvedValue({ data: chatDetail(), error: null });
    await renderDock();
    const props = mocks.aiPicker.mock.calls.at(-1)?.[0] as unknown as { onChange: (value: { ai_profile_id: string }) => void };
    await act(async () => { props.onChange({ ai_profile_id: 'personal-profile' }); });
    const textarea = dockTextarea();
    await act(async () => { setTextareaValue(textarea, 'Review the current task'); });
    await act(async () => { textarea.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true })); });
    await flush();
    expect(mocks.sendMessage).toHaveBeenCalledWith('ws-1', 'chat-1', expect.objectContaining({ ai_profile_id: 'personal-profile', content: 'Review the current task' }));
    expect(mocks.sendMessage.mock.calls[0]?.[2]?.model_connection_id).toBeUndefined();
  });
  it('passes Ask Agent’s saved profile to the launch picker', async () => {
    await renderDock();
    expect(mocks.aiPicker).toHaveBeenCalledWith(expect.objectContaining({ defaultProfileId: 'ask-default', workspaceId: 'ws-1', inDock: true }), undefined);
  });
  it('waits for the agent default instead of presenting a workspace fallback', async () => {
    mocks.useAskAgentDefaults.mockReturnValue({ data: undefined, isPending: true, isError: false });
    await renderDock();
    expect(document.body.textContent).toContain('Loading…');
    expect(mocks.aiPicker).not.toHaveBeenCalled();
  });
});

it('opens a direct link from a collapsed dock with no previous selection', async () => {
  localStorage.removeItem('helpin:agent-dock-selection:ws-1');
  useDockStore.setState({ collapsed: true });
  const shared = { ...CHAT, id: 'linked-chat', title: 'Linked conversation' };
  window.history.replaceState({}, '', '/w/acme/pm/my-work?ask_chat=linked-chat');
  mocks.getChat.mockResolvedValue({ data: chatDetail({ chat: shared }), error: null });
  try {
    await renderDock();
    expect(useDockStore.getState()).toMatchObject({ collapsed: false, activeChatId: shared.id });
    expect(mocks.listChats).toHaveBeenCalledTimes(1);
    expect(window.location.search).not.toContain('ask_chat');
  } finally {
    window.history.replaceState({}, '', '/');
  }
});

it.each([true, false])('opens the linked chat instead of the saved selection (in first page: %s)', async (inFirstPage) => {
  const shared = { ...CHAT, id: 'linked-chat', title: 'Linked conversation' };
  window.history.replaceState({}, '', '/w/acme/pm/my-work?ask_chat=linked-chat');
  mocks.listChats.mockResolvedValue({ data: { chats: inFirstPage ? [CHAT, shared] : [CHAT] }, error: null });
  mocks.getChat.mockImplementation(async (_workspaceId: string, chatId: string) => ({ data: chatDetail({ chat: chatId === shared.id ? shared : CHAT }), error: null }));
  try {
    await renderDock();
    expect(useDockStore.getState().activeChatId).toBe(shared.id);
    expect(mocks.getChat.mock.calls.some((call) => call[1] === shared.id)).toBe(true);
    expect(window.location.search).not.toContain('ask_chat');
  } finally {
    window.history.replaceState({}, '', '/');
  }
});

it('shows an error for an inaccessible linked chat instead of opening the saved chat, and can retry', async () => {
  window.history.replaceState({}, '', '/w/acme/pm/my-work?ask_chat=linked-chat');
  mocks.getChat.mockResolvedValue({ data: null, error: 'Chat not found or access denied', status: 404 });
  try {
    await renderDock();
    expect(useDockStore.getState().activeChatId).toBe('linked-chat');
    expect(document.body.textContent).toContain('Unable to open this conversation chat.');
    expect(document.body.textContent).toContain('Ask its owner to share it with your workspace.');
    expect(mocks.getChat.mock.calls.every(call => call[1] === 'linked-chat')).toBe(true);
    const shared = { ...CHAT, id: 'linked-chat', title: 'Linked conversation' };
    mocks.getChat.mockResolvedValue({ data: chatDetail({ chat: shared }), error: null });
    const retry = Array.from(document.querySelectorAll('button')).find(button => button.textContent === 'Retry');
    await act(async () => { retry?.click(); });
    await flush();
    expect(document.body.textContent).not.toContain('Unable to open this conversation chat.');
    expect(useDockStore.getState().activeChatId).toBe(shared.id);
  } finally {
    window.history.replaceState({}, '', '/');
  }
});

it('preserves an older pinned chat selection while pins load separately from history', async () => {
  const older = { ...CHAT, id: 'older-pin', title: 'Older pinned chat' };
  localStorage.setItem('helpin:agent-dock-selection:ws-1', JSON.stringify({ tab: 'chats', chatId: older.id }));
  const state = { chats: [], runs: [], loading: true, pending: false, unavailable: true, togglePin: vi.fn(), removeArchivedChat: vi.fn() };
  mocks.useDockPins.mockReturnValue(state);
  await renderDock();
  expect(useDockStore.getState().activeChatId).toBe(older.id);
  mocks.useDockPins.mockReturnValue({ ...state, chats: [older], loading: false, unavailable: false });
  await renderDock();
  expect(useDockStore.getState().activeChatId).toBe(older.id);
});

it('lets the running chat steer with Send while retaining pause and stop controls', async () => {
  const run = { id: 'run-1', status: 'running', runtime_kind: 'native_sdk', pause_reason: 'none' };
  mocks.getChat.mockResolvedValue({ data: chatDetail({ chat: { ...CHAT, active_run_id: run.id }, run: run as never }), error: null });
  mocks.getChatRun.mockResolvedValue({ data: run, error: null });
  await renderDock();
  await waitForCondition(() => !dockTextarea().disabled, 'Steering composer stayed disabled');
  const textarea = dockTextarea();
  expect(textarea.placeholder).toBe('Send instructions to this run…');
  await act(async () => { setTextareaValue(textarea, 'Limit the research to three companies'); });
  const send = document.body.querySelector<HTMLButtonElement>('button[title="Send"]')!;
  expect(send.disabled).toBe(false);
  expect(document.body.querySelector('[aria-label="Pause agent"]')).not.toBeNull();
  expect(document.body.querySelector('[aria-label="Stop agent"]')).not.toBeNull();
  await act(async () => { send.click(); });
  expect(mocks.steerChatRun).toHaveBeenCalledWith('ws-1', 'chat-1', 'run-1', expect.objectContaining({ content: 'Limit the research to three companies' }));
  expect(mocks.sendMessage).not.toHaveBeenCalled();
  expect(mocks.createChat).not.toHaveBeenCalled();
  expect(textarea.value).toBe('');
  expect(document.body.textContent).toContain('Instruction queued for the next safe boundary.');
});

it('retains a failed steering draft and retries its command instead of posting a chat turn', async () => {
  const run = { id: 'run-1', status: 'running', runtime_kind: 'native_sdk', pause_reason: 'none' };
  mocks.getChat.mockResolvedValue({ data: chatDetail({ chat: { ...CHAT, active_run_id: run.id }, run: run as never }), error: null });
  mocks.getChatRun.mockResolvedValue({ data: run, error: null });
  mocks.steerChatRun.mockResolvedValueOnce({ data: null, error: 'Connection lost', status: 502 });
  await renderDock();
  await waitForCondition(() => !dockTextarea().disabled, 'Steering composer stayed disabled');
  await act(async () => { setTextareaValue(dockTextarea(), 'Research only'); });
  await act(async () => { document.body.querySelector<HTMLButtonElement>('button[title="Send"]')!.click(); });
  expect(dockTextarea().value).toBe('Research only');
  expect(document.body.textContent).toContain('Connection lost');
  await act(async () => { document.body.querySelector<HTMLButtonElement>('button[title="Send"]')!.click(); });
  expect(mocks.steerChatRun.mock.calls[0]).toEqual(mocks.steerChatRun.mock.calls[1]);
  expect(mocks.sendMessage).not.toHaveBeenCalled();
});
