import { useRef, useState, type KeyboardEvent, type ReactNode } from 'react';
import { useEditorState, type Editor } from '@tiptap/react';
import {
  CodeIcon,
  Delete01Icon,
  EraserIcon,
  LeftToRightListBulletIcon,
  LeftToRightListNumberIcon,
  Link01Icon,
  ArrowExpand01Icon,
  ArrowShrink02Icon,
  MinusSignIcon,
  MoreHorizontalIcon,
  QuoteDownIcon,
  LayoutTable01Icon,
  TextStrikethroughIcon,
} from '@/lib/icons';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { cn } from '@/lib/utils';

const TABLE_GRID_COLUMNS = 8;
const TABLE_GRID_ROWS = 6;

const toolButtonClass = (active: boolean) => cn(
  'inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-md transition-colors',
  'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/40',
  active ? 'bg-accent text-foreground' : 'text-muted-foreground hover:bg-muted hover:text-foreground',
);

function ToolTooltip({ label, children }: { label: string; children: ReactNode }) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>{children}</TooltipTrigger>
      <TooltipContent side="top" className="text-xs">{label}</TooltipContent>
    </Tooltip>
  );
}

/**
 * Inserts a table from a size grid. Inside a table it lists row, column and
 * delete actions instead.
 */
export function ReplyTableMenu({ editor }: { editor: Editor }) {
  const [open, setOpen] = useState(false);
  const [size, setSize] = useState({ rows: 0, cols: 0 });
  // The toolbar does not re-render on every cursor move, so follow the
  // selection here to switch between inserting and editing a table.
  const inTable = useEditorState({ editor, selector: ({ editor: current }) => current.isActive('table') });

  const insert = (rows: number, cols: number) => {
    editor.chain().focus().insertTable({ rows, cols, withHeaderRow: true }).run();
    setOpen(false);
  };
  const run = (action: (chain: ReturnType<Editor['chain']>) => ReturnType<Editor['chain']>) => {
    action(editor.chain().focus()).run();
    setOpen(false);
  };

  const moveFocus = (event: KeyboardEvent<HTMLButtonElement>, row: number, col: number) => {
    const delta: Record<string, [number, number]> = {
      ArrowUp: [-1, 0], ArrowDown: [1, 0], ArrowLeft: [0, -1], ArrowRight: [0, 1],
    };
    const step = delta[event.key];
    if (!step) return;
    event.preventDefault();
    const nextRow = Math.min(TABLE_GRID_ROWS, Math.max(1, row + step[0]));
    const nextCol = Math.min(TABLE_GRID_COLUMNS, Math.max(1, col + step[1]));
    const grid = event.currentTarget.parentElement;
    grid?.querySelector<HTMLButtonElement>(`[data-cell="${nextRow}-${nextCol}"]`)?.focus();
  };

  const tableActions: Array<{ label: string; action: (chain: ReturnType<Editor['chain']>) => ReturnType<Editor['chain']>; danger?: boolean }> = [
    { label: 'Add row above', action: chain => chain.addRowBefore() },
    { label: 'Add row below', action: chain => chain.addRowAfter() },
    { label: 'Add column left', action: chain => chain.addColumnBefore() },
    { label: 'Add column right', action: chain => chain.addColumnAfter() },
    { label: 'Delete row', action: chain => chain.deleteRow(), danger: true },
    { label: 'Delete column', action: chain => chain.deleteColumn(), danger: true },
    { label: 'Delete table', action: chain => chain.deleteTable(), danger: true },
  ];

  return (
    <Popover open={open} onOpenChange={(next) => { setOpen(next); if (!next) setSize({ rows: 0, cols: 0 }); }}>
      <ToolTooltip label={inTable ? 'Edit table' : 'Insert table'}>
        <PopoverTrigger asChild>
          <button
            type="button"
            aria-label={inTable ? 'Edit table' : 'Insert table'}
            aria-pressed={inTable}
            onMouseDown={(event) => event.preventDefault()}
            className={toolButtonClass(inTable || open)}
          >
            <LayoutTable01Icon className="h-3.5 w-3.5" />
          </button>
        </PopoverTrigger>
      </ToolTooltip>
      <PopoverContent
        side="top"
        align="start"
        className="w-auto p-1.5"
        onCloseAutoFocus={(event) => { event.preventDefault(); editor.commands.focus(); }}
      >
        {inTable ? (
          <div role="group" aria-label="Table" className="flex w-44 flex-col">
            {tableActions.map(({ label, action, danger }, index) => (
              <button
                key={label}
                type="button"
                onClick={() => run(action)}
                className={cn(
                  'flex items-center gap-2 rounded-md px-2 py-1.5 text-left text-ui transition-colors hover:bg-muted focus-visible:bg-muted focus-visible:outline-none',
                  danger && 'text-destructive',
                  index === 4 && 'mt-1 border-t border-border/60 pt-2',
                )}
              >
                {label === 'Delete table' ? <Delete01Icon className="h-3.5 w-3.5" /> : null}
                {label}
              </button>
            ))}
          </div>
        ) : (
          <div>
            <div
              role="group"
              aria-label="Table size"
              className="grid gap-1 p-1"
              style={{ gridTemplateColumns: `repeat(${TABLE_GRID_COLUMNS}, 1rem)` }}
              onMouseLeave={() => setSize({ rows: 0, cols: 0 })}
            >
              {Array.from({ length: TABLE_GRID_ROWS * TABLE_GRID_COLUMNS }, (_, index) => {
                const row = Math.floor(index / TABLE_GRID_COLUMNS) + 1;
                const col = (index % TABLE_GRID_COLUMNS) + 1;
                const lit = row <= size.rows && col <= size.cols;
                return (
                  <button
                    key={index}
                    type="button"
                    data-cell={`${row}-${col}`}
                    aria-label={`Insert table with ${row} ${row === 1 ? 'row' : 'rows'} and ${col} ${col === 1 ? 'column' : 'columns'}`}
                    onMouseEnter={() => setSize({ rows: row, cols: col })}
                    onFocus={() => setSize({ rows: row, cols: col })}
                    onKeyDown={(event) => moveFocus(event, row, col)}
                    onClick={() => insert(row, col)}
                    className={cn(
                      'h-4 w-4 rounded-[3px] border transition-colors duration-75 focus-visible:outline-none',
                      lit ? 'border-foreground/60 bg-foreground/15' : 'border-border bg-background',
                    )}
                  />
                );
              })}
            </div>
            <p aria-live="polite" className="px-1 pb-0.5 pt-1 text-xs text-muted-foreground">
              {size.rows ? `${size.cols} × ${size.rows} table, first row is the header` : 'Pick a size'}
            </p>
          </div>
        )}
      </PopoverContent>
    </Popover>
  );
}

/** A plain tool button that keeps the editor selection while clicked. */
export function ReplyToolButton({ label, active = false, onClick, children }: {
  label: string;
  active?: boolean;
  onClick: () => void;
  children: ReactNode;
}) {
  return (
    <ToolTooltip label={label}>
      <button
        type="button"
        aria-label={label}
        aria-pressed={active}
        onMouseDown={(event) => event.preventDefault()}
        onClick={(event) => { event.preventDefault(); onClick(); }}
        className={toolButtonClass(active)}
      >
        {children}
      </button>
    </ToolTooltip>
  );
}

export function ReplyDividerButton({ editor }: { editor: Editor }) {
  return (
    <ReplyToolButton label="Divider line" onClick={() => editor.chain().focus().setHorizontalRule().run()}>
      <MinusSignIcon className="h-3.5 w-3.5" />
    </ReplyToolButton>
  );
}

export function ReplyClearFormattingButton({ editor }: { editor: Editor }) {
  return (
    <ReplyToolButton label="Clear formatting" onClick={() => editor.chain().focus().unsetAllMarks().clearNodes().run()}>
      <EraserIcon className="h-3.5 w-3.5" />
    </ReplyToolButton>
  );
}

/**
 * Quote, inline code and strikethrough, kept out of the main row. On a narrow
 * reply box it also holds the divider and clear formatting, and on a phone-width
 * box the link and list buttons too.
 */
export function ReplyMoreFormatMenu({ editor, includeLineTools = false, onInsertLink }: {
  editor: Editor;
  includeLineTools?: boolean;
  /** When set, Link, Bullet list and Numbered list move into this menu. */
  onInsertLink?: () => void;
}) {
  const afterCloseRef = useRef<(() => void) | null>(null);
  // Follow the selection so the "On" marks match the text under the cursor.
  const active = useEditorState({
    editor,
    selector: ({ editor: current }) => ({
      link: current.isActive('link'),
      bullet: current.isActive('bulletList'),
      ordered: current.isActive('orderedList'),
      quote: current.isActive('blockquote'),
      code: current.isActive('code'),
      strike: current.isActive('strike'),
    }),
  });
  const items = [
    ...(onInsertLink ? [
      { label: 'Bullet list', active: active.bullet, icon: LeftToRightListBulletIcon, run: () => editor.chain().focus().toggleBulletList().run() },
      { label: 'Numbered list', active: active.ordered, icon: LeftToRightListNumberIcon, run: () => editor.chain().focus().toggleOrderedList().run() },
    ] : []),
    { label: 'Quote', active: active.quote, icon: QuoteDownIcon, run: () => editor.chain().focus().toggleBlockquote().run() },
    { label: 'Inline code', active: active.code, icon: CodeIcon, run: () => editor.chain().focus().toggleCode().run() },
    { label: 'Strikethrough', active: active.strike, icon: TextStrikethroughIcon, run: () => editor.chain().focus().toggleStrike().run() },
    ...(includeLineTools ? [
      { label: 'Divider line', active: false, icon: MinusSignIcon, run: () => editor.chain().focus().setHorizontalRule().run() },
      { label: 'Clear formatting', active: false, icon: EraserIcon, run: () => editor.chain().focus().unsetAllMarks().clearNodes().run() },
    ] : []),
  ];
  const anyActive = (!!onInsertLink && active.link) || items.some(item => item.active);
  // The link dialog opens after the menu has closed, so the two never fight
  // over focus.
  const queueLinkDialog = () => { afterCloseRef.current = onInsertLink ?? null; };
  return (
    <DropdownMenu>
      <ToolTooltip label="More formatting">
        <DropdownMenuTrigger asChild>
          <button type="button" aria-label="More formatting" onMouseDown={(event) => event.preventDefault()} className={toolButtonClass(anyActive)}>
            <MoreHorizontalIcon className="h-3.5 w-3.5" />
          </button>
        </DropdownMenuTrigger>
      </ToolTooltip>
      <DropdownMenuContent
        side="top"
        align="start"
        className="w-44 min-w-44"
        onCloseAutoFocus={(event) => {
          event.preventDefault();
          const afterClose = afterCloseRef.current;
          afterCloseRef.current = null;
          if (afterClose) afterClose();
          else editor.commands.focus();
        }}
      >
        {onInsertLink && (
          <DropdownMenuItem onSelect={queueLinkDialog} className={cn(active.link && 'font-semibold')}>
            <Link01Icon className="h-4 w-4" />
            <span className="flex-1">Link</span>
            {active.link ? <span className="text-xs text-muted-foreground">On</span> : null}
          </DropdownMenuItem>
        )}
        {items.map(({ label, active, icon: Icon, run }) => (
          <DropdownMenuItem key={label} onSelect={run} className={cn(active && 'font-semibold')}>
            <Icon className="h-4 w-4" />
            <span className="flex-1">{label}</span>
            {active ? <span className="text-xs text-muted-foreground">On</span> : null}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** Grows the reply box in place; Esc or the same button shrinks it. */
export function ReplyExpandButton({ expanded, onToggle, escShrinks = true }: {
  expanded: boolean;
  onToggle: () => void;
  /** False inside a dialog, where Esc closes the dialog. */
  escShrinks?: boolean;
}) {
  const label = expanded ? (escShrinks ? 'Shrink reply box (Esc)' : 'Shrink reply box') : 'Expand reply box';
  return (
    <ToolTooltip label={label}>
      <button
        type="button"
        aria-label={expanded ? 'Shrink reply box' : 'Expand reply box'}
        aria-expanded={expanded}
        onMouseDown={(event) => event.preventDefault()}
        onClick={onToggle}
        className={cn(toolButtonClass(false), 'h-7 w-7')}
      >
        <span className="relative h-3.5 w-3.5">
          <ArrowExpand01Icon className={cn('absolute inset-0 h-3.5 w-3.5 transition-all duration-200 ease-out motion-reduce:transition-none', expanded ? 'scale-50 opacity-0' : 'scale-100 opacity-100')} />
          <ArrowShrink02Icon className={cn('absolute inset-0 h-3.5 w-3.5 transition-all duration-200 ease-out motion-reduce:transition-none', expanded ? 'scale-100 opacity-100' : 'scale-50 opacity-0')} />
        </span>
      </button>
    </ToolTooltip>
  );
}
