// @vitest-environment jsdom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it } from 'vitest'

import { TagChip } from '../tag-chip'

;(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

let root: Root | null = null

function render(element: React.ReactElement) {
  const container = document.createElement('div')
  document.body.appendChild(container)
  root = createRoot(container)
  act(() => root!.render(element))
  return container.querySelector<HTMLElement>('[data-tag-chip]')!
}

afterEach(() => {
  act(() => root?.unmount())
  root = null
  document.body.innerHTML = ''
})

describe('TagChip', () => {
  it('tints by the tag colour, more strongly in dark mode', () => {
    const chip = render(<TagChip name="Billing" color="2563EB" />)
    expect(chip.style.getPropertyValue('--tag-color')).toBe('#2563eb')
    expect(chip.className).toContain('bg-[color-mix(in_srgb,var(--tag-color)_15%,transparent)]')
    expect(chip.className).toContain('dark:bg-[color-mix(in_srgb,var(--tag-color)_24%,transparent)]')
  })

  it('stays neutral without a colour', () => {
    const chip = render(<TagChip name="Plain" color="not-a-color" />)
    expect(chip.style.getPropertyValue('--tag-color')).toBe('')
    expect(chip.className).toContain('bg-muted')
  })

  it('keeps 11px text in the compact size and makes the dot optional', () => {
    const chip = render(<TagChip name="VIP" color="#16a34a" size="compact" showDot={false} />)
    expect(chip.className).toContain('h-[18px]')
    expect(chip.className).toContain('text-[11px]')
    expect(chip.querySelectorAll('span.rounded-full')).toHaveLength(0)
  })
})
