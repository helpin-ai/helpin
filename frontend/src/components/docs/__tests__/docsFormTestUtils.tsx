import { act, type ReactNode } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, vi } from 'vitest'
import { TooltipProvider } from '@/components/ui/tooltip'

export function stubDocsFormResizeObserver() {
  vi.stubGlobal('ResizeObserver', class {
    observe() {}
    unobserve() {}
    disconnect() {}
  })
}

/** Render the real portalled dialog and keyboard pickers, including their accessible names. */
export function setupDocsForm() {
  let root: Root
  const scroll = Element.prototype.scrollIntoView
  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
    stubDocsFormResizeObserver()
    Element.prototype.scrollIntoView = () => {}
    root = createRoot(document.body.appendChild(document.createElement('div')))
  })
  afterEach(() => {
    act(() => root.unmount())
    document.body.innerHTML = ''
    Element.prototype.scrollIntoView = scroll
    vi.unstubAllGlobals()
    vi.clearAllMocks()
  })
  return async (element: ReactNode) => {
    await act(async () => root.render(<TooltipProvider>{element}</TooltipProvider>))
  }
}

export function button(selector: string) {
  const match = document.querySelector<HTMLButtonElement>(selector)
  if (!match) throw new Error('Missing button ' + selector)
  return match
}

export function submit() {
  return button('[role="dialog"] button[type="submit"]')
}

export async function click(element: HTMLElement) {
  await act(async () => element.click())
}

export async function choose(trigger: string, label: string) {
  if (button(trigger).getAttribute('aria-expanded') !== 'true') await click(button(trigger))
  const option = document.querySelector<HTMLElement>(`[role="option"][aria-label="${label}"]`)
  if (!option) throw new Error('Missing option ' + label)
  await click(option)
}

export function fill(selector: string, value: string) {
  const input = document.querySelector<HTMLInputElement>(selector)!
  act(() => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set?.call(input, value)
    input.dispatchEvent(new Event('input', { bubbles: true }))
  })
}
