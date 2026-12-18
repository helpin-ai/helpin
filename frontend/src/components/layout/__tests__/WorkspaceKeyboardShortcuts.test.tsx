// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { describe, expect, it } from 'vitest'
import { SUPPORT_SHORTCUTS, supportShortcutLabel } from '@/lib/supportShortcuts'
import { WorkspaceKeyboardShortcuts } from '../WorkspaceKeyboardShortcuts'
import { workspaceShortcutSections } from '../workspaceShortcuts'

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true })

describe('workspace keyboard shortcuts', () => {
  it('shows only available modules and uses the inbox bindings on both platforms', () => {
    for (const mac of [true, false]) {
      const sections = workspaceShortcutSections({ modules: ['support', 'docs'] }, mac)
      const inbox = sections.filter(section => section.group === 'support').flatMap(section => section.rows)
      for (const shortcut of SUPPORT_SHORTCUTS) {
        expect(inbox).toContainEqual([shortcut.label, supportShortcutLabel(shortcut.action, mac)])
      }
      expect(sections.flatMap(section => section.rows)).toContainEqual(['Toggle Markdown source', mac ? '⌘⇧M' : 'Ctrl+Shift+M'])
      expect(sections.map(section => section.group)).toEqual(['workspace', 'support', 'docs'])
    }
  })

  it('opens from a workspace without Support and leaves text, menus, and dialogs alone', () => {
    const host = document.createElement('div')
    document.body.appendChild(host)
    const root = createRoot(host)
    act(() => root.render(
      <WorkspaceKeyboardShortcuts modules={['docs', 'crm']} currentModule="docs" canUseAskAgents>
        <input />
        <div role="textbox" />
        <div contentEditable suppressContentEditableWarning><span>Writing</span></div>
        <div role="menu"><button>Action</button></div>
      </WorkspaceKeyboardShortcuts>,
    ))
    function press(target: Element, options: KeyboardEventInit = {}) {
      const event = new KeyboardEvent('keydown', { bubbles: true, cancelable: true, key: '?', shiftKey: true, ...options })
      act(() => { target.dispatchEvent(event) })
      return event.defaultPrevented
    }
    try {
      for (const field of host.querySelectorAll('input, [role="textbox"], span, button')) expect(press(field)).toBe(false)
      for (const extra of [{ repeat: true }, { isComposing: true }, { metaKey: true }, { ctrlKey: true }, { altKey: true }]) {
        expect(press(document.body, extra)).toBe(false)
      }
      expect(document.querySelector('[role="dialog"]')).toBeNull()
      expect(press(document.body)).toBe(true)
      const dialog = document.querySelector<HTMLElement>('[role="dialog"]')!
      expect(dialog.querySelector('[aria-pressed="true"]')?.textContent).toBe('Docs')
      expect(dialog.textContent).toContain('Toggle Markdown source')
      expect(dialog.querySelectorAll('dl')).toHaveLength(1)
      expect(dialog.querySelector('h3')).toBeNull()
      expect(dialog.textContent).toContain('Ask Agents')
      expect(dialog.textContent).not.toContain('Support')
      expect(press(dialog)).toBe(false)
    } finally {
      act(() => root.unmount())
      host.remove()
    }
    expect(press(document.body)).toBe(false)
  })
})
