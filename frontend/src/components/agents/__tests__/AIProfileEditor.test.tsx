// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { AIProfileEditor } from '../AIProfileEditor';
import { AIModelCombobox } from '../AIModelCombobox';
import { aiProfileService } from '@/lib/services/aiProfileService';
import type { AIConnection } from '@/lib/services/aiConnectionService';
import { TooltipProvider } from '@/components/ui/tooltip';
import { toast } from 'sonner';

vi.mock('@/hooks/queries/useAIConnections', () => ({ useConnectionModels: () => ({data: undefined}) }));

vi.mock('@/lib/services/aiProfileService', () => ({
  aiProfileService: { save: vi.fn(), list: vi.fn(), remove: vi.fn(), settings: vi.fn(), setDefault: vi.fn() },
}));
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root;
let client: QueryClient;

const connection = (over: Partial<AIConnection> & { id: string }): AIConnection => ({
  scope: 'workspace',
  user_id: null,
  name: over.id,
  provider: 'openai',
  status: 'connected',
  ...over,
});

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
  HTMLElement.prototype.scrollIntoView = vi.fn();
  const container = document.createElement('div');
  document.body.append(container);
  root = createRoot(container);
  client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  vi.mocked(aiProfileService.save).mockResolvedValue({ data: null, error: 'test response' });
});

afterEach(async () => {
  act(() => root.unmount());
  await settlePopoverFocus();
  client.clear();
  document.body.innerHTML = '';
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  vi.clearAllMocks();
});

async function render(node: React.ReactNode) {
  await act(async () => root.render(<QueryClientProvider client={client}><TooltipProvider>{node}</TooltipProvider></QueryClientProvider>));
}

// Radix restores focus on a timer after closing a popover. Let it finish before
// opening another, otherwise the old scope can dismiss the new picker.
async function settlePopoverFocus() {
  await act(async () => { await new Promise(resolve => setTimeout(resolve, 0)); });
}

async function openConnectionPicker(index = 0) {
  await settlePopoverFocus();
  const triggers = document.querySelectorAll<HTMLButtonElement>('button[id$="-connection"]');
  return act(async () => triggers[index].click());
}

it('keeps the fallback list inside the profile scope and off the primary connection', async () => {
  const connections = [
    connection({ id: 'shared-a', name: 'Shared A' }),
    connection({ id: 'shared-b', name: 'Shared B' }),
    connection({ id: 'mine', name: 'Mine', scope: 'personal', user_id: 'u1' }),
  ];
  await render(
    <AIProfileEditor
      workspaceId="ws"
      scope="workspace"
      connections={connections}
      onClose={() => {}}
    />,
  );
  await openConnectionPicker(0);
  expect(document.querySelector('[cmdk-item][data-value="mine"]')).toBeNull();
  await act(async () => document.querySelector<HTMLElement>('[cmdk-item][data-value="shared-a"]')!.click());

  await act(async () => {
    const buttons = Array.from(document.querySelectorAll('button'));
    buttons.find((button) => button.textContent === 'Add fallback')!.click();
  });
  await openConnectionPicker(1);
  expect(document.querySelector('[cmdk-item][data-value="shared-b"]')).not.toBeNull();
  expect(document.querySelector('[cmdk-item][data-value="shared-a"]')).toBeNull();
  expect(document.querySelector('[cmdk-item][data-value="mine"]')).toBeNull();
});

it('explains why a policy-blocked connection cannot be chosen', async () => {
  const connections = [
    connection({
      id: 'blocked',
      name: 'Blocked key',
      policy: { allowed: false, message: 'Customer keys are disabled for this workspace.' },
    }),
  ];
  await render(
    <AIProfileEditor workspaceId="ws" scope="workspace" connections={connections} onClose={() => {}} />,
  );
  await openConnectionPicker(0);
  const item = document.querySelector<HTMLElement>('[cmdk-item][data-value="blocked"]')!;
  expect(item.getAttribute('aria-disabled')).toBe('true');
  expect(document.body.textContent).toContain('Customer keys are disabled for this workspace.');
});

it('names the missing field instead of disabling the submit button', async () => {
  await render(
    <AIProfileEditor
      workspaceId="ws"
      scope="workspace"
      connections={[connection({ id: 'shared-a', name: 'Shared A' })]}
      onClose={() => {}}
    />,
  );
  await settlePopoverFocus();
  const name = document.querySelector<HTMLInputElement>('input[id$="-name"]')!;
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(name, 'Daily driver');
    name.dispatchEvent(new Event('input', { bubbles: true }));
  });
  await act(async () => document.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })));
  expect(toast.error).toHaveBeenCalledWith('Choose a primary connection');

  await openConnectionPicker(0);
  await act(async () => document.querySelector<HTMLElement>('[cmdk-item][data-value="shared-a"]')!.click());
  await act(async () => document.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })));
  expect(toast.error).toHaveBeenCalledWith('Enter a primary model');
  expect(aiProfileService.save).not.toHaveBeenCalled();
});

it('saves the resolved route for a catalog model', async () => {
  vi.mocked(aiProfileService.save).mockResolvedValue({
    data: {
      id: 'p1',
      workspace_id: 'ws',
      user_id: null,
      scope: 'workspace',
      name: 'Daily driver',
      revision: 1,
      primary: { connection_id: 'shared-a', model: { provider: 'openai', model: 'gpt-5.6-luna', controls: {} } },
      fallback: null,
    },
    error: null,
  });
  await render(
    <AIProfileEditor
      workspaceId="ws"
      scope="workspace"
      connections={[connection({ id: 'shared-a', name: 'Shared A' })]}
      onClose={() => {}}
    />,
  );
  await settlePopoverFocus();
  const name = document.querySelector<HTMLInputElement>('input[id$="-name"]')!;
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(name, 'Daily driver');
    name.dispatchEvent(new Event('input', { bubbles: true }));
  });
  await openConnectionPicker(0);
  await act(async () => document.querySelector<HTMLElement>('[cmdk-item][data-value="shared-a"]')!.click());
  await settlePopoverFocus();
  await act(async () => document.querySelector<HTMLButtonElement>('button[id$="-model"]')!.click());
  const option = document.querySelector<HTMLElement>('[cmdk-item]')!;
  const chosen = option.getAttribute('data-value')!;
  await act(async () => option.click());
  await act(async () => document.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })));
  expect(aiProfileService.save).toHaveBeenCalledWith(
    'ws',
    expect.objectContaining({
      name: 'Daily driver',
      scope: 'workspace',
      primary: expect.objectContaining({
        connection_id: 'shared-a',
        model: expect.objectContaining({ provider: 'openai', model: chosen }),
      }),
    }),
    undefined,
  );
});


it('shows thinking level outside Advanced settings for a ChatGPT connection', async () => {
  vi.spyOn(Element.prototype, 'clientHeight', 'get').mockReturnValue(200);
  await render(<AIProfileEditor workspaceId="ws" scope="personal" connections={[connection({ id: 'chatgpt', name: 'My ChatGPT', provider: 'openai_chatgpt', scope: 'personal', user_id: 'owner' })]} onClose={() => {}} />);
  await openConnectionPicker(0);
  await act(async () => document.querySelector<HTMLElement>('[cmdk-item][data-value="chatgpt"]')!.click());
  const thinking = document.querySelector<HTMLButtonElement>('button[id$="-reasoning"]');
  expect(thinking).not.toBeNull();
  expect(thinking?.closest('details')).toBeNull();
  expect(document.querySelector(`label[for="${thinking?.id}"]`)?.textContent).toBe('Thinking level');
  await settlePopoverFocus();
  await act(async () => thinking!.click());
  await act(async () => document.querySelector<HTMLElement>('[cmdk-item][data-value="high"]')!.click());
  expect(thinking?.textContent).toContain('High');
  await settlePopoverFocus();
  const name = document.querySelector<HTMLInputElement>('input[id$="-name"]')!;
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(name, 'My Sol');
    name.dispatchEvent(new Event('input', { bubbles: true }));
    document.querySelector<HTMLButtonElement>('button[id$="-model"]')!.click();
  });
  expect(Array.from(document.querySelectorAll('[cmdk-item]')).map(item => item.getAttribute('data-value'))).toEqual(['gpt-6.3-astra', 'gpt-6.2-sol', 'gpt-6.2-astra', 'gpt-6.1-terra', 'gpt-6-luna']);
  expect(document.querySelector('[cmdk-item][data-value="gpt-6.2-astra"]')?.textContent).toBe('GPT-6.2 Astra');
  expect(document.querySelector('[data-slot="command-input-wrapper"]')?.hasAttribute('hidden')).toBe(true);
  await act(async () => document.querySelector<HTMLElement>('[cmdk-item][data-value="gpt-6.2-sol"]')!.click());
  await act(async () => document.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })));
  await settlePopoverFocus();
  await act(async () => document.querySelector<HTMLButtonElement>('button[id$="-model"]')!.click());
  expect(document.querySelectorAll('[cmdk-item]').length).toBe(5);
  expect(aiProfileService.save).toHaveBeenCalledWith('ws', expect.objectContaining({
    primary: expect.objectContaining({ connection_id: 'chatgpt', model: expect.objectContaining({ provider: 'openai_chatgpt', model: 'gpt-6.2-sol', controls: expect.objectContaining({ reasoning_effort: 'high' }) }) }),
  }), undefined);
});

it('offers exact ID entry on demand for short provider lists', async () => {
  vi.spyOn(Element.prototype, 'clientHeight', 'get').mockReturnValue(200);
  const onChange = vi.fn();
  await render(<AIModelCombobox provider="openai" models={[{ id: 'gpt-test', name: 'Test' }]} value="" onChange={onChange} />);
  await act(async () => document.querySelector<HTMLButtonElement>('button[aria-label="Model"]')!.click());
  expect(document.querySelector('[data-slot="command-input-wrapper"]')?.hasAttribute('hidden')).toBe(true);
  await act(async () => Array.from(document.querySelectorAll('button')).find(b => b.textContent === 'Enter model ID')!.click());
  const input = document.querySelector<HTMLInputElement>('[cmdk-input]')!;
  await act(async () => new Promise(resolve => requestAnimationFrame(() => resolve(undefined))));
  expect(document.activeElement).toBe(input);
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, 'custom-123');
    input.dispatchEvent(new Event('input', { bubbles: true }));
  });
  await act(async () => document.querySelector<HTMLElement>('[cmdk-item][data-value="custom:custom-123"]')!.click());
  expect(onChange).toHaveBeenCalledWith('custom-123');
});

it.each([
  ['anthropic', 'claude-fable-5-2', 'Claude Fable 5.2'],
  ['openrouter', 'anthropic/claude-fable-5.2', 'Claude Fable 5.2'],
  ['openai', 'gpt-6.3-astra', 'GPT-6.3 Astra'],
  ['openrouter', 'openai/gpt-6.3-astra', 'GPT-6.3 Astra'],
  ['openrouter', 'openai/gpt-6.2-sol', 'GPT-6.2 Sol'],
])('saves the exact %s model identifier %s from one display label', async (provider, model, label) => {
  await render(<AIProfileEditor workspaceId="ws" scope="workspace" connections={[connection({ id: 'new-provider', provider })]} onClose={() => {}} />);
  await settlePopoverFocus();
  const name = document.querySelector<HTMLInputElement>('input[id$="-name"]')!;
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(name, 'New model');
    name.dispatchEvent(new Event('input', { bubbles: true }));
  });
  await openConnectionPicker(0);
  await act(async () => document.querySelector<HTMLElement>('[cmdk-item][data-value="new-provider"]')!.click());
  await settlePopoverFocus();
  await act(async () => document.querySelector<HTMLButtonElement>('button[id$="-model"]')!.click());
  const option = document.querySelector<HTMLElement>(`[cmdk-item][data-value="${model}"]`)!;
  expect(option.textContent).toBe(label);
  await act(async () => option.click());
  expect(document.body.textContent).not.toContain('Custom model.');
  expect(document.querySelectorAll('button[type="submit"]')).toHaveLength(1);
  await act(async () => document.querySelector<HTMLButtonElement>('button[type="submit"]')!.click());
  expect(aiProfileService.save).toHaveBeenCalledWith('ws', expect.objectContaining({
    primary: expect.objectContaining({ model: expect.objectContaining({ provider, model }) }),
  }), undefined);
});
