// @vitest-environment jsdom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { JSONContent } from '@tiptap/react'

type MockEditorBundle = ReturnType<typeof createMockEditor>

const testState = vi.hoisted(() => ({
  editorBundle: null as MockEditorBundle | null,
  editorOptions: null as Record<string, any> | null,
  uploadEditorImage: vi.fn(),
  importExternalImage: vi.fn(),
  slashMenuGetState: vi.fn(() => null),
}))

function createChain() {
  const chain = {
    focus: vi.fn(() => chain),
    setTextSelection: vi.fn(() => chain),
    clearNodes: vi.fn(() => chain),
    setResizableImage: vi.fn(() => chain),
    setVideoEmbed: vi.fn(() => chain),
    setEntityEmbed: vi.fn(() => chain),
    setCitationBlock: vi.fn(() => chain),
    unsetLink: vi.fn(() => chain),
    run: vi.fn(() => true),
  }

  return chain
}

function createMockEditor() {
  let currentJson: Record<string, any> = { type: 'doc', content: [{ type: 'paragraph' }] }
  const chain = createChain()
  const doc = {
    descendants: vi.fn(),
    nodeAt: vi.fn(() => null),
    nodesBetween: vi.fn(),
    resolve: vi.fn(() => ({ marks: () => [] })),
    content: { size: 4 },
  }
  const tr = {
    setNodeMarkup: vi.fn(() => tr),
  }
  const editor = {
    state: {
      selection: {
        from: 1,
        to: 1,
        empty: true,
        $from: {
          parent: {
            isTextblock: true,
            textBetween: vi.fn(() => ''),
          },
          parentOffset: 0,
        },
      },
      doc,
      tr,
    },
    view: {
      dispatch: vi.fn(),
      coordsAtPos: vi.fn(() => ({ top: 0, bottom: 0, left: 0 })),
    },
    commands: {
      setContent: vi.fn(),
      focus: vi.fn(),
    },
    schema: {
      nodeFromJSON: vi.fn(() => ({ check: vi.fn() })),
    },
    chain: vi.fn(() => chain),
    getJSON: vi.fn(() => currentJson),
    getHTML: vi.fn(() => '<p>Doc</p>'),
    storage: {
      markdown: {
        getMarkdown: vi.fn(() => '# Doc'),
      },
    },
    setEditable: vi.fn(),
    isActive: vi.fn(() => false),
    isFocused: false,
    getAttributes: vi.fn(() => ({})),
    on: vi.fn(),
    off: vi.fn(),
  }

  return {
    editor,
    doc,
    setCurrentJson: (json: Record<string, any>) => {
      currentJson = json
    },
  }
}

vi.mock('@tiptap/react', () => ({
  useEditor: (options: Record<string, any>) => {
    testState.editorOptions = options
    return testState.editorBundle?.editor ?? null
  },
  EditorContent: () => <div data-testid="editor-content" />,
}))

vi.mock('@tiptap/starter-kit', () => ({
  default: {
    configure: () => ({}),
  },
}))

vi.mock('@tiptap/extension-placeholder', () => ({
  default: {
    configure: () => ({}),
  },
}))

vi.mock('tiptap-markdown', () => ({
  Markdown: {
    configure: () => ({}),
  },
}))

vi.mock('@tiptap/extension-underline', () => ({ default: {} }))
vi.mock('@tiptap/extension-subscript', () => ({ default: {} }))
vi.mock('@tiptap/extension-superscript', () => ({ default: {} }))
vi.mock('@tiptap/extension-table', () => ({ Table: { configure: () => ({}) } }))
vi.mock('@tiptap/extension-table-row', () => ({ TableRow: {} }))
vi.mock('@tiptap/extension-table-header', () => ({ TableHeader: {} }))
vi.mock('@tiptap/extension-table-cell', () => ({ TableCell: {} }))
vi.mock('@tiptap/extension-task-list', () => ({ TaskList: {} }))

vi.mock('@/components/ui/resizable-image-extension', () => ({
  ResizableImageExtension: { configure: () => ({}) },
}))

vi.mock('../SlashMenuExtension', () => ({
  SlashMenuExtension: {},
  slashMenuPluginKey: {
    getState: (...args: unknown[]) => testState.slashMenuGetState(...args),
  },
}))

vi.mock('../CalloutExtension', () => ({ CalloutExtension: {} }))
vi.mock('../VideoEmbedExtension', () => ({ VideoEmbedExtension: {} }))
vi.mock('../ArtifactVideoExtension', () => ({ ArtifactVideoExtension: { configure: () => ({}) } }))
vi.mock('../HtmlBlockExtension', () => ({ HtmlBlockExtension: {} }))
vi.mock('@/components/editor/CodeBlockExtension', () => ({ CodeBlockExtension: {} }))
vi.mock('../ExcalidrawExtension', () => ({ ExcalidrawExtension: { configure: () => ({}) } }))
vi.mock('../AISectionExtension', () => ({ AISectionExtension: { configure: () => ({}) } }))
vi.mock('../CitationBlockExtension', () => ({ CitationBlockExtension: { configure: () => ({}) } }))
vi.mock('../EntityEmbedExtension', () => ({ EntityEmbedExtension: { configure: () => ({}) } }))
vi.mock('../SavedViewEmbedExtension', () => ({ SavedViewEmbedExtension: { configure: () => ({}) } }))
vi.mock('../DocsTaskItemExtension', () => ({ DocsTaskItemExtension: {} }))
vi.mock('../TaskItemMetadataToolbar', () => ({ TaskItemMetadataToolbar: () => null }))
vi.mock('../ToggleSectionExtension', () => ({ ToggleSectionExtension: {} }))
vi.mock('../FileAttachmentExtension', () => ({ FileAttachmentExtension: {} }))
vi.mock('../TableOfContentsExtension', () => ({ TableOfContentsExtension: {} }))
vi.mock('../RichEmbedExtension', () => ({ RichEmbedExtension: {} }))
vi.mock('../SearchReplaceExtension', () => ({ SearchReplaceExtension: {} }))
vi.mock('../SearchReplaceBar', () => ({ SearchReplaceBar: () => null }))
vi.mock('../EmojiPickerPopover', () => ({ EmojiPickerPopover: () => null }))
vi.mock('../InsertVideoDialog', () => ({ InsertVideoDialog: () => null }))
vi.mock('../InsertEmbedDialog', () => ({ InsertEmbedDialog: () => null }))
vi.mock('../EntityEmbedDialog', () => ({ EntityEmbedDialog: () => null }))
vi.mock('../TableControls', () => ({ TableControls: () => null }))
vi.mock('../BlockGapInserter', () => ({ BlockGapInserter: () => null }))
vi.mock('../SlashMenu', () => ({ SlashMenu: () => null }))
vi.mock('../DocsAISelectionMenu', () => ({ DocsAISelectionMenu: () => null }))

vi.mock('@/hooks/useEditorImageUpload', () => ({
  uploadEditorImage: (...args: unknown[]) => testState.uploadEditorImage(...args),
}))

vi.mock('@/lib/services/docsService', () => ({
  docsService: {
    importExternalImage: (...args: unknown[]) => testState.importExternalImage(...args),
  },
}))

vi.mock('sonner', () => ({
  toast: {
    success: vi.fn(),
    error: vi.fn(),
    info: vi.fn(),
  },
}))

vi.mock('@/components/ui/quick-tooltip', () => ({
  QuickTooltip: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}))

vi.mock('@/components/ui/dropdown-menu', () => ({
  DropdownMenu: ({ children }: { children: React.ReactNode }) => <>{children}</>,
  DropdownMenuContent: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  DropdownMenuItem: ({
    children,
    onSelect,
  }: {
    children: React.ReactNode
    onSelect?: () => void
  }) => <button type="button" onClick={onSelect}>{children}</button>,
  DropdownMenuSeparator: () => <div />,
  DropdownMenuTrigger: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}))

vi.mock('@/components/ui/dialog', () => ({
  Dialog: ({ children }: { children: React.ReactNode }) => <>{children}</>,
  DialogContent: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  DialogDescription: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  DialogFooter: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  DialogHeader: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  DialogTitle: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
}))

vi.mock('@/components/ui/button', () => ({
  Button: ({
    children,
    onClick,
    disabled,
    className,
    type = 'button',
  }: {
    children: React.ReactNode
    onClick?: () => void
    disabled?: boolean
    className?: string
    type?: 'button' | 'submit' | 'reset'
  }) => (
    <button type={type} onClick={onClick} disabled={disabled} className={className}>
      {children}
    </button>
  ),
}))

vi.mock('@/lib/icons', () => {
  const Icon = () => null
  return {
    AlertCircleIcon: Icon,
    TextBoldIcon: Icon,
    Tick01Icon: Icon,
    ArrowDown01Icon: Icon,
    SourceCodeIcon: Icon,
    Copy01Icon: Icon,
    LinkSquare01Icon: Icon,
    FileDownIcon: Icon,
    FileUpIcon: Icon,
    Heading02Icon: Icon,
    Heading03Icon: Icon,
    Heading04Icon: Icon,
    TextItalicIcon: Icon,
    Link01Icon: Icon,
    Menu01Icon: Icon,
    CheckListIcon: Icon,
    Loading01Icon: Icon,
    QuoteDownIcon: Icon,
    TextUnderlineIcon: Icon,
    Cancel01Icon: Icon,
    AiMagicIcon: Icon,
    BookOpen01Icon: Icon,
    FolderKanbanIcon: Icon,
    Message01Icon: Icon,
    Search01Icon: Icon,
  }
})

import { DocsEditor } from '../DocsEditor'
import { prepareAppRefresh } from '@/lib/appLoadRecovery'

vi.mock('@tanstack/react-router', () => ({ useRouter: () => null }));

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

describe('DocsEditor', () => {
  let container: HTMLDivElement
  let root: Root

  async function markEditorReady() {
    await act(async () => {
      const originalRequestAnimationFrame = window.requestAnimationFrame
      window.requestAnimationFrame = ((callback: FrameRequestCallback) => {
        callback(0)
        return 0
      }) as typeof window.requestAnimationFrame
      testState.editorOptions?.onCreate?.({ editor: testState.editorBundle?.editor })
      window.requestAnimationFrame = originalRequestAnimationFrame
    })
  }

  beforeEach(() => {
    vi.useFakeTimers()
    testState.editorBundle = createMockEditor()
    testState.editorOptions = null
    testState.uploadEditorImage.mockReset()
    testState.importExternalImage.mockReset()
    testState.importExternalImage.mockResolvedValue({ data: { url: 'https://cdn.helpin.ai/imported.png' }, error: null })
    testState.slashMenuGetState.mockReset()
    testState.slashMenuGetState.mockReturnValue(null)
    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)
  })

  afterEach(() => {
    act(() => {
      root.unmount()
    })
    container.remove()
    vi.runOnlyPendingTimers()
    vi.useRealTimers()
  })

  it('anchors Text format outside the toolbar layout and keeps it open when interacting with the menu', async () => {
    await act(async () => root.render(<DocsEditor onSave={vi.fn()} />))
    await markEditorReady()
    const editor = testState.editorBundle!.editor
    editor.state.selection = { ...editor.state.selection, from: 1, to: 3, empty: false }
    const rect = { left: 200, right: 400, top: 200, bottom: 225, width: 200, height: 25 }
    const range = { getBoundingClientRect: () => rect, cloneRange: () => range }
    const selectionSpy = vi.spyOn(window, 'getSelection').mockReturnValue({ rangeCount: 1, getRangeAt: () => range } as unknown as Selection)
    try {
      const update = editor.on.mock.calls.find(([event]) => event === 'selectionUpdate')?.[1]
      await act(async () => update?.())
      const trigger = Array.from(container.querySelectorAll('button')).find(button => button.textContent?.includes('Text format'))
      expect(trigger).toBeTruthy()
      await act(async () => trigger!.click())
      const menu = document.querySelector('[data-slot="popover-content"]')
      expect(menu?.textContent).toContain('Blockquote')
      expect(container.contains(menu)).toBe(false)
      expect(menu?.getAttribute('data-align')).toBe('end')
      await act(async () => menu!.dispatchEvent(new MouseEvent('mousedown', { bubbles: true })))
      expect(document.querySelector('[data-slot="popover-content"]')).not.toBeNull()
      await act(async () => document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })))
      expect(document.querySelector('[data-slot="popover-content"]')).toBeNull()
      await act(async () => trigger!.click())
      const normal = Array.from(document.querySelectorAll('[data-slot="popover-content"] button')).find(button => button.textContent === 'Normal')
      await act(async () => (normal as HTMLButtonElement).click())
      expect(editor.chain().clearNodes).toHaveBeenCalledOnce()
      expect(document.querySelector('[data-slot="popover-content"]')).toBeNull()
    } finally {
      selectionSpy.mockRestore()
    }
  })

  it('blocks release refresh until the latest edit has finished saving, including edits queued behind an earlier save', async () => {
    const saves: Array<() => void> = []
    const onSave = vi.fn(() => new Promise<void>(resolve => saves.push(resolve)))
    const onSaveStatusChange = vi.fn()
    await act(async () => root.render(
      <DocsEditor onSave={onSave} onSaveStatusChange={onSaveStatusChange} autoSaveMs={25} />,
    ))
    await markEditorReady()
    expect(prepareAppRefresh()).toBeNull()
    const edit = async (text: string) => {
      testState.editorBundle?.setCurrentJson({ type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text }] }] })
      await act(async () => testState.editorOptions?.onUpdate?.({ editor: testState.editorBundle?.editor }))
    }
    await edit('First edit')
    expect(prepareAppRefresh()).toContain('document')
    await act(async () => { vi.advanceTimersByTime(25) })
    expect(onSaveStatusChange).toHaveBeenLastCalledWith('saving', null)
    await edit('Latest edit')
    await act(async () => saves[0]())
    // Both refresh and proposal approval stay blocked during the next debounce.
    expect(onSaveStatusChange).toHaveBeenLastCalledWith('unsaved', expect.any(Date))
    expect(prepareAppRefresh()).toContain('document')
    await act(async () => { vi.advanceTimersByTime(25) })
    await act(async () => saves[1]())
    expect(onSaveStatusChange).toHaveBeenLastCalledWith('saved', expect.any(Date))
    expect(prepareAppRefresh()).toBeNull()
  })

  it('keeps refresh blocked after a failed document save', async () => {
    const onSave = vi.fn().mockResolvedValueOnce(undefined).mockRejectedValue(new Error('Offline'))
    await act(async () => root.render(<DocsEditor onSave={onSave} autoSaveMs={25} />))
    await markEditorReady()
    testState.editorBundle?.setCurrentJson({ type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'Saved edit' }] }] })
    await act(async () => {
      testState.editorOptions?.onUpdate?.({ editor: testState.editorBundle?.editor })
      vi.advanceTimersByTime(25)
    })
    expect(prepareAppRefresh()).toBeNull()
    testState.editorBundle?.setCurrentJson({ type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'Unsent edit' }] }] })
    await act(async () => {
      testState.editorOptions?.onUpdate?.({ editor: testState.editorBundle?.editor })
      vi.advanceTimersByTime(25)
    })
    expect(prepareAppRefresh()).toContain('document')
    await act(async () => { vi.advanceTimersByTime(5000) })
    expect(prepareAppRefresh()).toContain('document')
  })

  it('can suppress the editor title when page chrome owns it', async () => {
    await act(async () => {
      root.render(
        <DocsEditor
          title="Header-owned title"
          showTitle={false}
          onSave={vi.fn().mockResolvedValue(undefined)}
        />,
      )
    })

    expect(container.textContent).not.toContain('Header-owned title')
    expect(container.querySelector('[data-docs-title-row]')).toBeNull()
  })

  it('edits the document title above the body and preserves title keyboard actions', async () => {
    const onTitleChange = vi.fn()
    const onTitleCancel = vi.fn()
    await act(async () => root.render(<DocsEditor title="Original document" onTitleChange={onTitleChange}
      onTitleCancel={onTitleCancel} onSave={vi.fn().mockResolvedValue(undefined)} />))
    const title = container.querySelector<HTMLTextAreaElement>('[data-docs-title-row] textarea')!
    expect(title.getAttribute('aria-label')).toBe('Document title')
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!.call(title, 'Updated document')
      title.dispatchEvent(new Event('input', { bubbles: true }))
    })
    expect(onTitleChange).toHaveBeenCalledWith('Updated document')
    await act(async () => title.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true })))
    expect(testState.editorBundle?.editor.commands.focus).toHaveBeenCalledWith('start')
    await act(async () => title.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })))
    expect(onTitleCancel).toHaveBeenCalledOnce()
  })

  it('supports the standard max-w-7xl document canvas used by detail pages', async () => {
    await act(async () => {
      root.render(
        <DocsEditor
          contentWidth="standard"
          onSave={vi.fn().mockResolvedValue(undefined)}
        />,
      )
    })

    expect(container.querySelector('.docs-editor-wrapper')?.classList.contains('docs-editor-standard-width')).toBe(true)
    expect(container.querySelector('.docs-editor-content-frame')).toBeTruthy()
  })

  it('uses the 4xl canvas for external-space documents with the standard editor scroller', async () => {
    await act(async () => {
      root.render(<DocsEditor contentWidth="external" pageScrollOnMobile onSave={vi.fn().mockResolvedValue(undefined)} />)
    })
    const wrapper = container.querySelector('.docs-editor-wrapper')!
    expect(wrapper.classList.contains('docs-editor-external-width')).toBe(true)
    expect(wrapper.className).toContain('lg:overflow-y-auto')
    expect(wrapper.parentElement?.className).toContain('lg:overflow-hidden')
  })

  it('skips redundant autosave and manual save when content matches the last saved snapshot', async () => {
    const initialContent = { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'alpha' }] }] }
    const changedContent = { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'beta' }] }] }
    const onSave = vi.fn().mockResolvedValue(undefined)

    testState.editorBundle?.setCurrentJson(initialContent)

    await act(async () => {
      root.render(
        <DocsEditor
          initialContent={initialContent}
          onSave={onSave}
          autoSaveMs={25}
        />,
      )
    })
    await markEditorReady()

    await act(async () => {
      testState.editorOptions?.onUpdate?.({ editor: testState.editorBundle?.editor })
      vi.advanceTimersByTime(25)
    })

    expect(onSave).not.toHaveBeenCalled()

    testState.editorBundle?.setCurrentJson(changedContent)

    await act(async () => {
      testState.editorOptions?.onUpdate?.({ editor: testState.editorBundle?.editor })
      vi.advanceTimersByTime(25)
    })

    expect(onSave).toHaveBeenCalledTimes(1)
    expect(onSave).toHaveBeenCalledWith(changedContent)

    await act(async () => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 's', metaKey: true, bubbles: true }))
    })

    expect(onSave).toHaveBeenCalledTimes(1)
  })

  it('does not replace newer local edits with an acknowledgement of an older save', async () => {
    const initialContent = { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'alpha beta gamma' }] }] }
    const submittedContent = { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'alpha beta' }] }] }
    const acknowledgedContent = { content: [{ content: [{ text: 'alpha beta', type: 'text' }], type: 'paragraph' }], type: 'doc' }
    const newerLocalContent = { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'alpha' }] }] }
    let resolveSave: (() => void) | undefined
    const onSave = vi.fn(() => new Promise<void>((resolve) => { resolveSave = resolve }))

    testState.editorBundle?.setCurrentJson(initialContent)
    await act(async () => {
      root.render(<DocsEditor initialContent={initialContent} onSave={onSave} autoSaveMs={25} />)
    })
    await markEditorReady()

    testState.editorBundle?.setCurrentJson(submittedContent)
    await act(async () => {
      testState.editorOptions?.onUpdate?.({ editor: testState.editorBundle?.editor })
      vi.advanceTimersByTime(25)
    })
    expect(onSave).toHaveBeenCalledWith(submittedContent)

    testState.editorBundle?.setCurrentJson(newerLocalContent)
    await act(async () => {
      testState.editorOptions?.onUpdate?.({ editor: testState.editorBundle?.editor })
      root.render(<DocsEditor initialContent={acknowledgedContent} onSave={onSave} autoSaveMs={25} />)
    })

    expect(testState.editorBundle?.editor.commands.setContent).not.toHaveBeenCalled()

    await act(async () => resolveSave?.())
    await act(async () => vi.advanceTimersByTime(25))

    expect(onSave).toHaveBeenNthCalledWith(2, newerLocalContent)
    await act(async () => resolveSave?.())
  })

  it('keeps saving newer edits when the server assigns a block ID to the previous edit', async () => {
    const initial = { type: 'doc', content: [] }
    const paragraph = { type: 'paragraph', content: [{ type: 'text', text: 'First edit' }] }
    const submitted = { type: 'doc', content: [paragraph] }
    const saved = { type: 'doc', content: [{ ...paragraph, attrs: { blockId: 'new-id' } }] }
    const latest = { type: 'doc', content: [paragraph, { type: 'paragraph' }] }
    let finishSave: () => void
    const onSave = vi.fn().mockImplementationOnce(() => new Promise(resolve => {
      finishSave = () => resolve(saved)
    })).mockResolvedValue(undefined)
    const render = (initialContent: JSONContent) => (
      root.render(<DocsEditor initialContent={initialContent} onSave={onSave} autoSaveMs={25} />)
    )
    testState.editorBundle?.setCurrentJson(initial)
    await act(async () => render(initial))
    await markEditorReady()
    testState.editorBundle?.setCurrentJson(submitted)
    await act(async () => {
      testState.editorOptions?.onUpdate?.({ editor: testState.editorBundle?.editor })
      vi.advanceTimersByTime(25)
    })
    testState.editorBundle?.setCurrentJson(latest)
    await act(async () => testState.editorOptions?.onUpdate?.({ editor: testState.editorBundle?.editor }))
    await act(async () => finishSave())
    await act(async () => render(saved))
    expect(container.querySelector('[role="alert"]')).toBeNull()
    expect(testState.editorBundle?.editor.commands.setContent).not.toHaveBeenCalled()
    await act(async () => { vi.advanceTimersByTime(25) })
    expect(onSave).toHaveBeenNthCalledWith(2, latest)
  })

  it('still applies incoming content that was not submitted by this editor', async () => {
    const initialContent = { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'initial' }] }] }
    const localContent = { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'local' }] }] }
    const externalContent = { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'restored version' }] }] }
    const onSave = vi.fn().mockResolvedValue(undefined)

    testState.editorBundle?.setCurrentJson(initialContent)
    await act(async () => {
      root.render(<DocsEditor initialContent={initialContent} onSave={onSave} />)
    })
    await markEditorReady()

    testState.editorBundle?.setCurrentJson(localContent)
    await act(async () => {
      root.render(<DocsEditor initialContent={externalContent} onSave={onSave} />)
    })

    expect(testState.editorBundle?.editor.commands.setContent).toHaveBeenCalledWith(externalContent)
  })

  it('does not scan the document for imported images on ordinary editor updates', async () => {
    const onSave = vi.fn().mockResolvedValue(undefined)
    const content = { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'steady' }] }] }

    testState.editorBundle?.setCurrentJson(content)

    await act(async () => {
      root.render(
        <DocsEditor
          initialContent={content}
          onSave={onSave}
          autoSaveMs={25}
          uploadConfig={{ workspaceId: 'ws_1', entityType: 'editor_upload', entityId: 'doc_1' }}
        />,
      )
    })
    await markEditorReady()

    await act(async () => {
      testState.editorOptions?.onUpdate?.({ editor: testState.editorBundle?.editor })
    })

    expect(testState.editorBundle?.doc.descendants).not.toHaveBeenCalled()
  })

  it('queues imported-image persistence only when pasted HTML contains images', async () => {
    const onSave = vi.fn().mockResolvedValue(undefined)
    const content = { type: 'doc', content: [{ type: 'paragraph' }] }

    testState.editorBundle?.setCurrentJson(content)

    await act(async () => {
      root.render(
        <DocsEditor
          initialContent={content}
          onSave={onSave}
          uploadConfig={{ workspaceId: 'ws_1', entityType: 'editor_upload', entityId: 'doc_1' }}
        />,
      )
    })
    await markEditorReady()

    const plainPaste = {
      clipboardData: {
        items: [],
        getData: vi.fn((type: string) => (type === 'text/html' ? '<p>plain</p>' : '')),
      },
    } as unknown as ClipboardEvent

    await act(async () => {
      testState.editorOptions?.editorProps?.handlePaste?.(null, plainPaste)
      vi.runAllTimers()
    })

    expect(testState.editorBundle?.doc.descendants).not.toHaveBeenCalled()

    const embeddedImagePaste = {
      clipboardData: {
        items: [],
        getData: vi.fn((type: string) =>
          type === 'text/html' ? '<img src="https://cdn.example.com/shot.png" />' : ''),
      },
    } as unknown as ClipboardEvent

    testState.editorBundle?.doc.descendants.mockImplementation((visitor: (node: any, pos: number) => void) => {
      visitor({
        type: { name: 'resizableImage' },
        attrs: { src: 'https://cdn.example.com/shot.png', attachmentId: '', title: null },
      }, 5)
    })
    testState.editorBundle?.doc.nodeAt.mockReturnValue({
      attrs: { src: 'https://cdn.example.com/shot.png', attachmentId: '', title: 'imported-1' },
    })

    await act(async () => {
      testState.editorOptions?.editorProps?.handlePaste?.(null, embeddedImagePaste)
      vi.runAllTimers()
    })

    expect(testState.editorBundle?.doc.descendants).toHaveBeenCalled()
    expect(testState.importExternalImage).toHaveBeenCalledWith('ws_1', 'https://cdn.example.com/shot.png')
  })

  it('offers a one-click repair and validates before replacing invalid content', async () => {
    const invalidContent = {
      type: 'doc',
      content: [{
        type: 'orderedList',
        content: [{ type: 'paragraph', content: [{ type: 'text', text: 'Step' }] }],
      }],
    }
    const onRepairInvalidContent = vi.fn().mockResolvedValue(undefined)

    await act(async () => {
      root.render(
        <DocsEditor
          initialContent={invalidContent}
          onSave={vi.fn().mockResolvedValue(undefined)}
          onRepairInvalidContent={onRepairInvalidContent}
        />,
      )
    })

    await act(async () => {
      testState.editorOptions?.onContentError?.({ error: new Error('Invalid JSON content') })
    })

    const repairButton = [...container.querySelectorAll('button')]
      .find((button) => button.textContent?.includes('Repair document'))
    expect(repairButton).toBeTruthy()

    await act(async () => {
      repairButton?.dispatchEvent(new MouseEvent('click', { bubbles: true }))
    })

    const repaired = onRepairInvalidContent.mock.calls[0]?.[0]
    expect(repaired.content[0].content[0].type).toBe('listItem')
    expect(testState.editorBundle?.editor.schema.nodeFromJSON).toHaveBeenCalledWith(repaired)
    expect(testState.editorBundle?.editor.commands.setContent).toHaveBeenCalledWith(repaired, {
      emitUpdate: false,
      errorOnInvalidContent: true,
    })
    expect(container.textContent).not.toContain('This document could not be loaded correctly.')
  })

  it('preserves a pending edit when an applied insert arrives before autosave', async () => {
    const doc = (...lines: string[]) => ({
      type: 'doc',
      content: lines.map((text) => ({ type: 'paragraph', content: [{ type: 'text', text }] })),
    })
    const initial = doc('Anchor', 'Old note')
    const local = doc('Anchor', 'Edited note')
    const applied = doc('Anchor', 'Proposed step', 'Old note')
    const onSave = vi.fn().mockResolvedValue(undefined)

    testState.editorBundle?.setCurrentJson(initial)
    await act(async () => root.render(<DocsEditor initialContent={initial} onSave={onSave} />))
    await markEditorReady()
    testState.editorBundle?.setCurrentJson(local)
    await act(async () => testState.editorOptions?.onUpdate?.({ editor: testState.editorBundle?.editor }))
    await act(async () => { vi.advanceTimersByTime(250) })
    expect(prepareAppRefresh()).toContain('document')

    await act(async () => root.render(<DocsEditor initialContent={applied} onSave={onSave} />))
    await act(async () => { vi.advanceTimersByTime(3000) })
    const editor = testState.editorBundle!.editor
    expect(editor.commands.setContent).not.toHaveBeenCalled()
    expect(editor.getJSON()).toEqual(local)
    expect(editor.setEditable).toHaveBeenLastCalledWith(false, false)
    expect(onSave).not.toHaveBeenCalled()
    expect(prepareAppRefresh()).toContain('document')
    const alert = container.querySelector('[role="alert"]')
    expect(alert?.textContent).toContain('Copy your edits')

    await act(async () => alert!.querySelector('button')!.click())
    expect(editor.commands.setContent).toHaveBeenCalledWith(applied)
    expect(editor.setEditable).toHaveBeenLastCalledWith(true, false)
    expect(prepareAppRefresh()).toBeNull()
    expect(onSave).not.toHaveBeenCalled()
  })
})
