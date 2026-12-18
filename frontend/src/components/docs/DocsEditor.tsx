import { useUnsavedChangesGuard } from '@/hooks/useUnsavedChangesGuard'
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type RefObject } from 'react'
import { useEditor, EditorContent, type JSONContent } from '@tiptap/react'
import StarterKit from '@tiptap/starter-kit'
import Placeholder from '@tiptap/extension-placeholder'
import { Markdown } from 'tiptap-markdown'
import {
  AlertCircleIcon,
  Tick01Icon,
  ArrowDown01Icon,
  SourceCodeIcon,
  Copy01Icon,
  LinkSquare01Icon,
  Link01Icon,
  Menu01Icon,
  Loading01Icon,
  Cancel01Icon,
  Message01Icon,
} from '@/lib/icons'
import {
  CheckListIcon as ListOrderedIcon,
  FileDownIcon,
  FileUpIcon,
  Heading02Icon,
  Heading03Icon,
  Heading04Icon,
  QuoteDownIcon,
  TextBoldIcon,
  TextItalicIcon,
  TextUnderlineIcon,
} from '@/lib/icons'
import UnderlineExtension from '@tiptap/extension-underline'
import Subscript from '@tiptap/extension-subscript'
import Superscript from '@tiptap/extension-superscript'
import { Table } from '@tiptap/extension-table'
import { TableRow } from '@tiptap/extension-table-row'
import { TableHeader } from '@tiptap/extension-table-header'
import { TableCell } from '@tiptap/extension-table-cell'
import { TaskList } from '@tiptap/extension-task-list'
import { ResizableImageExtension } from '@/components/ui/resizable-image-extension'
import { SlashMenuExtension, slashMenuPluginKey } from './SlashMenuExtension'
import { BlockIdExtension } from './BlockIdExtension'
import { SlashMenu } from './SlashMenu'
import { CalloutExtension } from './CalloutExtension'
import { VideoEmbedExtension } from './VideoEmbedExtension'
import { ArtifactVideoExtension } from './ArtifactVideoExtension'
import { HtmlBlockExtension } from './HtmlBlockExtension'
import { ExcalidrawExtension } from './ExcalidrawExtension'
import { CodeBlockExtension } from '@/components/editor/CodeBlockExtension'
import { AISectionExtension } from './AISectionExtension'
import { CitationBlockExtension } from './CitationBlockExtension'
import { EntityEmbedExtension, type DocsEntityEmbedType, type EntityEmbedAttrs } from './EntityEmbedExtension'
import { EntityMentionExtension } from './EntityMentionExtension'
import { SavedViewEmbedExtension } from './SavedViewEmbedExtension'
import { CommentAnchorExtension, type DocsCommentDecorationAnchor } from './CommentAnchorExtension'
import { ProposalAnchorExtension } from './ProposalAnchorExtension'
import { DocsTaskItemExtension } from './DocsTaskItemExtension'
import { DocsAISelectionMenu } from './DocsAISelectionMenu'
import { docsToolbarPosition } from './docsToolbarPosition'
import { TaskItemMetadataToolbar } from './TaskItemMetadataToolbar'
import { ToggleSectionExtension } from './ToggleSectionExtension'
import { FileAttachmentExtension } from './FileAttachmentExtension'
import { TableOfContentsExtension } from './TableOfContentsExtension'
import { RichEmbedExtension } from './RichEmbedExtension'
import { SearchReplaceExtension } from './SearchReplaceExtension'
import { SearchReplaceBar } from './SearchReplaceBar'
import { EmojiPickerPopover } from './EmojiPickerPopover'
import { InsertVideoDialog } from './InsertVideoDialog'
import { InsertEmbedDialog } from './InsertEmbedDialog'
import { EntityEmbedDialog } from './EntityEmbedDialog'
import { TableControls } from './TableControls'
import { BlockGapInserter } from './BlockGapInserter'
import { BlockHoverHandle } from './BlockHoverHandle'
import GlobalDragHandle from 'tiptap-extension-global-drag-handle'
import { uploadEditorFile, uploadEditorImage, type EditorUploadConfig } from '@/hooks/useEditorImageUpload'
import { docsService } from '@/lib/services/docsService'
import { MentionHighlight } from '@/components/pm/mention-highlight'
import { MentionSuggestionsList } from '@/components/pm/MentionSuggestionsList'
import { getMemberMentionHandle, getMentionSuggestions, normalizeMentionHandle, type MentionableAgent, type MentionSuggestionItem } from '@/components/pm/mentionSuggestions'
import {
  entityMentionHref,
  parseEntityMentionQuery,
  searchDocsEntityItems,
  type DocsEntitySearchItem,
} from './entitySearch'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { richTextShortcutLabel } from '@/lib/keyboardShortcuts'
import { QuickTooltip } from '@/components/ui/quick-tooltip'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { SlugDisplay } from './SlugDisplay'
import { toast } from 'sonner'
import type { AssignableMember, WorkspaceTeam } from '@/lib/types'
import { repairTiptapDocument } from '@/lib/tiptapContentRepair'
import type { DocsExportFormat, DocsExportImageWarning } from '@/lib/docsExport'

// ── Toolbar button ──────────────────────────────────────────────────────────

function ToolbarButton({
  onClick,
  active,
  children,
  title,
}: {
  onClick: () => void
  active?: boolean
  children: React.ReactNode
  title: string
}) {
  return (
    <QuickTooltip label={title} side="bottom" shortcut={richTextShortcutLabel(title)}>
      <button
        aria-label={title}
        type="button"
        onMouseDown={(e) => {
          e.preventDefault() // prevent losing selection
          onClick()
        }}
        className={`rounded p-2 transition-colors ${
          active
            ? 'bg-accent text-foreground'
            : 'text-muted-foreground hover:bg-accent hover:text-foreground'
        }`}
      >
        {children}
      </button>
    </QuickTooltip>
  )
}

// ── Save status indicator ───────────────────────────────────────────────────

export type SaveStatus = 'idle' | 'saved' | 'saving' | 'unsaved'

export interface DocsEditingPresenceSignal {
  area: 'title' | 'body'
  section?: string
}

function stableJSONSnapshot(value: unknown): string {
  if (Array.isArray(value)) {
    return `[${value.map(stableJSONSnapshot).join(',')}]`
  }
  if (value && typeof value === 'object') {
    const entries = Object.entries(value as Record<string, unknown>)
      .sort(([left], [right]) => left.localeCompare(right))
    return `{${entries.map(([key, entry]) => `${JSON.stringify(key)}:${stableJSONSnapshot(entry)}`).join(',')}}`
  }
  return JSON.stringify(value) ?? 'undefined'
}

function formatLastSaved(date: Date): string {
  const seconds = Math.floor((Date.now() - date.getTime()) / 1000)
  if (seconds < 60) return 'a few seconds ago'
  const minutes = Math.floor(seconds / 60)
  if (minutes === 1) return '1 minute ago'
  if (minutes < 60) return `${minutes} minutes ago`
  const hours = Math.floor(minutes / 60)
  if (hours === 1) return '1 hour ago'
  return `${hours} hours ago`
}

export function SaveIndicator({ status, lastSavedAt }: { status: SaveStatus; lastSavedAt: Date | null }) {
  const [, setTick] = useState(0)

  // Re-render every 30s to update "last saved X ago"
  useEffect(() => {
    if (!lastSavedAt || status === 'saving') return
    const interval = setInterval(() => setTick((t) => t + 1), 30_000)
    return () => clearInterval(interval)
  }, [lastSavedAt, status])

  if (status === 'idle' && !lastSavedAt) return null

  switch (status) {
    case 'saving':
      return (
        <span className="flex items-center gap-1 text-[11px] text-muted-foreground">
          <Loading01Icon className="h-3 w-3 animate-spin" />
          Saving...
        </span>
      )
    case 'saved':
      return (
        <span className="flex items-center gap-1 text-[11px] text-green-600 dark:text-green-400">
          <Tick01Icon className="h-3 w-3" />
          Saved
        </span>
      )
    case 'unsaved':
      return (
        <span className="text-[11px] text-muted-foreground">Unsaved changes</span>
      )
    default:
      // idle but has lastSavedAt — show "Last saved X ago"
      if (lastSavedAt) {
        return (
          <span className="text-[11px] text-muted-foreground">
            Last saved {formatLastSaved(lastSavedAt)}
          </span>
        )
      }
      return null
  }
}

// ── Floating toolbar ────────────────────────────────────────────────────────

export interface DocsCommentAnchor {
  block_id?: string
  range?: Record<string, unknown>
  anchor_text?: string
}

export interface DocsCommentAnchorDecoration extends DocsCommentAnchor {
  id: string
}

function getSelectionCommentAnchor(editor: NonNullable<ReturnType<typeof useEditor>>): DocsCommentAnchor | null {
  const { from, to } = editor.state.selection
  const text = editor.state.doc.textBetween(from, to, ' ', ' ').trim()
  let blockId: string | undefined
  const $from = editor.state.doc.resolve(from)
  for (let depth = $from.depth; depth >= 0; depth -= 1) {
    const node = $from.node(depth)
    const candidate = typeof node.attrs?.blockId === 'string' ? node.attrs.blockId.trim() : ''
    if (candidate) {
      blockId = candidate
      break
    }
  }
  if (!blockId && !text) {
    return null
  }
  return {
    block_id: blockId,
    range: { from, to },
    anchor_text: text.slice(0, 240),
  }
}

function parseDelimitedPaste(text: string): JSONContent | null {
  const normalized = text.replace(/\r\n/g, '\n').replace(/\r/g, '\n').trim()
  if (!normalized || !normalized.includes('\n')) return null
  // Skip markdown-looking content (headings, lists, fences, blockquotes) so
  // pasted prose with commas isn't mis-detected as CSV.
  const lines = normalized.split('\n').map((l) => l.trim()).filter(Boolean)
  if (lines.some((l) => /^(#{1,6}\s|[-*+]\s|\d+\.\s|>\s|```|~~~)/.test(l))) return null

  const delimiter = normalized.includes('\t') ? '\t' : normalized.includes(',') ? ',' : null
  if (!delimiter) return null

  const rows = delimiter === '\t'
    ? normalized.split('\n').map((line) => line.split('\t'))
    : parseCSVRows(normalized)
  const cleaned = rows
    .map((row) => row.map((cell) => cell.trim()))
    .filter((row) => row.some(Boolean))
  if (cleaned.length < 2) return null
  const width = Math.max(...cleaned.map((row) => row.length))
  if (width < 2) return null
  const denseRows = cleaned.filter((row) => row.length > 1)
  if (denseRows.length < 2) return null
  // Require rectangular structure — every non-empty row must share the same
  // column count. Real CSV/TSV is consistent; prose with commas is not.
  const denseWidths = new Set(denseRows.map((r) => r.length))
  if (denseWidths.size !== 1) return null
  if (denseRows.length < cleaned.length) return null

  return {
    type: 'table',
    content: cleaned.map((row, rowIndex) => ({
      type: 'tableRow',
      content: Array.from({ length: width }, (_, index) => ({
        type: rowIndex === 0 ? 'tableHeader' : 'tableCell',
        content: [{
          type: 'paragraph',
          content: row[index] ? [{ type: 'text', text: row[index] }] : [],
        }],
      })),
    })),
  }
}

function parseCSVRows(text: string): string[][] {
  const rows: string[][] = []
  let row: string[] = []
  let cell = ''
  let quoted = false

  for (let i = 0; i < text.length; i += 1) {
    const char = text[i]
    const next = text[i + 1]
    if (char === '"' && quoted && next === '"') {
      cell += '"'
      i += 1
      continue
    }
    if (char === '"') {
      quoted = !quoted
      continue
    }
    if (char === ',' && !quoted) {
      row.push(cell)
      cell = ''
      continue
    }
    if (char === '\n' && !quoted) {
      row.push(cell)
      rows.push(row)
      row = []
      cell = ''
      continue
    }
    cell += char
  }

  row.push(cell)
  rows.push(row)
  return rows
}

function FloatingToolbar({ editor, containerRef, onCreateCommentAnchor, workspaceId }: {
  workspaceId?: string
  containerRef: RefObject<HTMLDivElement | null>
  editor: ReturnType<typeof useEditor>
  uploadConfig?: EditorUploadConfig
  onInsertImage: () => void
  onCreateCommentAnchor?: (anchor: DocsCommentAnchor) => void
}) {
  const toolbarRef = useRef<HTMLDivElement>(null)
  const formatMenuRef = useRef<HTMLDivElement>(null)
  const aiMenuRef = useRef<HTMLDivElement>(null)
  const [showAIMenu, setShowAIMenu] = useState(false)
  const aiOpenRef = useRef(false)
  aiOpenRef.current = showAIMenu
  const [pos, setPos] = useState<ReturnType<typeof docsToolbarPosition> | null>(null)
  const anchorRef = useRef<{ rect: () => { left: number; right: number; top: number; bottom: number }; below: boolean } | null>(null)
  const repositionRef = useRef<() => void>(() => {})
  const [showLinkPopover, setShowLinkPopover] = useState(false)
  const [linkUrl, setLinkUrl] = useState('')
  const [linkNewTab, setLinkNewTab] = useState(true)
  const [showFormatMenu, setShowFormatMenu] = useState(false)
  const [linkOnlyMode, setLinkOnlyMode] = useState(false) // show just link popover, no toolbar
  const linkOnlyRef = useRef(false)
  const linkInputRef = useRef<HTMLInputElement>(null)
  const savedSelectionRef = useRef<{ from: number; to: number } | null>(null)

  useEffect(() => {
    if (!editor) return

    const reposition = () => {
      const anchor = anchorRef.current
      const container = containerRef.current
      if (!anchor || !container) return
      const toolbar = toolbarRef.current
      const next = docsToolbarPosition(anchor.rect(), container.getBoundingClientRect(), {
        width: toolbar?.offsetWidth || 440,
        height: toolbar?.offsetHeight || 42,
      }, { width: window.innerWidth, height: window.innerHeight }, anchor.below)
      setPos(current => current && current.left === next.left && current.top === next.top && current.maxWidth === next.maxWidth && current.maxHeight === next.maxHeight ? current : next)
    }
    repositionRef.current = reposition

    const updatePosition = () => {
      if (aiOpenRef.current) return
      const { from, to, empty } = editor.state.selection

      // Don't show toolbar when an atom node is selected (htmlBlock, videoEmbed, image)
      // Also hide when cursor is inside a non-text block
      const nodeAtSel = editor.state.doc.nodeAt(from)
      if (nodeAtSel?.type.spec.atom || editor.isActive('htmlBlock') || editor.isActive('videoEmbed')) {
        anchorRef.current = null
        setPos(null)
        return
      }

      // Cursor on a link (no selection) — show link-only popover
      // Only trigger when cursor is truly inside the link, not at the boundary
      const $pos = editor.state.doc.resolve(from)
      const linkMarkAtCursor = $pos.marks().find(m => m.type.name === 'link')
      const charBeforeHasLink = from > 0 && editor.state.doc.resolve(from - 1).marks().some(m => m.type.name === 'link')
      const isInsideLink = !!(linkMarkAtCursor && charBeforeHasLink)

      if (empty && isInsideLink) {
        anchorRef.current = { rect: () => editor.view.coordsAtPos(from), below: true }
        reposition()

        if (!linkOnlyRef.current) {
          const href = editor.getAttributes('link').href ?? ''
          setLinkUrl(href)
          setLinkNewTab(true)
          const $from = editor.state.doc.resolve(from)
          const linkMark = $from.marks().find(m => m.type.name === 'link')
          if (linkMark) {
            let linkFrom = from, linkTo = from
            editor.state.doc.nodesBetween(Math.max(0, from - 200), Math.min(editor.state.doc.content.size, from + 200), (node, pos) => {
              if (node.isText && node.marks.some(m => m.type.name === 'link' && m.attrs.href === linkMark.attrs.href)) {
                if (pos <= from && pos + node.nodeSize >= from) {
                  linkFrom = pos
                  linkTo = pos + node.nodeSize
                }
              }
            })
            savedSelectionRef.current = { from: linkFrom, to: linkTo }
          }
          setShowLinkPopover(true)
          setLinkOnlyMode(true)
          linkOnlyRef.current = true
        }
        return
      }

      // Cursor moved away from link — close link-only popover and clear position
      if (linkOnlyRef.current) {
        setShowLinkPopover(false)
        setLinkOnlyMode(false)
        linkOnlyRef.current = false
        savedSelectionRef.current = null
        lastPosRef.current = null
      }

      if (empty || from === to) {
        anchorRef.current = null
        setPos(null)
        if (!linkOnlyRef.current) {
          lastPosRef.current = null
          setShowFormatMenu(false)
        }
        return
      }

      const domSelection = window.getSelection()
      if (!domSelection || domSelection.rangeCount === 0) {
        anchorRef.current = null
        setPos(null)
        return
      }

      const range = domSelection.getRangeAt(0)
      const rect = range.getBoundingClientRect()
      if (rect.width === 0) {
        anchorRef.current = null
        setPos(null)
        return
      }

      const selectedRange = range.cloneRange()
      anchorRef.current = { rect: () => selectedRange.getBoundingClientRect(), below: false }
      reposition()
    }

    editor.on('selectionUpdate', updatePosition)
    const handleBlur = () => {
      // Delay blur so clicks on toolbar/popover are processed first
      setTimeout(() => {
        // Don't hide if focus moved to our toolbar (e.g. link input)
        if (aiOpenRef.current || toolbarRef.current?.contains(document.activeElement) || formatMenuRef.current?.contains(document.activeElement)) return
        anchorRef.current = null
        setPos(null)
        // Clear stale position only if no popover is open
        if (!linkOnlyRef.current) {
          lastPosRef.current = null
        }
      }, 150)
    }
    editor.on('blur', handleBlur)
    window.addEventListener('resize', reposition)
    window.addEventListener('scroll', reposition, true)

    return () => {
      editor.off('selectionUpdate', updatePosition)
      editor.off('blur', handleBlur)
      window.removeEventListener('resize', reposition)
      window.removeEventListener('scroll', reposition, true)
      repositionRef.current = () => {}
    }
  }, [editor, containerRef])

  // Close popovers on click outside toolbar
  useEffect(() => {
    if (!showLinkPopover && !showFormatMenu) return
    const handleClick = (e: MouseEvent) => {
      if (toolbarRef.current?.contains(e.target as Node) || formatMenuRef.current?.contains(e.target as Node) || aiMenuRef.current?.contains(e.target as Node)) return
      setShowLinkPopover(false)
      setShowFormatMenu(false)
      savedSelectionRef.current = null
    }
    document.addEventListener('mousedown', handleClick)
    return () => document.removeEventListener('mousedown', handleClick)
  }, [showLinkPopover, showFormatMenu])

  // Keep toolbar visible while link popover or format menu is open, even if selection is lost
  const lastPosRef = useRef(pos)
  if (pos) lastPosRef.current = pos
  const activePos = pos ?? lastPosRef.current
  const toolbarVisible = Boolean(activePos || showLinkPopover || showFormatMenu || showAIMenu)

  useLayoutEffect(() => {
    if (!toolbarVisible) return
    repositionRef.current()
    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(() => repositionRef.current())
    if (toolbarRef.current) observer.observe(toolbarRef.current)
    if (containerRef.current) observer.observe(containerRef.current)
    return () => observer.disconnect()
  }, [toolbarVisible, showLinkPopover, showFormatMenu, containerRef])

  if (!editor) return null
  if (!activePos && !showLinkPopover && !showFormatMenu && !showAIMenu) return null

  const openLinkPopover = () => {
    // Save selection before input steals focus
    const { from, to } = editor.state.selection
    savedSelectionRef.current = { from, to }
    const existing = editor.getAttributes('link').href ?? ''
    setLinkUrl(existing)
    setLinkNewTab(true)
    setShowLinkPopover(true)
    setShowFormatMenu(false)
    setShowAIMenu(false)
    setTimeout(() => linkInputRef.current?.focus(), 50)
  }

  const normalizeUrl = (raw: string): string => {
    const s = raw.trim()
    if (!s) return ''
    // Already has protocol
    if (/^https?:\/\//i.test(s)) return s
    // Mailto
    if (/^mailto:/i.test(s)) return s
    // Tel
    if (/^tel:/i.test(s)) return s
    // Anchor link
    if (s.startsWith('#') || s.startsWith('/')) return s
    // Looks like a domain — add https
    return `https://${s}`
  }

  const isValidUrl = (raw: string): boolean => {
    const s = raw.trim()
    if (!s) return false
    // Anchor links and relative paths
    if (s.startsWith('#') || s.startsWith('/')) return true
    // Mailto and tel
    if (/^mailto:.+/i.test(s) || /^tel:.+/i.test(s)) return true
    // Must contain a dot for domain (e.g. google.com, docs.example.co.uk)
    const normalized = /^https?:\/\//i.test(s) ? s : `https://${s}`
    try {
      const url = new URL(normalized)
      return url.hostname.includes('.')
    } catch {
      return false
    }
  }

  const urlValid = isValidUrl(linkUrl)

  const applyLink = () => {
    const url = normalizeUrl(linkUrl)
    if (url && savedSelectionRef.current) {
      const { from, to } = savedSelectionRef.current
      editor.chain()
        .focus()
        .setTextSelection({ from, to })
        .setLink({
          href: url,
          target: linkNewTab ? '_blank' : null,
          rel: linkNewTab ? 'noopener noreferrer' : null,
        })
        .run()
    }
    setShowLinkPopover(false)
    setLinkOnlyMode(false)
    linkOnlyRef.current = false
    savedSelectionRef.current = null
  }

  const removeLink = () => {
    if (savedSelectionRef.current) {
      const { from, to } = savedSelectionRef.current
      editor.chain().focus().setTextSelection({ from, to }).unsetLink().run()
    } else {
      editor.chain().focus().unsetLink().run()
    }
    savedSelectionRef.current = null
    setShowLinkPopover(false)
    setLinkOnlyMode(false)
    linkOnlyRef.current = false
  }

  const createComment = () => {
    const anchor = editor ? getSelectionCommentAnchor(editor) : null
    if (!anchor) return
    onCreateCommentAnchor?.(anchor)
    setShowFormatMenu(false)
    setShowLinkPopover(false)
    lastPosRef.current = null
  }

  return (
    <div
      ref={toolbarRef}
      className="absolute z-50 flex w-max flex-col items-center gap-0 overflow-y-auto animate-in fade-in zoom-in-95 duration-150"
      style={activePos ?? { top: 0, left: 0 }}
    >
      {!linkOnlyMode && <div className="flex max-w-full shrink-0 flex-wrap items-center gap-0.5 rounded-xl border border-border/70 bg-background/95 px-1.5 py-1 text-foreground shadow-xl backdrop-blur-md">
        {/* Bold, Italic, Underline */}
        <ToolbarButton title="Bold" onClick={() => editor.chain().focus().toggleBold().run()} active={editor.isActive('bold')}>
          <TextBoldIcon className="h-4 w-4" />
        </ToolbarButton>
        <ToolbarButton title="Italic" onClick={() => editor.chain().focus().toggleItalic().run()} active={editor.isActive('italic')}>
          <TextItalicIcon className="h-4 w-4" />
        </ToolbarButton>
        <ToolbarButton title="Underline" onClick={() => editor.chain().focus().toggleUnderline().run()} active={editor.isActive('underline')}>
          <TextUnderlineIcon className="h-4 w-4" />
        </ToolbarButton>

        <div className="mx-0.5 h-4 w-px bg-border" />

        {/* H2, H3, H4 */}
        <ToolbarButton title="Heading 2" onClick={() => editor.chain().focus().toggleHeading({ level: 2 }).run()} active={editor.isActive('heading', { level: 2 })}>
          <Heading02Icon className="h-4 w-4" />
        </ToolbarButton>
        <ToolbarButton title="Heading 3" onClick={() => editor.chain().focus().toggleHeading({ level: 3 }).run()} active={editor.isActive('heading', { level: 3 })}>
          <Heading03Icon className="h-4 w-4" />
        </ToolbarButton>
        <ToolbarButton title="Heading 4" onClick={() => editor.chain().focus().toggleHeading({ level: 4 }).run()} active={editor.isActive('heading', { level: 4 })}>
          <Heading04Icon className="h-4 w-4" />
        </ToolbarButton>

        <div className="mx-0.5 h-4 w-px bg-border" />

        {/* Lists */}
        <ToolbarButton title="Bullet list" onClick={() => editor.chain().focus().toggleBulletList().run()} active={editor.isActive('bulletList')}>
          <Menu01Icon className="h-4 w-4" />
        </ToolbarButton>
        <ToolbarButton title="Numbered list" onClick={() => editor.chain().focus().toggleOrderedList().run()} active={editor.isActive('orderedList')}>
          <ListOrderedIcon className="h-4 w-4" />
        </ToolbarButton>

        <div className="mx-0.5 h-4 w-px bg-border" />

        {/* Link */}
        <ToolbarButton title="Link" onClick={openLinkPopover} active={editor.isActive('link') || showLinkPopover}>
          <Link01Icon className="h-4 w-4" />
        </ToolbarButton>
        {onCreateCommentAnchor && (
          <ToolbarButton title="Comment" onClick={createComment}>
            <Message01Icon className="h-4 w-4" />
          </ToolbarButton>
        )}

        <div className="mx-0.5 h-4 w-px bg-border" />

        {/* Portal keeps the dropdown out of the toolbar's measured size. */}
        <Popover open={showFormatMenu} onOpenChange={(open) => { setShowFormatMenu(open); if (open) { setShowLinkPopover(false); setShowAIMenu(false); } }}>
          <PopoverTrigger asChild>
            <button
              type="button"
              onMouseDown={(e) => e.preventDefault()}
              className={`flex items-center gap-1 whitespace-nowrap rounded px-2 py-2 text-sm transition-colors ${showFormatMenu ? 'bg-accent text-foreground' : 'text-muted-foreground hover:bg-accent hover:text-foreground'}`}
            >
              Text format
              <ArrowDown01Icon className="h-4 w-4" />
            </button>
          </PopoverTrigger>
          <PopoverContent
            ref={formatMenuRef}
            align="end"
            side="bottom"
            sideOffset={6}
            collisionPadding={8}
            className="z-[60] w-44 max-w-[min(calc(100vw-1rem),var(--radix-popover-content-available-width))] max-h-[var(--radix-popover-content-available-height)] gap-0 overflow-y-auto rounded-lg p-1 shadow-lg"
            onOpenAutoFocus={(e) => e.preventDefault()}
            onCloseAutoFocus={(e) => e.preventDefault()}
            onMouseDown={(e) => e.preventDefault()}
          >
            <FormatMenuItem label="Normal" active={!editor.isActive('blockquote') && !editor.isActive('codeBlock')} onClick={() => { editor.chain().focus().clearNodes().run(); setShowFormatMenu(false); }} />
            <FormatMenuItem label="Blockquote" icon={<QuoteDownIcon className="h-3.5 w-3.5" />} active={editor.isActive('blockquote')} onClick={() => { editor.chain().focus().toggleBlockquote().run(); setShowFormatMenu(false); }} />
            <FormatMenuItem label="Code Block" icon={<SourceCodeIcon className="h-3.5 w-3.5" />} active={editor.isActive('codeBlock')} onClick={() => { editor.chain().focus().toggleCodeBlock().run(); setShowFormatMenu(false); }} />
            <div className="my-1 h-px bg-border" />
            <FormatMenuItem label="Inline Code" active={editor.isActive('code')} onClick={() => { editor.chain().focus().toggleCode().run(); setShowFormatMenu(false); }} />
            <FormatMenuItem label="Strikethrough" active={editor.isActive('strike')} onClick={() => { editor.chain().focus().toggleStrike().run(); setShowFormatMenu(false); }} />
            <FormatMenuItem label="Subscript" active={editor.isActive('subscript')} onClick={() => { editor.chain().focus().toggleSubscript().run(); setShowFormatMenu(false); }} />
            <FormatMenuItem label="Superscript" active={editor.isActive('superscript')} onClick={() => { editor.chain().focus().toggleSuperscript().run(); setShowFormatMenu(false); }} />
          </PopoverContent>
        </Popover>
        {workspaceId && <DocsAISelectionMenu
          editor={editor}
          workspaceId={workspaceId}
          open={showAIMenu}
          contentRef={aiMenuRef}
          onOpenChange={(open) => {
            setShowAIMenu(open)
            if (open) { setShowFormatMenu(false); setShowLinkPopover(false) }
          }}
        />}
      </div>}

      {/* Link popover */}
      {showLinkPopover && (
        <div className="mt-1 w-96 max-w-full shrink-0 rounded-lg border bg-popover p-3 shadow-lg space-y-2.5" onMouseDown={(e) => { if ((e.target as HTMLElement).tagName !== 'INPUT') e.preventDefault(); }}>
          <div className="flex items-center gap-1.5">
            <input
              ref={linkInputRef}
              type="text"
              value={linkUrl}
              onChange={(e) => setLinkUrl(e.target.value)}
              onKeyDown={(e) => { if (e.key === 'Enter' && urlValid) applyLink(); if (e.key === 'Escape') setShowLinkPopover(false); }}
              placeholder="Paste or type a URL (e.g. google.com)"
              className={`min-w-0 flex-1 rounded-md border bg-background px-2.5 py-1.5 text-sm outline-none focus:ring-2 ${linkUrl && !urlValid ? 'border-destructive focus:ring-destructive/30' : 'focus:ring-primary/30'}`}
            />
            {linkUrl && urlValid && (
              <QuickTooltip label="Preview link">
                <button
                  type="button"
                  className="flex h-8 w-8 shrink-0 items-center justify-center rounded-md text-muted-foreground hover:text-foreground hover:bg-accent cursor-pointer"
                  onClick={() => window.open(normalizeUrl(linkUrl), '_blank', 'noopener,noreferrer')}
                >
                  <LinkSquare01Icon className="h-4 w-4" />
                </button>
              </QuickTooltip>
            )}
          </div>
          {linkUrl && !urlValid && (
            <p className="flex items-center gap-1 text-xs text-destructive">
              <AlertCircleIcon className="h-3 w-3 shrink-0" />
              Please enter a valid URL (e.g. google.com, /page, #section)
            </p>
          )}
          <div className="flex items-center justify-between">
            <button
              type="button"
              className="flex items-center gap-1.5 text-sm cursor-pointer"
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => setLinkNewTab(!linkNewTab)}
            >
              <span className={`flex h-4 w-4 items-center justify-center rounded-sm border transition-colors ${linkNewTab ? 'bg-primary border-primary text-primary-foreground' : 'border-muted-foreground/40'}`}>
                {linkNewTab && <Tick01Icon className="h-3 w-3" />}
              </span>
              <span>Open in new tab</span>
            </button>
            <div className="flex gap-1">
              {editor.isActive('link') && (
                <button type="button" onMouseDown={(e) => e.preventDefault()} onClick={removeLink} className="rounded px-2 py-1 text-xs text-destructive hover:bg-destructive/10 cursor-pointer">Remove</button>
              )}
              <button type="button" onMouseDown={(e) => e.preventDefault()} onClick={applyLink} disabled={!urlValid || !linkUrl} className="rounded bg-primary px-3 py-1 text-xs text-primary-foreground hover:bg-primary/90 cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed">Apply</button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}

function FormatMenuItem({ label, icon, active, onClick }: { label: string; icon?: React.ReactNode; active: boolean; onClick: () => void }) {
  return (
    <button
      type="button"
      className={`flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-sm transition-colors cursor-pointer ${active ? 'bg-accent text-accent-foreground' : 'hover:bg-accent/50'}`}
      onClick={onClick}
    >
      {icon && <span className="w-4 shrink-0">{icon}</span>}
      {!icon && <span className="w-4 shrink-0" />}
      {label}
    </button>
  )
}

// ── Import / Export menu ───────────────────────────────────────────────────

function ImportExportMenu({
  getMarkdown,
  onDownloadMarkdown,
  onDownloadWithImages,
  exporting,
  onImportMarkdown,
  onUploadMarkdownFile,
  onUploadDocxFile,
  onToggleSource,
  sourceView,
}: {
  getMarkdown: () => string
  onDownloadMarkdown: () => void
  onDownloadWithImages: (format: DocsExportFormat) => void
  exporting: boolean
  onImportMarkdown: () => void
  onUploadMarkdownFile: () => void
  onUploadDocxFile: () => void
  onToggleSource: () => void
  sourceView: boolean
}) {
  const [open, setOpen] = useState(false)

  const handleCopyMarkdown = (e: Event) => {
    e.preventDefault()
    const md = getMarkdown()
    if (!md) {
      toast.error('No content to copy')
      setOpen(false)
      return
    }
    // Intercept the copy event to inject our text directly into clipboardData
    const handler = (evt: ClipboardEvent) => {
      evt.clipboardData?.setData('text/plain', md)
      evt.preventDefault()
    }
    document.addEventListener('copy', handler, true)
    document.execCommand('copy')
    document.removeEventListener('copy', handler, true)
    setOpen(false)
    toast.success('Copied as Markdown')
  }

  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger asChild>
        <button
          type="button"
          className="inline-flex items-center gap-1 rounded-md bg-background/80 backdrop-blur-sm px-2 py-1 text-[11px] text-muted-foreground shadow-sm border border-border/40 transition-colors hover:bg-muted hover:text-foreground"
        >
          {exporting ? 'Exporting…' : 'Import / Export'}
          <ArrowDown01Icon className="h-3 w-3" />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-72 max-w-[calc(100vw-1rem)]">
        <DropdownMenuItem onSelect={handleCopyMarkdown}>
          <Copy01Icon className="h-3.5 w-3.5 mr-2" />
          Copy as Markdown
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={onDownloadMarkdown}>
          <FileDownIcon className="h-3.5 w-3.5 mr-2" />
          Download as .md
        </DropdownMenuItem>
        {(['doc', 'html', 'mdx'] as const).map((format) => (
          <DropdownMenuItem key={format} disabled={exporting || sourceView} onSelect={() => onDownloadWithImages(format)}>
            <FileDownIcon className="h-3.5 w-3.5 mr-2" />
            Download as .{format} with images
          </DropdownMenuItem>
        ))}
        {sourceView && (
          <p className="px-2 py-1.5 text-xs text-muted-foreground">Return to the rich editor to export with images.</p>
        )}
        <DropdownMenuSeparator />
        <DropdownMenuItem onSelect={onImportMarkdown}>
          <FileUpIcon className="h-3.5 w-3.5 mr-2" />
          Import Markdown
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={onUploadMarkdownFile}>
          <FileUpIcon className="h-3.5 w-3.5 mr-2" />
          Upload .md file
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={onUploadDocxFile}>
          <FileUpIcon className="h-3.5 w-3.5 mr-2" />
          Upload .docx file
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem onSelect={onToggleSource}>
          <SourceCodeIcon className="h-3.5 w-3.5 mr-2" />
          {sourceView ? 'Back to Rich Editor' : 'Markdown Source'}
          <span className="ml-auto text-[10px] text-muted-foreground">
            {navigator.platform.includes('Mac') ? '⌘⇧M' : 'Ctrl+⇧+M'}
          </span>
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

// ── Main editor ─────────────────────────────────────────────────────────────

interface DocsEditorProps {
  title?: string
  showTitle?: boolean
  showFileMenu?: boolean
  onTitleChange?: (title: string) => void
  onTitleCancel?: () => void
  slug?: string
  onSlugChange?: (slug: string) => Promise<void>
  slugHelperText?: string
  initialContent?: JSONContent | null
  onSave: (content: JSONContent) => Promise<void | JSONContent>
  onRepairInvalidContent?: (content: JSONContent) => Promise<void>
  repairCreatesRecoveryVersion?: boolean
  autoSaveMs?: number
  readOnly?: boolean
  uploadConfig?: EditorUploadConfig
  topBanner?: React.ReactNode
  generatingOverlay?: string | null
  onEditingPresenceChange?: (presence: DocsEditingPresenceSignal | null) => void
  onCreateCommentAnchor?: (anchor: DocsCommentAnchor) => void
  commentAnchors?: DocsCommentAnchorDecoration[]
  onOpenComment?: (commentId: string) => void
  members?: AssignableMember[]
  teams?: Pick<WorkspaceTeam, 'id' | 'name' | 'handle'>[]
  agents?: MentionableAgent[]
  workspaceId?: string
  workspaceSlug?: string
  documentId?: string
  onSaveStatusChange?: (status: SaveStatus, lastSavedAt: Date | null) => void
  onEditorReady?: (editor: ReturnType<typeof useEditor> | null) => void
  /** When true, the centered doc column slides left (left margin shrinks) so the right-side gutter can host comment cards. Doc width is unchanged. */
  hasSideComments?: boolean
  /** Internal documents use 7xl, external-space documents use 4xl, and embeds keep the reading measure. */
  contentWidth?: 'reading' | 'standard' | 'external'
  /** Lets the authenticated Docs page own mobile scrolling so its page header can scroll away. Desktop keeps the editor's contained scroller. */
  pageScrollOnMobile?: boolean
}

export function DocsEditor({
  title,
  showTitle = true,
  showFileMenu = true,
  onTitleChange,
  onTitleCancel,
  slug,
  initialContent,
  onSave,
  onRepairInvalidContent,
  repairCreatesRecoveryVersion = false,
  autoSaveMs = 2000,
  readOnly: documentReadOnly = false,
  uploadConfig,
  topBanner,
  generatingOverlay,
  onSlugChange,
  slugHelperText,
  onEditingPresenceChange,
  onCreateCommentAnchor,
  commentAnchors = [],
  onOpenComment,
  members = [],
  teams = [],
  agents = [],
  workspaceId,
  workspaceSlug,
  documentId,
  onSaveStatusChange,
  onEditorReady,
  hasSideComments = false,
  contentWidth = 'reading',
  pageScrollOnMobile = false,
}: DocsEditorProps) {
  const [saveConflict, setSaveConflict] = useState(false)
  const saveConflictRef = useRef(false)
  const readOnly = documentReadOnly || saveConflict
  const [saveStatus, setSaveStatus] = useState<SaveStatus>('idle')
  const [lastSavedAt, setLastSavedAt] = useState<Date | null>(null)
  useLayoutEffect(() => {
    onSaveStatusChange?.(saveConflict ? 'unsaved' : saveStatus, lastSavedAt)
  }, [saveConflict, saveStatus, lastSavedAt, onSaveStatusChange])
  const toolbarContainerRef = useRef<HTMLDivElement>(null)
  const saveTimerRef = useRef<ReturnType<typeof setTimeout>>(undefined)
  const savedFadeTimerRef = useRef<ReturnType<typeof setTimeout>>(undefined)
  const savingRef = useRef(false)
  const pendingContentRef = useRef<JSONContent | null>(null)
  const hasLocalEditsRef = useRef(false)
  const skipNextSaveRef = useRef(false)
  const pendingImportedImageUploadsRef = useRef(new Set<string>())
  const pendingFileUploadsRef = useRef(0)
  const importedImagePersistTimerRef = useRef<ReturnType<typeof setTimeout>>(undefined)
  const lastSavedSnapshotRef = useRef<string | null>(
    initialContent ? stableJSONSnapshot(initialContent) : null,
  )
  const submittedSaveSnapshotsRef = useRef(new Set<string>())
  const editorReadyRef = useRef(false)
  // Set when TipTap cannot parse the stored document into its schema. The
  // editor then holds a degraded (often empty) doc, so autosaving it would
  // overwrite the real content with the damage. Saves stay blocked until the
  // document is reloaded with content that parses.
  const contentErrorRef = useRef(false)
  const [contentError, setContentError] = useState<string | null>(null)
  const [repairingContent, setRepairingContent] = useState(false)
  const [contentRepairError, setContentRepairError] = useState<string | null>(null)
  const pendingPresenceClearRef = useRef<ReturnType<typeof setTimeout>>(undefined)
  const lastEditingPresenceRef = useRef<string | null>(null)
  const editorRef = useRef<ReturnType<typeof useEditor>>(null)
  const onOpenCommentRef = useRef(onOpenComment)
  onOpenCommentRef.current = onOpenComment
  const [mentionState, setMentionState] = useState<{
    from: number
    to: number
    items: MentionSuggestionItem[]
    selectedIndex: number
  } | null>(null)
  const mentionStateRef = useRef(mentionState)
  mentionStateRef.current = mentionState
  const mentionSearchTimerRef = useRef<ReturnType<typeof setTimeout>>(undefined)
  const mentionSearchSeqRef = useRef(0)
  const membersRef = useRef(members)
  membersRef.current = members
  const teamsRef = useRef(teams)
  teamsRef.current = teams
  const agentsRef = useRef(agents)
  agentsRef.current = agents

  // Markdown feature state
  const [sourceView, setSourceView] = useState(false)
  const [exporting, setExporting] = useState(false)
  const exportingRef = useRef(false)
  const [sourceMarkdown, setSourceMarkdown] = useState('')
  const [importDialogOpen, setImportDialogOpen] = useState(false)
  const [importText, setImportText] = useState('')
  const [videoDialogOpen, setVideoDialogOpen] = useState(false)
  const videoInsertPosRef = useRef<number>(0)
  const [embedDialogOpen, setEmbedDialogOpen] = useState(false)
  const embedInsertPosRef = useRef<number>(0)
  const [entityDialogOpen, setEntityDialogOpen] = useState(false)
  const [entityDialogType, setEntityDialogType] = useState<DocsEntityEmbedType | undefined>(undefined)
  const entityInsertPosRef = useRef<number>(0)
  const [emojiPickerOpen, setEmojiPickerOpen] = useState(false)
  const emojiInsertPosRef = useRef<number>(0)
  const [showSearch, setShowSearch] = useState(false)
  const [showSearchReplace, setShowSearchReplace] = useState(false)

  useUnsavedChangesGuard(() => (
    saveConflict || saveStatus === 'unsaved' || savingRef.current || saveTimerRef.current !== undefined || pendingContentRef.current !== null ||
    pendingFileUploadsRef.current > 0 || pendingImportedImageUploadsRef.current.size > 0 ||
    (hasLocalEditsRef.current && Boolean(editorRef.current) && stableJSONSnapshot(editorRef.current!.getJSON()) !== lastSavedSnapshotRef.current) ||
    (sourceView && sourceMarkdown !== (editorRef.current?.storage as Record<string, any>)?.markdown?.getMarkdown())
  ), 'Save your document and finish any uploads before refreshing.')

  const doSave = useCallback(
    async (json: JSONContent) => {
      if (contentErrorRef.current || saveConflictRef.current) return
      if (savingRef.current) {
        pendingContentRef.current = json
        return
      }
      const snapshot = stableJSONSnapshot(json)
      if (lastSavedSnapshotRef.current === snapshot) {
        setSaveStatus('idle')
        return
      }

      savingRef.current = true
      submittedSaveSnapshotsRef.current.add(snapshot)
      setSaveStatus('saving')
      try {
        const saved = await onSave(json)
        lastSavedSnapshotRef.current = snapshot
        setLastSavedAt(new Date())
        // An older request finishing must not re-enable Accept during the next debounce.
        if (saveTimerRef.current !== undefined || pendingContentRef.current !== null) {
          // The server can add block IDs. Its response is still an acknowledgement
          // of this save, even if it differs from the submitted JSON.
          if (saved) {
            submittedSaveSnapshotsRef.current.delete(snapshot)
            submittedSaveSnapshotsRef.current.add(stableJSONSnapshot(saved))
          }
          setSaveStatus('unsaved')
          return
        }
        setSaveStatus('saved')
        if (savedFadeTimerRef.current) clearTimeout(savedFadeTimerRef.current)
        savedFadeTimerRef.current = setTimeout(() => setSaveStatus('idle'), 5000)
      } catch {
        submittedSaveSnapshotsRef.current.delete(snapshot)
        if (savedFadeTimerRef.current) clearTimeout(savedFadeTimerRef.current)
        setSaveStatus('unsaved')
      } finally {
        savingRef.current = false
        if (pendingContentRef.current) {
          const next = pendingContentRef.current
          pendingContentRef.current = null
          doSave(next)
        }
      }
    },
    [onSave],
  )

  const scheduleSave = useCallback(
    (json: JSONContent) => {
      if (contentErrorRef.current || saveConflictRef.current) return
      hasLocalEditsRef.current = true
      setSaveStatus('unsaved')
      if (savedFadeTimerRef.current) clearTimeout(savedFadeTimerRef.current)
      if (saveTimerRef.current) clearTimeout(saveTimerRef.current)
      saveTimerRef.current = setTimeout(() => {
        saveTimerRef.current = undefined
        void doSave(json)
      }, autoSaveMs)
    },
    [doSave, autoSaveMs],
  )

  // Cleanup timers on unmount
  useEffect(() => () => {
    if (saveTimerRef.current) clearTimeout(saveTimerRef.current)
    saveTimerRef.current = undefined
    if (savedFadeTimerRef.current) clearTimeout(savedFadeTimerRef.current)
    if (importedImagePersistTimerRef.current) clearTimeout(importedImagePersistTimerRef.current)
    if (mentionSearchTimerRef.current) clearTimeout(mentionSearchTimerRef.current)
    if (pendingPresenceClearRef.current) clearTimeout(pendingPresenceClearRef.current)
  }, [])

  const emitEditingPresence = useCallback((presence: DocsEditingPresenceSignal | null) => {
    if (!onEditingPresenceChange || readOnly) return
    if (pendingPresenceClearRef.current) {
      clearTimeout(pendingPresenceClearRef.current)
      pendingPresenceClearRef.current = undefined
    }
    const nextKey = presence ? JSON.stringify(presence) : 'null'
    if (lastEditingPresenceRef.current === nextKey) return
    lastEditingPresenceRef.current = nextKey
    onEditingPresenceChange(presence)
  }, [onEditingPresenceChange, readOnly])

  const scheduleClearEditingPresence = useCallback(() => {
    if (!onEditingPresenceChange) return
    if (pendingPresenceClearRef.current) clearTimeout(pendingPresenceClearRef.current)
    pendingPresenceClearRef.current = setTimeout(() => {
      emitEditingPresence(null)
    }, 120)
  }, [emitEditingPresence, onEditingPresenceChange])

  const getNearestHeadingLabel = useCallback((editorInstance: NonNullable<typeof editorRef.current>) => {
    const selectionFrom = editorInstance.state.selection.from
    let headingText: string | undefined
    editorInstance.state.doc.nodesBetween(0, selectionFrom, (node) => {
      if (node.type.name === 'heading') {
        const text = node.textContent.trim()
        if (text) {
          headingText = text.length > 64 ? `${text.slice(0, 61)}...` : text
        }
      }
    })
    return headingText
  }, [])

  const emitBodyEditingPresence = useCallback((editorInstance: NonNullable<typeof editorRef.current>) => {
    emitEditingPresence({
      area: 'body',
      section: getNearestHeadingLabel(editorInstance),
    })
  }, [emitEditingPresence, getNearestHeadingLabel])

  useEffect(() => {
    if (!readOnly) return
    emitEditingPresence(null)
  }, [emitEditingPresence, readOnly])

  useEffect(() => {
    return () => {
      if (!onEditingPresenceChange || readOnly) return
      onEditingPresenceChange(null)
    }
  }, [onEditingPresenceChange, readOnly])

  const uploadConfigRef = useRef(uploadConfig)
  uploadConfigRef.current = uploadConfig

  const insertMention = useCallback((item: MentionSuggestionItem) => {
    const current = mentionStateRef.current
    const editorInstance = editorRef.current
    if (!current || !editorInstance) return

    if (item.type === 'entity' && item.entityType && item.entityId) {
      editorInstance
        .chain()
        .focus()
        .insertContentAt({ from: current.from, to: current.to }, [
          {
            type: 'entityMention',
            attrs: {
              entityType: item.entityType,
              entityId: item.entityId,
              label: item.label,
              displayId: item.displayId,
              href: item.href,
            },
          },
          { type: 'text', text: ' ' },
        ])
        .run()
    } else {
      editorInstance
        .chain()
        .focus()
        .insertContentAt({ from: current.from, to: current.to }, `@${item.handle} `)
        .run()
    }
    setMentionState(null)
  }, [])

  const entityItemsToMentionSuggestions = useCallback((items: DocsEntitySearchItem[]): MentionSuggestionItem[] => {
    return items.slice(0, 12).map((item) => ({
      id: item.entityId,
      type: 'entity' as const,
      handle: String(item.displayId || item.title).toLowerCase(),
      label: item.displayId ? `${item.displayId} ${item.title}` : item.title,
      secondaryText: item.meta,
      entityType: item.entityType,
      entityId: item.entityId,
      displayId: item.displayId,
      href: item.href || entityMentionHref(workspaceSlug, item),
    }))
  }, [workspaceSlug])

  const updateMentionSuggestions = useCallback((editorInstance: NonNullable<typeof editorRef.current>) => {
    if (readOnly || sourceView) {
      setMentionState(null)
      return
    }

    const slashState = slashMenuPluginKey.getState(editorInstance.state) as { open?: boolean } | undefined
    if (slashState?.open) {
      setMentionState(null)
      return
    }

    const { selection } = editorInstance.state
    if (!selection.empty || !selection.$from.parent.isTextblock) {
      setMentionState(null)
      return
    }

    const textBefore = selection.$from.parent.textBetween(
      0,
      selection.$from.parentOffset,
      undefined,
      '\ufffc',
    )
    const match = textBefore.match(/(?:^|\s)@([^@\n]*)$/i)
    if (!match) {
      setMentionState(null)
      return
    }

    const rawQuery = match[1]
    const parsed = parseEntityMentionQuery(rawQuery)
    const localItems = parsed.typed
      ? []
      : getMentionSuggestions(parsed.query, membersRef.current, teamsRef.current, 6, agentsRef.current)
    const from = selection.from - (rawQuery.length + 1)
    const to = selection.from
    const entityQuery = parsed.query.trim()
    const shouldSearchEntities = Boolean(
      workspaceId &&
      (parsed.typed ? entityQuery.length >= 1 : entityQuery.length >= 2 && !rawQuery.includes(' ')),
    )

    if (mentionSearchTimerRef.current) {
      clearTimeout(mentionSearchTimerRef.current)
      mentionSearchTimerRef.current = undefined
    }
    mentionSearchSeqRef.current += 1
    const searchSeq = mentionSearchSeqRef.current

    if (localItems.length > 0) {
      setMentionState({ from, to, items: localItems, selectedIndex: 0 })
    } else {
      setMentionState(null)
    }

    if (!shouldSearchEntities || !workspaceId) return

    mentionSearchTimerRef.current = setTimeout(async () => {
      try {
        const result = await searchDocsEntityItems({
          workspaceId,
          workspaceSlug,
          query: entityQuery,
          fixedEntityType: parsed.entityType,
          includeDocuments: true,
          broadLimit: 3,
          fixedLimit: 8,
        })
        if (mentionSearchSeqRef.current !== searchSeq) return
        const entityItems = entityItemsToMentionSuggestions(result.items)
        const nextItems = [...localItems, ...entityItems].slice(0, parsed.typed ? 12 : 14)
        if (nextItems.length === 0) {
          setMentionState(null)
          return
        }
        setMentionState({ from, to, items: nextItems, selectedIndex: 0 })
      } catch {
        if (mentionSearchSeqRef.current === searchSeq && localItems.length === 0) {
          setMentionState(null)
        }
      }
    }, 180)
  }, [entityItemsToMentionSuggestions, readOnly, sourceView, workspaceId, workspaceSlug])

  const handleImageUpload = useCallback(
    async (file: File, editorInstance: ReturnType<typeof useEditor>) => {
      if (!editorInstance || !uploadConfigRef.current) return
      if (!file.type.startsWith('image/')) return

      const uploadId = `img-${Date.now()}-${Math.random().toString(36).slice(2, 9)}`

      pendingFileUploadsRef.current += 1
      // Insert a placeholder with data-uri
      const reader = new FileReader()
      reader.onload = async () => {
        const dataUri = reader.result as string
        editorInstance
          .chain()
          .focus()
          .setResizableImage({ src: dataUri, alt: file.name, title: uploadId })
          .run()

        try {
          const upload = await uploadEditorImage(file, uploadConfigRef.current!)

          // Replace data-uri with permanent URL
          const { doc } = editorInstance.state
          let targetPos: number | null = null
          doc.descendants((node, pos) => {
            if (node.type.name === 'resizableImage' && node.attrs.title === uploadId) {
              targetPos = pos
              return false
            }
          })

          if (targetPos !== null) {
            const tr = editorInstance.state.tr
            const node = doc.nodeAt(targetPos)
            if (node) {
              tr.setNodeMarkup(targetPos, undefined, {
                ...node.attrs,
                src: upload.publicUrl,
                title: null,
                attachmentId: upload.attachmentId,
              })
              editorInstance.view.dispatch(tr)
            }
          }
        } catch (err) {
          toast.error(err instanceof Error ? err.message : 'Failed to upload image')
        } finally {
          pendingFileUploadsRef.current -= 1
        }
      }
      reader.onerror = () => {
        pendingFileUploadsRef.current -= 1
        toast.error('Failed to read image')
      }
      reader.readAsDataURL(file)
    },
    [],
  )

  const persistImportedImages = useCallback(
    async (editorInstance: NonNullable<typeof editorRef.current>) => {
      const currentUploadConfig = uploadConfigRef.current

      const candidates: Array<{ pos: number; src: string; pendingId: string }> = []

      editorInstance.state.doc.descendants((node, pos) => {
        if (node.type.name !== 'resizableImage') return
        const src = typeof node.attrs.src === 'string' ? node.attrs.src : ''
        const attachmentId = typeof node.attrs.attachmentId === 'string' ? node.attrs.attachmentId : ''
        const isEmbeddedImage = src.startsWith('data:image/')
        const isRemoteImage = /^https?:\/\//i.test(src)
        if ((!isEmbeddedImage && !isRemoteImage) || attachmentId) return
        if (pendingImportedImageUploadsRef.current.has(src)) return
        if (isEmbeddedImage && !currentUploadConfig) return

        const pendingId = `imported-${Date.now()}-${Math.random().toString(36).slice(2, 9)}`
        pendingImportedImageUploadsRef.current.add(src)
        candidates.push({ pos, src, pendingId })
      })

      if (candidates.length === 0) return

      candidates.forEach(({ pos, pendingId }) => {
        const node = editorInstance.state.doc.nodeAt(pos)
        if (!node) return
        editorInstance.view.dispatch(
          editorInstance.state.tr.setNodeMarkup(pos, undefined, {
            ...node.attrs,
            title: pendingId,
          }),
        )
      })

      await Promise.all(
        candidates.map(async ({ src, pendingId }) => {
          try {
            let uploadedSrc = ''
            let uploadedAttachmentId: string | null = null

            if (src.startsWith('data:image/')) {
              const response = await fetch(src)
              const blob = await response.blob()
              if (!blob.type.startsWith('image/')) {
                throw new Error('Only image files are supported')
              }

              const extension = blob.type.split('/')[1]?.split('+')[0] || 'png'
              const file = new File([blob], `imported-image.${extension}`, { type: blob.type })
              const upload = await uploadEditorImage(file, currentUploadConfig!)
              uploadedSrc = upload.publicUrl
              uploadedAttachmentId = upload.attachmentId
            } else {
              if (!currentUploadConfig) {
                throw new Error('Editor upload is not configured')
              }
              const imported = await docsService.importExternalImage(currentUploadConfig.workspaceId, src)
              if (imported.error || !imported.data?.url) {
                throw new Error(imported.error || 'Failed to import external image')
              }
              uploadedSrc = imported.data.url
            }

            let targetPos: number | null = null
            editorInstance.state.doc.descendants((node, pos) => {
              if (node.type.name === 'resizableImage' && node.attrs.title === pendingId) {
                targetPos = pos
                return false
              }
            })

            if (targetPos !== null) {
              const node = editorInstance.state.doc.nodeAt(targetPos)
              if (node) {
                editorInstance.view.dispatch(
                  editorInstance.state.tr.setNodeMarkup(targetPos, undefined, {
                    ...node.attrs,
                    src: uploadedSrc,
                    title: null,
                    attachmentId: uploadedAttachmentId,
                  }),
                )
              }
            }
          } catch (err) {
            toast.error(err instanceof Error ? err.message : 'Failed to upload imported image')
          } finally {
            pendingImportedImageUploadsRef.current.delete(src)
          }
        }),
      )
    },
    [],
  )

  const queuePersistImportedImages = useCallback(
    (editorInstance: NonNullable<typeof editorRef.current>) => {
      if (importedImagePersistTimerRef.current) {
        clearTimeout(importedImagePersistTimerRef.current)
      }
      importedImagePersistTimerRef.current = setTimeout(() => {
        void persistImportedImages(editorInstance)
      }, 0)
    },
    [persistImportedImages],
  )

  const flushSave = useCallback(async () => {
    if (!editorRef.current || readOnly) return

    if (saveTimerRef.current) {
      clearTimeout(saveTimerRef.current)
      saveTimerRef.current = undefined
    }

    const editorInstance = editorRef.current
    if (sourceView) {
      skipNextSaveRef.current = true
      editorInstance.commands.setContent(sourceMarkdown)
      void persistImportedImages(editorInstance)
    }

    await doSave(editorInstance.getJSON())
  }, [doSave, persistImportedImages, readOnly, sourceMarkdown, sourceView])

  const saveImmediately = useCallback(async (json: JSONContent) => {
    if (readOnly) return
    if (saveTimerRef.current) {
      clearTimeout(saveTimerRef.current)
      saveTimerRef.current = undefined
    }
    await doSave(json)
  }, [doSave, readOnly])

  const editor = useEditor({
    extensions: [
      StarterKit.configure({
        heading: { levels: [1, 2, 3, 4, 5, 6] },
        codeBlock: false,
        link: {
          openOnClick: false,
          HTMLAttributes: { class: 'text-blue-600 dark:text-blue-400 underline cursor-pointer' },
        },
      }),
      CodeBlockExtension,
      Placeholder.configure({
        showOnlyCurrent: true,
        showOnlyWhenEditable: true,
        placeholder: ({ node }) => {
          if (node.type.name === 'heading') return 'Heading';
          if (node.type.name === 'codeBlock') return '';
          return "Type here or press '/' for options";
        },
      }),
      Markdown.configure({
        html: true,
        tightLists: true,
        bulletListMarker: '-',
        transformPastedText: true,
        transformCopiedText: false, // Don't force clipboard to markdown — we have explicit "Copy as Markdown"
      }),
      ResizableImageExtension.configure({
        workspaceId,
        documentId,
        uploadConfig,
        onImmediateSave: saveImmediately,
      }),
      Table.configure({ resizable: true }),
      TableRow,
      TableHeader,
      TableCell,
      TaskList,
      DocsTaskItemExtension,
      BlockIdExtension,
      GlobalDragHandle.configure({
        dragHandleWidth: 56,
        scrollTreshold: 100,
      }),
      SlashMenuExtension,
      CalloutExtension,
      VideoEmbedExtension,
      ArtifactVideoExtension.configure({ workspaceId }),
      HtmlBlockExtension,
      ExcalidrawExtension.configure({
        onImmediateSave: saveImmediately,
      }),
      AISectionExtension.configure({ workspaceId, documentId }),
      CitationBlockExtension.configure({ workspaceSlug }),
      EntityEmbedExtension.configure({ workspaceId, workspaceSlug }),
      EntityMentionExtension.configure({ workspaceId, workspaceSlug }),
      SavedViewEmbedExtension.configure({ workspaceId, workspaceSlug }),
      CommentAnchorExtension.configure({
        onOpenComment: (commentId) => onOpenCommentRef.current?.(commentId),
      }),
      ProposalAnchorExtension,
      ToggleSectionExtension,
      FileAttachmentExtension,
      TableOfContentsExtension,
      RichEmbedExtension,
      UnderlineExtension,
      Subscript,
      Superscript,
      MentionHighlight.configure({
        validHandles: () => {
          const handles = new Set<string>()
          for (const m of membersRef.current) {
            const handle = getMemberMentionHandle(m)
            if (handle) handles.add(handle.toLowerCase())
          }
          for (const t of teamsRef.current) {
            if (t.handle) handles.add(t.handle.toLowerCase())
          }
          for (const a of agentsRef.current) {
            const handle = normalizeMentionHandle(a.name)
            if (handle) handles.add(handle)
          }
          return handles
        },
      }),
      SearchReplaceExtension,
    ],
    content: initialContent ?? { type: 'doc', content: [{ type: 'paragraph' }] },
    editable: !readOnly,
    editorProps: {
      attributes: {
        class: 'docs-editor-prose prose prose-sm dark:prose-invert focus:outline-none min-h-[400px] px-4 pt-3 pb-8 md:px-6',
      },
      handlePaste(_view, event) {
        const items = event.clipboardData?.items
        if (!items) return false
        for (const item of items) {
          if (item.type.startsWith('image/')) {
            event.preventDefault()
            const file = item.getAsFile()
            if (file && editorRef.current) {
              handleImageUpload(file, editorRef.current)
            }
            return true
          }
        }
        const html = event.clipboardData?.getData('text/html') ?? ''
        if (html.includes('<img') && editorRef.current) {
          queuePersistImportedImages(editorRef.current)
        }
        const plainText = event.clipboardData?.getData('text/plain') ?? ''
        if (!html && plainText && editorRef.current) {
          const pastedTable = parseDelimitedPaste(plainText)
          if (pastedTable) {
            event.preventDefault()
            editorRef.current.chain().focus().insertContent(pastedTable).run()
            scheduleSave(editorRef.current.getJSON())
            return true
          }
        }
        return false
      },
      handleDrop(_view, event) {
        const files = event.dataTransfer?.files
        if (!files?.length) return false
        for (const file of files) {
          if (file.type.startsWith('image/')) {
            event.preventDefault()
            if (editorRef.current) handleImageUpload(file, editorRef.current)
            return true
          }
        }
        const html = event.dataTransfer?.getData('text/html') ?? ''
        if (html.includes('<img') && editorRef.current) {
          queuePersistImportedImages(editorRef.current)
        }
        return false
      },
      handleKeyDown(_view, event) {
        const current = mentionStateRef.current
        if (!current) return false

        if (event.key === 'ArrowDown') {
          event.preventDefault()
          setMentionState({
            ...current,
            selectedIndex: (current.selectedIndex + 1) % current.items.length,
          })
          return true
        }

        if (event.key === 'ArrowUp') {
          event.preventDefault()
          setMentionState({
            ...current,
            selectedIndex: (current.selectedIndex - 1 + current.items.length) % current.items.length,
          })
          return true
        }

        if (event.key === 'Enter' || event.key === 'Tab') {
          event.preventDefault()
          insertMention(current.items[current.selectedIndex])
          return true
        }

        if (event.key === 'Escape') {
          event.preventDefault()
          setMentionState(null)
          return true
        }

        return false
      },
    },
    onUpdate: ({ editor: e }) => {
      // Skip saves during initial mount — TipTap fires onUpdate when normalizing content
      if (!editorReadyRef.current) return
      if (skipNextSaveRef.current) {
        skipNextSaveRef.current = false
        return
      }
      // Don't auto-save while slash menu is open — the /command text is transient
      const slashState = slashMenuPluginKey.getState(e.state) as any
      if (slashState?.open) return
      if (!readOnly) {
        scheduleSave(e.getJSON())
        emitBodyEditingPresence(e)
        updateMentionSuggestions(e)
      }
    },
    onBlur: () => {
      scheduleClearEditingPresence()
      setMentionState(null)
    },
    onCreate: () => {
      // Mark editor ready after initialization is complete
      // Use requestAnimationFrame to ensure all mount-time updates have settled
      requestAnimationFrame(() => { editorReadyRef.current = true })
    },
    // Surface unparseable stored content instead of silently loading a
    // degraded document and letting autosave persist the loss.
    enableContentCheck: true,
    onContentError: ({ error }) => {
      contentErrorRef.current = true
      setContentRepairError(null)
      setContentError(error instanceof Error ? error.message : String(error))
    },
  })

  editorRef.current = editor

  // Publish the instance upward, and retract it on unmount. Without the
  // cleanup the parent keeps a destroyed editor, and anything that remounts
  // against it (gutters, hover affordances) touches editor.view and throws.
  useEffect(() => {
    onEditorReady?.(editor)
    return () => onEditorReady?.(null)
  }, [editor, onEditorReady])

  useEffect(() => {
    if (!editor) return
    if (typeof editor.commands.setCommentAnchors !== 'function') return
    const anchors: DocsCommentDecorationAnchor[] = commentAnchors
      .filter((anchor) => anchor.id)
      .map((anchor) => ({
        id: anchor.id,
        block_id: anchor.block_id,
        range: anchor.range,
        anchor_text: anchor.anchor_text,
      }))
    editor.commands.setCommentAnchors(anchors as DocsCommentDecorationAnchor[])
  }, [commentAnchors, editor])

  // Sync editable state when readOnly prop changes (e.g. after unlock).
  // A content error also locks editing: the loaded document is not what is
  // stored, so edits on top of it would compound the damage.
  useLayoutEffect(() => {
    if (editor) {
      // Toggling editability during proposal apply must not enqueue a content save.
      editor.setEditable(!readOnly && !contentError, false)
    }
  }, [contentError, editor, readOnly])

  // Update content if initial content changes AFTER mount (e.g. after revert).
  // Skip the first run — useEditor already sets initial content on mount.
  const initialContentMountedRef = useRef(false)
  useEffect(() => {
    if (!editor || !initialContent || saveConflict) return
    if (!initialContentMountedRef.current) {
      initialContentMountedRef.current = true
      return
    }
    const currentJson = stableJSONSnapshot(editor.getJSON())
    const newJson = stableJSONSnapshot(initialContent)
    if (submittedSaveSnapshotsRef.current.delete(newJson)) {
      lastSavedSnapshotRef.current = newJson
      return
    }
    if (currentJson !== newJson) {
      // A proposal can also arrive from another reviewer. Keep the local draft
      // visible, but never let its queued full-document save undo the proposal.
      const hasDraft = hasLocalEditsRef.current && currentJson !== lastSavedSnapshotRef.current
      if (hasDraft && newJson === lastSavedSnapshotRef.current) return
      if (saveTimerRef.current) clearTimeout(saveTimerRef.current)
      saveTimerRef.current = undefined
      pendingContentRef.current = null
      if (hasDraft) {
        saveConflictRef.current = true
        setSaveConflict(true)
        return
      }
      // Give the incoming document a clean slate; onContentError re-flags it
      // if this content does not parse either.
      contentErrorRef.current = false
      setContentError(null)
      hasLocalEditsRef.current = false
      skipNextSaveRef.current = true
      const { from, to } = editor.state.selection
      const wasFocused = editor.isFocused
      editor.commands.setContent(initialContent)
      if (wasFocused) {
        const maxPos = editor.state.doc.content.size
        editor.chain().focus().setTextSelection({
          from: Math.min(from, maxPos),
          to: Math.min(to, maxPos),
        }).run()
      }
      lastSavedSnapshotRef.current = newJson
      setSaveStatus('idle')
    }
  }, [editor, initialContent, saveConflict])

  const repairInvalidContent = useCallback(async () => {
    if (!editor || !initialContent || !onRepairInvalidContent || repairingContent) return

    setRepairingContent(true)
    setContentRepairError(null)
    try {
      const repaired = repairTiptapDocument(initialContent)

      // Validate with the exact schema used by this editor before any network
      // write. If a future node shape is not covered, keep the original locked
      // instead of making a lossy guess.
      const repairedNode = editor.schema.nodeFromJSON(repaired)
      repairedNode.check()

      await onRepairInvalidContent(repaired)

      editor.commands.setContent(repaired, {
        emitUpdate: false,
        errorOnInvalidContent: true,
      })
      contentErrorRef.current = false
      setContentError(null)
      lastSavedSnapshotRef.current = stableJSONSnapshot(repaired)
      const savedAt = new Date()
      setLastSavedAt(savedAt)
      setSaveStatus('saved')
    } catch (error) {
      setContentRepairError(
        error instanceof Error
          ? error.message
          : 'Automatic repair could not safely normalize this document.',
      )
    } finally {
      setRepairingContent(false)
    }
  }, [editor, initialContent, onRepairInvalidContent, repairingContent])

  const insertImage = useCallback(() => {
    if (!editor) return
    const input = document.createElement('input')
    input.type = 'file'
    input.accept = 'image/*'
    input.onchange = () => {
      const file = input.files?.[0]
      if (file) {
        handleImageUpload(file, editor)
      }
    }
    input.click()
  }, [editor, handleImageUpload])

  const insertFile = useCallback(() => {
    if (!editor || !uploadConfigRef.current) return
    const input = document.createElement('input')
    input.type = 'file'
    input.onchange = async () => {
      const file = input.files?.[0]
      if (!file || !uploadConfigRef.current) return
      pendingFileUploadsRef.current += 1
      try {
        const upload = await uploadEditorFile(file, uploadConfigRef.current)
        editor.chain().focus().setFileAttachment({
          fileName: file.name,
          fileSize: file.size,
          contentType: file.type || 'application/octet-stream',
          url: upload.publicUrl,
          attachmentId: upload.attachmentId,
        }).run()
        scheduleSave(editor.getJSON())
      } catch (err) {
        toast.error(err instanceof Error ? err.message : 'Failed to upload file')
      } finally {
        pendingFileUploadsRef.current -= 1
      }
    }
    input.click()
  }, [editor, scheduleSave])

  // ── Markdown actions ───────────────────────────────────────────────────────

  const getMarkdown = useCallback((): string => {
    if (!editor) return ''
    return (editor.storage as Record<string, any>).markdown.getMarkdown()
  }, [editor])

  const handleImportMarkdown = useCallback(() => {
    if (!editor || !importText.trim()) return
    editor.commands.setContent(importText.trim())
    void persistImportedImages(editor)
    scheduleSave(editor.getJSON())
    setImportDialogOpen(false)
    setImportText('')
    toast.success('Markdown imported')
  }, [editor, importText, persistImportedImages, scheduleSave])

  const toggleSourceView = useCallback(() => {
    if (!editor) return
    if (!sourceView) {
      setSourceMarkdown(getMarkdown())
      setSourceView(true)
    } else {
      editor.commands.setContent(sourceMarkdown)
      void persistImportedImages(editor)
      scheduleSave(editor.getJSON())
      setSourceView(false)
    }
  }, [editor, sourceView, sourceMarkdown, getMarkdown, persistImportedImages, scheduleSave])

  const discardSourceView = useCallback(() => {
    setSourceView(false)
  }, [])

  // ── .md file download ──────────────────────────────────────────────────────

  const downloadAsMarkdown = useCallback(() => {
    const md = getMarkdown()
    const filename = `${(title || 'document').replace(/[^a-z0-9_-]/gi, '_').toLowerCase()}.md`
    const blob = new Blob([md], { type: 'text/markdown;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = filename
    a.click()
    URL.revokeObjectURL(url)
  }, [getMarkdown, title])

  // ── .md file upload ────────────────────────────────────────────────────────

  const uploadMarkdownFile = useCallback(() => {
    const input = document.createElement('input')
    input.type = 'file'
    input.accept = '.md,.markdown,text/markdown'
    input.onchange = () => {
      const file = input.files?.[0]
      if (!file || !editor) return
      const reader = new FileReader()
      reader.onload = () => {
        const md = reader.result as string
        editor.commands.setContent(md)
        void persistImportedImages(editor)
        scheduleSave(editor.getJSON())
        toast.success(`Imported "${file.name}"`)
      }
      reader.onerror = () => toast.error('Failed to read file')
      reader.readAsText(file)
    }
    input.click()
  }, [editor, persistImportedImages, scheduleSave])

  // ── Exports with embedded images ───────────────────────────────────────────

  const downloadWithImages = useCallback(async (format: DocsExportFormat) => {
    if (!editor || exportingRef.current || sourceView) return
    exportingRef.current = true
    setExporting(true)
    const content = editor.getJSON()
    const schema = editor.schema
    const exportTitle = title || 'Document'
    const notification = toast.loading('Preparing document and images…')
    try {
      const { prepareDocsExportHtml, createDocsExport } = await import('@/lib/docsExport')
      const warnings: DocsExportImageWarning[] = []
      const html = await prepareDocsExportHtml(content, schema, workspaceId, (warning) => warnings.push(warning), format)
      const blob = createDocsExport(html, exportTitle, format)
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = `${(exportTitle || 'document').replace(/[^a-z0-9_-]/gi, '_').toLowerCase()}.${format}`
      document.body.appendChild(a)
      a.click()
      a.remove()
      window.setTimeout(() => URL.revokeObjectURL(url), 1000)
      if (warnings.length) {
        const hasHtmlWarning = warnings.some((warning) => warning.kind === 'html')
        toast.warning(hasHtmlWarning ? 'Document exported with unsupported HTML blocks' : `Document exported with ${warnings.length} unavailable image${warnings.length === 1 ? '' : 's'}`, {
          id: notification,
          description: hasHtmlWarning ? 'Unsupported content is marked in the file. Use SVG or PNG for HTML diagrams in Word.' : 'Missing images are marked in the file. Upload the originals to include them.',
          duration: 8000,
        })
      } else {
        toast.success('Document exported with images', { id: notification })
      }
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Could not export the document. Please try again.', { id: notification })
    } finally {
      exportingRef.current = false
      setExporting(false)
    }
  }, [editor, sourceView, title, workspaceId])

  // ── .docx import ──────────────────────────────────────────────────────────

  const uploadDocxFile = useCallback(() => {
    const input = document.createElement('input')
    input.type = 'file'
    input.accept = '.docx,application/vnd.openxmlformats-officedocument.wordprocessingml.document'
    input.onchange = async () => {
      const file = input.files?.[0]
      if (!file || !editor) return
      try {
        const mammoth = await import('mammoth')
        const arrayBuffer = await file.arrayBuffer()
        const result = await mammoth.convertToHtml({ arrayBuffer })
        editor.commands.setContent(result.value)
        void persistImportedImages(editor)
        scheduleSave(editor.getJSON())
        toast.success(`Imported "${file.name}"`)
        if (result.messages.length > 0) {
          const warnings = result.messages.filter((m) => m.type === 'warning').length
          if (warnings > 0) {
            toast.info(`${warnings} formatting warning${warnings > 1 ? 's' : ''} — some styles may have been simplified`)
          }
        }
      } catch {
        toast.error('Failed to import .docx file')
      }
    }
    input.click()
  }, [editor, persistImportedImages, scheduleSave])

  // ── Keyboard shortcuts ──────────────────────────────────────────────────────

  useEffect(() => {
    if (readOnly) return
    const handler = (e: KeyboardEvent) => {
      const key = e.key.toLowerCase()

      if ((e.ctrlKey || e.metaKey) && key === 's') {
        e.preventDefault()
        void flushSave()
        return
      }

      if ((e.ctrlKey || e.metaKey) && e.shiftKey && e.key === 'M') {
        e.preventDefault()
        toggleSourceView()
      }
      // Ctrl+F → search, Ctrl+H → search & replace
      if ((e.ctrlKey || e.metaKey) && key === 'f') {
        e.preventDefault()
        setShowSearch(true)
        setShowSearchReplace(false)
      }
      if ((e.ctrlKey || e.metaKey) && key === 'h') {
        e.preventDefault()
        setShowSearch(true)
        setShowSearchReplace(true)
      }
    }
    window.addEventListener('keydown', handler)
    return () => window.removeEventListener('keydown', handler)
  }, [flushSave, readOnly, toggleSourceView])

  // ── Detect _markdown_source from backend AI import ─────────────────────────

  useEffect(() => {
    if (!editor || !initialContent || saveConflict || saveConflictRef.current) return
    const raw = initialContent as Record<string, unknown>
    if (typeof raw._markdown_source === 'string') {
      // Backend stored raw markdown — parse it via tiptap-markdown and auto-save as JSON
      editor.commands.setContent(raw._markdown_source as string)
      void persistImportedImages(editor)
      scheduleSave(editor.getJSON())
    }
  }, [editor, initialContent, persistImportedImages, scheduleSave, saveConflict])

  if (!editor) return null

  return (
    <div ref={toolbarContainerRef} className={`relative flex min-h-0 flex-col ${pageScrollOnMobile ? 'flex-none overflow-visible lg:flex-1 lg:overflow-hidden' : 'flex-1 overflow-hidden'}`}>
      {/* Floating toolbar — appears on text selection */}
      {!readOnly && !sourceView && (
        <FloatingToolbar
          editor={editor}
          containerRef={toolbarContainerRef}
          workspaceId={workspaceId}
          uploadConfig={uploadConfig}
          onInsertImage={insertImage}
          onCreateCommentAnchor={onCreateCommentAnchor}
        />
      )}

      {/* Editor content with title */}
      <div className={`relative docs-editor-wrapper [overflow-anchor:none] [scrollbar-gutter:stable] ${
        sourceView
          ? pageScrollOnMobile
            ? 'flex min-h-[70dvh] flex-none flex-col lg:min-h-0 lg:flex-1'
            : 'flex min-h-0 flex-1 flex-col'
          : pageScrollOnMobile
            ? 'min-h-0 flex-none overflow-visible lg:flex-1 lg:overflow-y-auto'
            : 'min-h-0 flex-1 overflow-y-auto'
      } ${hasSideComments ? 'has-side-comments' : ''} ${contentWidth === 'standard' ? 'docs-editor-standard-width' : contentWidth === 'external' ? 'docs-editor-external-width' : ''}`}>
        {generatingOverlay && (
          <div className="absolute inset-0 z-30 flex flex-col items-center justify-center bg-background/80 backdrop-blur-[2px]">
            <div className="h-6 w-6 animate-spin rounded-full border-2 border-muted-foreground/30 border-t-foreground mb-3" />
            <p className="text-sm font-medium text-foreground">{generatingOverlay}</p>
          </div>
        )}
        {/* Import/Export — right-aligned, floating */}
        {!readOnly && showFileMenu && (
          <div className="sticky top-2 z-10 flex items-center justify-end gap-2 px-4 pointer-events-none">
            <div className="pointer-events-auto">
              <ImportExportMenu
                getMarkdown={getMarkdown}
                onDownloadMarkdown={downloadAsMarkdown}
                onDownloadWithImages={(format) => { void downloadWithImages(format) }}
                exporting={exporting}
                onImportMarkdown={() => setImportDialogOpen(true)}
                onUploadMarkdownFile={uploadMarkdownFile}
                onUploadDocxFile={uploadDocxFile}
                onToggleSource={toggleSourceView}
                sourceView={sourceView}
              />
            </div>
          </div>
        )}

        {topBanner}

        {saveConflict && (
          <div role="alert" className="sticky top-0 z-10 flex flex-wrap items-center gap-3 border-b bg-background px-6 py-3 text-sm">
            <p className="flex-1">The document changed before your edits were saved. Copy your edits below before loading the latest version.</p>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                hasLocalEditsRef.current = false
                submittedSaveSnapshotsRef.current.clear()
                saveConflictRef.current = false
                setSaveStatus('idle')
                setSaveConflict(false)
              }}
            >
              Discard my edits and load latest
            </Button>
          </div>
        )}

        {contentError && (
          <div className="border-b border-destructive/30 bg-destructive/10 px-6 py-3 text-sm text-destructive">
            <p className="font-medium">This document could not be loaded correctly.</p>
            <p className="mt-1 text-destructive/90">
              Its stored content is not valid document data, so what you see below is incomplete.
              Editing and autosave are disabled to protect the original.
            </p>
            <p className="mt-1 font-mono text-xs text-destructive/70">{contentError}</p>
            {contentRepairError && (
              <p className="mt-2 text-xs text-destructive">Repair failed: {contentRepairError}</p>
            )}
            <div className="mt-3 flex flex-wrap items-center gap-3">
              {onRepairInvalidContent && (
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="h-8 border-destructive/40 bg-background text-destructive hover:bg-destructive/10 hover:text-destructive"
                  disabled={repairingContent}
                  onClick={() => void repairInvalidContent()}
                >
                  {repairingContent && <Loading01Icon className="mr-1.5 h-3.5 w-3.5 animate-spin" />}
                  {repairingContent ? 'Repairing…' : 'Repair document'}
                </Button>
              )}
              <p className="text-xs text-destructive/80">
                {onRepairInvalidContent
                  ? repairCreatesRecoveryVersion
                    ? 'A recovery version of the original will be saved first.'
                    : 'Visible text and media will be preserved before the repair is saved.'
                  : 'Restore an earlier version from the history panel to recover it.'}
              </p>
            </div>
          </div>
        )}

        {sourceView ? (
          /* Source view — full width, fills remaining height */
          <div className="flex flex-1 flex-col px-6 py-4 min-h-0">
            {/* Title (read-only in source view) */}
            {showTitle && title !== undefined && (
              <div className="pb-3 shrink-0">
                <h1 className="text-3xl font-bold text-left break-words">{title || 'Untitled'}</h1>
              </div>
            )}
            <div className="flex items-center justify-between mb-3 shrink-0">
              <span className="text-xs font-medium text-muted-foreground uppercase tracking-wide">
                Markdown Source
              </span>
              <div className="flex items-center gap-1.5">
                <Button
                  variant="ghost"
                  size="sm"
                  className="h-7 gap-1.5 text-xs"
                  onClick={discardSourceView}
                >
                  <Cancel01Icon className="h-3 w-3" />
                  Discard
                </Button>
                <Button
                  size="sm"
                  className="h-7 gap-1.5 text-xs"
                  onClick={toggleSourceView}
                >
                  <Tick01Icon className="h-3 w-3" />
                  Apply
                </Button>
              </div>
            </div>
            <textarea
              value={sourceMarkdown}
              onChange={(e) => setSourceMarkdown(e.target.value)}
              className="flex-1 w-full min-h-0 rounded-lg border border-border/60 bg-muted/30 p-4 font-mono text-sm leading-relaxed text-foreground placeholder:text-muted-foreground/40 focus:outline-none focus:ring-1 focus:ring-ring resize-none"
              placeholder="Markdown content..."
              spellCheck={false}
            />
          </div>
        ) : (
          <div className="docs-editor-content-frame">
            {showSearch && editor && (
              <SearchReplaceBar
                editor={editor}
                showReplace={showSearchReplace}
                onClose={() => {
                  setShowSearch(false)
                  setShowSearchReplace(false)
                  editor.commands.focus()
                }}
              />
            )}
            {/* Title */}
            {showTitle && title !== undefined && (
              <div className="group/title px-4 pt-10 pb-2 md:px-6" data-docs-title-row>
                {slug && <SlugDisplay slug={slug} onSlugChange={onSlugChange} readOnly={readOnly} helperText={slugHelperText} />}
                {onTitleChange && !readOnly ? (
                  <textarea
                    aria-label="Document title"
                    value={title}
                    ref={(el) => {
                      if (el) {
                        el.style.height = 'auto'
                        el.style.height = `${el.scrollHeight}px`
                      }
                    }}
                    onFocus={() => emitEditingPresence({ area: 'title', section: 'Title' })}
                    onChange={(e) => {
                      onTitleChange(e.target.value)
                      emitEditingPresence({ area: 'title', section: 'Title' })
                      e.target.style.height = 'auto'
                      e.target.style.height = `${e.target.scrollHeight}px`
                    }}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') {
                        e.preventDefault()
                        editor?.commands.focus('start')
                      } else if (e.key === 'Escape' && onTitleCancel) {
                        e.preventDefault()
                        onTitleCancel()
                        e.currentTarget.blur()
                      }
                    }}
                    onBlur={() => scheduleClearEditingPresence()}
                    placeholder="Untitled"
                    rows={1}
                    className="w-full bg-transparent text-3xl font-bold text-left outline-none placeholder:text-muted-foreground/40 resize-none overflow-hidden leading-tight break-words"
                  />
                ) : (
                  <h1 className="text-3xl font-bold text-left break-words">{title || 'Untitled'}</h1>
                )}
              </div>
            )}
            <EditorContent editor={editor} />
            {!readOnly && mentionState && (
              <div className="mx-4 mt-2 w-full max-w-sm rounded-lg border border-border/70 bg-popover p-1.5 text-popover-foreground shadow-lg md:mx-6">
                <MentionSuggestionsList
                  items={mentionState.items}
                  selectedIndex={mentionState.selectedIndex}
                  onSelect={insertMention}
                  compact
                />
              </div>
            )}
            {editor && (
              <>
                <SlashMenu
                  editor={editor}
                  onImageInsert={() => {
                    // Save cursor position before file picker steals focus
                    const savedPos = editor.state.selection.from;
                    const input = document.createElement('input');
                    input.type = 'file';
                    input.accept = 'image/*';
                    input.onchange = (e) => {
                      const file = (e.target as HTMLInputElement).files?.[0];
                      if (file && uploadConfig) {
                        // Restore cursor position before inserting
                        editor.chain().focus().setTextSelection(savedPos).run();
                        handleImageUpload(file, editor);
                      }
                    };
                    input.click();
                  }}
                  onVideoInsert={() => {
                    videoInsertPosRef.current = editor.state.selection.from;
                    setVideoDialogOpen(true);
                  }}
                  onEmbedInsert={() => {
                    embedInsertPosRef.current = editor.state.selection.from;
                    setEmbedDialogOpen(true);
                  }}
                  onEmojiInsert={() => {
                    emojiInsertPosRef.current = editor.state.selection.from;
                    setEmojiPickerOpen(true);
                  }}
                  onEntityInsert={(entityType) => {
                    entityInsertPosRef.current = editor.state.selection.from;
                    setEntityDialogType(entityType);
                    setEntityDialogOpen(true);
                  }}
                  onFileInsert={insertFile}
                />
                <EmojiPickerPopover
                  editor={editor}
                  open={emojiPickerOpen}
                  onClose={() => setEmojiPickerOpen(false)}
                  insertPos={emojiInsertPosRef.current}
                />
                <TableControls editor={editor} />
                <TaskItemMetadataToolbar editor={editor} />
                <BlockGapInserter editor={editor} />
                <BlockHoverHandle editor={editor} />
              </>
            )}
            <div className="h-64" />
          </div>
        )}
      </div>

      {/* Insert Video dialog */}
      {editor && (
        <InsertVideoDialog
          open={videoDialogOpen}
          onOpenChange={setVideoDialogOpen}
          onInsert={(info) => {
            editor.chain()
              .focus()
              .setTextSelection(videoInsertPosRef.current)
              .setVideoEmbed({ provider: info.provider, sourceUrl: info.sourceUrl, embedUrl: info.embedUrl })
              .run();
            scheduleSave(editor.getJSON());
          }}
        />
      )}
      {editor && (
        <InsertEmbedDialog
          open={embedDialogOpen}
          onOpenChange={setEmbedDialogOpen}
          workspaceId={workspaceId}
          onInsert={(embed) => {
            editor.chain()
              .focus()
              .setTextSelection(embedInsertPosRef.current)
              .setRichEmbed(embed)
              .run()
            scheduleSave(editor.getJSON())
          }}
        />
      )}
      {editor && workspaceId && (
        <EntityEmbedDialog
          open={entityDialogOpen}
          workspaceId={workspaceId}
          fixedEntityType={entityDialogType}
          onOpenChange={(open) => {
            setEntityDialogOpen(open)
            if (!open) setEntityDialogType(undefined)
          }}
          onSelect={(attrs: EntityEmbedAttrs) => {
            editor.chain()
              .focus()
              .setTextSelection(entityInsertPosRef.current)
              .setEntityEmbed(attrs)
              .run()
            scheduleSave(editor.getJSON())
          }}
        />
      )}

      {/* Import Markdown dialog */}
      <Dialog open={importDialogOpen} onOpenChange={setImportDialogOpen}>
        <DialogContent className="sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>Import Markdown</DialogTitle>
            <DialogDescription>
              Paste Markdown content below. It will replace the current document content.
            </DialogDescription>
          </DialogHeader>
          <textarea
            value={importText}
            onChange={(e) => setImportText(e.target.value)}
            className="w-full min-h-[250px] rounded-lg border border-border/60 bg-muted/30 p-4 font-mono text-sm leading-relaxed text-foreground placeholder:text-muted-foreground/40 focus:outline-none focus:ring-1 focus:ring-ring resize-y"
            placeholder="# Paste your Markdown here..."
            autoFocus
          />
          <DialogFooter>
            <Button variant="outline" onClick={() => { setImportDialogOpen(false); setImportText('') }}>
              Cancel
            </Button>
            <Button onClick={handleImportMarkdown} disabled={!importText.trim()}>
              <FileDownIcon className="h-3.5 w-3.5 mr-1.5" />
              Import
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
