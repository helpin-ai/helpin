// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import type { Editor } from '@tiptap/core'
import { TooltipProvider } from '@/components/ui/tooltip'
import { TiptapEditor } from '@/components/ui/tiptap-editor'
import { TaskDescriptionContent } from '../TaskDescriptionContent'

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true })

describe('task description display', () => {
  let container: HTMLDivElement
  let root: ReturnType<typeof createRoot>
  const onHtmlChange = vi.fn()

  beforeEach(() => {
    container = document.createElement('div')
    root = createRoot(container)
    onHtmlChange.mockClear()
  })

  afterEach(() => act(() => root.unmount()))

  function render(content: string) {
    act(() => root.render(<TaskDescriptionContent content={content} variant="pm" onHtmlChange={onHtmlChange}
      teams={[{ id: 'team-1', handle: 'engineering', name: 'Engineering' }]} />))
  }

  it('renders the stored Markdown on first view and when reopened with the same value', () => {
    const source = 'Summary\n\n**Next steps**\n\n- Ask @engineering\n- Check `<code>`\n\n[Reference](https://example.com)'
    render(source)
    expect(container.querySelector('p')?.textContent).toBe('Summary')
    expect(container.querySelector('strong')?.textContent).toBe('Next steps')
    expect(container.querySelectorAll('li')).toHaveLength(2)
    expect(container.querySelector('li [data-mention-type="team"]')).toBeTruthy()
    expect(container.querySelector('code')?.textContent).toBe('<code>')
    expect(container.querySelector('a')?.href).toBe('https://example.com/')
    expect(onHtmlChange).not.toHaveBeenCalled()

    act(() => root.render(<TooltipProvider><TiptapEditor content={source} onChange={onHtmlChange} contentVariant="pm" /></TooltipProvider>))
    expect(container.querySelector('[contenteditable] strong')?.textContent).toBe('Next steps')
    render(source)
    expect(container.querySelector('strong')?.textContent).toBe('Next steps')
    expect(container.querySelectorAll('li')).toHaveLength(2)
  })

  it('displays the editor HTML after an actual change', () => {
    const ready = vi.fn<(editor: Editor | null) => void>()
    act(() => root.render(<TooltipProvider>
      <TiptapEditor content="**Summary**" onChange={onHtmlChange} onEditorReady={ready} contentVariant="pm" />
    </TooltipProvider>))
    const editor = ready.mock.lastCall?.[0]
    expect(editor).toBeTruthy()
    act(() => { editor!.commands.insertContentAt('Summary'.length + 1, ' updated') })
    const saved = onHtmlChange.mock.lastCall?.[0]
    expect(saved).toContain('<strong>')
    render(saved)
    expect(container.textContent).toBe('Summary updated')
    expect(container.querySelector('strong')?.textContent).toContain('Summary')
  })

  it('hides generation metadata before Markdown', () => {
    render('<!-- metadata -->\n\n## Summary')
    expect(container.textContent?.trim()).toBe('Summary')
    expect(container.querySelector('h2')).toBeTruthy()
  })

  it('preserves rich HTML, original attachment data, and checkbox updates', () => {
    const source = '<!-- metadata --><p>Literal **text**</p><p><img data-attachment-id="image-1" src="/old"></p><input type="checkbox">'
    render(source)
    expect(container.querySelector('p')?.textContent).toBe('Literal **text**')
    expect(container.querySelector('img')?.src).toContain('/pm/attachments/image-1/content')
    expect(onHtmlChange).not.toHaveBeenCalled()
    act(() => container.querySelector('input')!.click())
    expect(onHtmlChange).toHaveBeenCalledExactlyOnceWith(source.replace('<input type="checkbox">', '<input type="checkbox" checked="checked">'))
  })

  it('preserves HTML fragments that start with text', () => {
    render('Contact <strong>@engineering</strong> for **details**')
    expect(container.querySelector('strong [data-mention-type="team"]')).toBeTruthy()
    expect(container.textContent).toContain('**details**')
  })
})
