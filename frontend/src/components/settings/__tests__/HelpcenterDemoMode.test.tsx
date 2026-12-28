// @vitest-environment jsdom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { TooltipProvider } from '@/components/ui/tooltip'

const { saved, update, changeAssistant } = vi.hoisted(() => ({
  changeAssistant: vi.fn(),
  saved: { config: {} as Record<string, unknown> },
  update: vi.fn(async (_workspace: string, patch: Record<string, unknown>) => {
    saved.config = { ...saved.config, ...patch }
    return { data: saved.config }
  }),
}))
vi.mock('@/lib/services/docsService', () => ({ docsService: {
  getHelpcenterConfig: async () => ({ data: saved.config }),
  listSpaces: async () => ({ data: [] }),
  updateHelpcenterConfig: update,
}}))
vi.mock('@/hooks/queries', () => ({
  useDocsHelpcenterLocales: () => ({ data: undefined }),
  useUpdateDocsHelpcenterLocales: () => ({ mutateAsync: vi.fn() }),
}))
vi.mock('@tanstack/react-router', () => ({ Link: () => null }))
vi.mock('../useHelpAssistantSetting', () => ({ useHelpAssistantSetting: () => ({ ready: true, enabled: false, onChange: changeAssistant }) }))
vi.mock('../helpcenter/HelpcenterLocalesCard', () => ({ HelpcenterLocalesCard: () => null }))
vi.mock('../helpcenter/HelpcenterTranslationsTable', () => ({ HelpcenterTranslationsTable: () => null }))
vi.mock('../helpcenter/HelpcenterCustomDomainStatus', () => ({ HelpcenterCustomDomainStatus: () => null }))

import { HelpcenterTab } from '../HelpcenterTab'

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true })
let root: Root
let container: HTMLDivElement
beforeEach(() => vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} }))
afterEach(() => { act(() => root?.unmount()); container?.remove(); vi.clearAllMocks(); vi.unstubAllGlobals() })

describe('Help Center settings', () => {
  it('keeps publication status and the shared assistant independent of unsaved homepage edits', async () => {
    saved.config = { brand_name: 'Example', subdomain: 'example', is_published: true }
    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)
    await act(async () => root.render(<TooltipProvider><HelpcenterTab workspaceId="workspace" workspaceName="Example" workspaceSlug="example" /></TooltipProvider>))
    const status = container.querySelector('[role="status"]')!
    expect(status.textContent).toBe('Live')
    expect(container.textContent).not.toContain('Unsaved changes')
    await act(async () => container.querySelector<HTMLButtonElement>('#help-assistant-workspace')!.click())
    expect(changeAssistant).toHaveBeenCalledWith(true)
    expect(container.textContent).not.toContain('Unsaved changes')
    const headline = container.querySelector<HTMLInputElement>('#hc-hero-title')!
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(headline, 'New headline')
      headline.dispatchEvent(new Event('input', { bubbles: true }))
      container.querySelector<HTMLButtonElement>('#hc-publish')!.click()
    })
    expect(headline.closest('details')?.querySelector('strong')?.textContent).toBe('New headline')
    expect(status.textContent).toBe('Live')
    expect(container.textContent).toContain('Save changes to take the help center offline.')
    expect(update).not.toHaveBeenCalled()
    await act(async () => { container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })) })
    expect(update.mock.lastCall?.[1]).toMatchObject({ is_published: false, homepage_config: { hero_title: 'New headline' } })
    expect(status.textContent).toBe('Offline')
    expect(container.textContent).not.toContain('Unsaved changes')
  })

  it.each([true, false])('preserves indexing preference %s through save, reload, and leaving demo mode', async (indexing) => {
    saved.config = { brand_name: 'Example', subdomain: 'example', demo_mode: false, search_indexing_enabled: indexing }
    container = document.createElement('div')
    document.body.appendChild(container)
    const mount = async () => {
      root = createRoot(container)
      await act(async () => root.render(<TooltipProvider><HelpcenterTab workspaceId="workspace" workspaceName="Example" workspaceSlug="example" /></TooltipProvider>))
    }
    const submit = async () => act(async () => { container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })) })
    await mount()
    await act(async () => container.querySelector<HTMLButtonElement>('#hc-demo-mode')!.click())
    expect(container.querySelector('#hc-indexing')!.getAttribute('aria-checked')).toBe('false')
    expect(container.querySelector<HTMLButtonElement>('#hc-indexing')!.disabled).toBe(true)
    await submit()
    expect(update.mock.lastCall?.[1]).toMatchObject({ demo_mode: true, search_indexing_enabled: indexing })
    act(() => root.unmount())
    await mount()
    await act(async () => container.querySelector<HTMLButtonElement>('#hc-demo-mode')!.click())
    expect(container.querySelector('#hc-indexing')!.getAttribute('aria-checked')).toBe(String(indexing))
    await submit()
    expect(update.mock.lastCall?.[1]).toMatchObject({ demo_mode: false, search_indexing_enabled: indexing })
  })
})
