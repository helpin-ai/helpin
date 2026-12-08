// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { describe, expect, it, vi } from 'vitest'

import { LabelBadge, LabelPicker } from '../LabelPicker'
import { TooltipProvider } from '@/components/ui/tooltip'

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

describe('LabelBadge', () => {
  it('truncates long label names to a single line', () => {
    const container = document.createElement('div')
    document.body.appendChild(container)
    const root = createRoot(container)

    act(() => {
      root.render(
        <LabelBadge
          label={{
            id: 'label-1',
            workspace_id: 'ws-1',
            name: 'Very Long Label Name That Should Truncate Instead Of Expanding Forever',
            color: '#22c55e',
            team_id: null,
            archived: false,
            created_at: '',
            updated_at: '',
          }}
        />,
      )
    })

    const textNode = Array.from(container.querySelectorAll('span')).find(
      (element) =>
        element.textContent?.includes('Very Long Label Name') &&
        element.className.includes('truncate'),
    )
    const badge = container.firstElementChild

    expect(textNode?.className).toContain('truncate')
    expect(textNode?.className).toContain('min-w-0')
    expect(badge?.className).toContain('h-5')
    expect(badge?.className).toContain('text-[11px]')
    expect(badge?.className).not.toContain('text-ui')

    act(() => {
      root.unmount()
    })
    container.remove()
  })

  const tableLabels = [
    { id: 'label-1', name: 'Frontend', color: '#22c55e' },
    { id: 'label-2', name: 'Customer request', color: '#3b82f6' },
    { id: 'label-3', name: 'High confidence', color: '#f59e0b' },
  ].map((label) => ({
    ...label,
    workspace_id: 'ws-1',
    team_id: null,
    archived: false,
    created_at: '',
    updated_at: '',
  }))

  function renderTableLabels(viewportWidth: number, labelsWidth: number) {
    // jsdom has no layout, so give the viewport and the hidden measure row their widths.
    const clientWidth = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(viewportWidth)
    const scrollWidth = vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockReturnValue(labelsWidth)
    const container = document.createElement('div')
    document.body.appendChild(container)
    const root = createRoot(container)
    act(() => {
      root.render(
        <TooltipProvider>
          <LabelPicker
            workspaceId="ws-1"
            selectedLabelIds={tableLabels.map((label) => label.id)}
            labels={tableLabels}
            onChange={() => {}}
            singleLine
          />
        </TooltipProvider>,
      )
    })
    const viewport = container.querySelector('[data-slot="label-picker-viewport"]') as HTMLElement
    const cleanup = () => {
      act(() => root.unmount())
      container.remove()
      clientWidth.mockRestore()
      scrollWidth.mockRestore()
    }
    return { container, viewport, cleanup }
  }

  it('shows label chips in a table cell when they fit', () => {
    const { container, viewport, cleanup } = renderTableLabels(300, 200)
    expect(viewport.querySelectorAll(':scope > div:not([aria-hidden]) [data-tag-chip]')).toHaveLength(3)
    expect(container.querySelector('[aria-label="Frontend, Customer request, High confidence"]')).toBeNull()
    expect(Array.from(container.querySelectorAll('button')).some((button) => button.textContent?.trim() === 'Add')).toBe(true)
    cleanup()
  })

  it('collapses to colour dots when the labels do not fit', () => {
    const { container, viewport, cleanup } = renderTableLabels(80, 200)
    expect(container.querySelector('[aria-label="Frontend, Customer request, High confidence"]')).toBeTruthy()
    expect(viewport.querySelectorAll(':scope > div:not([aria-hidden]) [data-tag-chip]')).toHaveLength(0)
    expect(Array.from(container.querySelectorAll('button')).some((button) => button.textContent?.trim() === 'Add')).toBe(true)
    cleanup()
  })
})
