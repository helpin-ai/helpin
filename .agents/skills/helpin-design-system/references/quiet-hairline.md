# Helpin quiet hairline design reference


Use this reference when designing or reviewing Helpin's web interface. It defines
shared visual conventions and intentional exceptions; it is not a claim that
every existing screen already conforms. Preserve behavior and accessibility when
applying the conventions.

The implementation sources are the [theme tokens](../../../../frontend/src/index.css),
[Quiet components](../../../../frontend/src/components/design-system/quiet.tsx),
[shared buttons](../../../../frontend/src/components/ui/button.tsx), and
[conversation composer primitives](../../../../frontend/src/components/design-system/conversation-composer.tsx).
Source review confirmed the listed light and dark palettes, standard 100% (16px) root scale with Inter-tuned `@theme` typography tokens, 13px dropdown token, compact headers, and blue composer-border exception.
Dark tokens map to shared dark semantics; contrast and interaction accessibility
still require verification in the rendered screen.

The embeddable chat widget (`packages/widget-core`) is not held to this reference. It runs on customers' sites under their brand and follows its own widget conventions: flat list rows with inset hairlines, quiet cards on Home, a filled help search, and the customer's brand color for its main action.

## The one rule

Structure comes primarily from hairlines, whitespace, and type weight. Avoid decorative boxes, bordered inputs, rounded field outlines, cards, pills, tinted status chips, filled section wells, and decorative shadows outside the functional patterns below. Default to a 1px divider and a clear section label; preserve containers that communicate a meaningful settings group.

Use as few borders as possible. Avoid nesting decorative containers. Preserve functional boundaries on shared search fields, editable applied filters, settings groups, and conversation composers. Keep the [bordered dates on task and deal cards](../../../../frontend/src/components/design-system/board-card.tsx) and the Objectives card grid.

The only sanctioned elevation is an existing product overlay such as a Sheet, Dialog, Popover, command surface, or menu. Preserve its established behavior and use the quietest compatible chrome.

## Voice

The interface should read like a well-set working document. Give each view one focal point, such as the conversation, document, or list the user is working on. Use spacing and type to make it stand out.

Every number, status, badge, and icon must help people scan, decide, or act. Remove unnecessary counts, timestamps, KPI tiles, and share bars. Preserve operational metrics, progress indicators, and sources that explain derived information.

## Content and progressive disclosure

- Use plain, literal words customers understand. Use one term for each concept across the product. Avoid internal names, implementation jargon, slogans, cute headings, and rhetorical contrasts.
- Name the exact action on buttons, including the accessible name of an icon-only action. Prefer “Create task” over “Submit”.
- Use sentence case. Skip decorative eyebrows, all caps, and zero-padded step numbers. Keep the shared eyebrow and tone styles defined under [Type](#type) where the component calls for them.
- Separate facts with spacing or the structural dividers in `QuietMetaLine`. Never join labels with literal separator characters such as `·` or `|`.
- Show only what helps the current task or decision. State each fact once in its most useful location. Repeat it only when needed for a separate decision, confirmation, or context that is no longer visible.
- Give each field one associated label. Omit routine sublabels and descriptions that repeat a page or section title. Delete redundant copy before considering a tooltip.
- Explain validation errors in plain language. Include an error code only when it helps the user resolve the problem.
- Put secondary explanations, examples, and implementation details that users actually need in a concise tooltip beside the relevant control. Use the shared tooltip primitives with a focusable, accessibly named trigger; provide tap access on touch devices. Do not rely on hover alone or a disabled button receiving focus.
- Keep essential labels, selected values, scope, validation errors, required instructions, and consequential warnings visible. A user must be able to complete the task and understand its effects without discovering a tooltip. Tooltips supplement accessible labels; they do not replace them.

## Color and icons

- Use color to communicate meaning, such as state, focus, identity, or urgency. Avoid glows, gradients, decorative icons, and decorative pulsing dots. Preserve established live indicators for recording, syncing, and agent activity.
- Choose an icon that describes the action. Do not introduce sparkle icons (`IconSparkles` or `SparklesIcon`). Preserve the existing AI rewrite controls across composers.
- Prefer recognizable logos for brands, dependencies, and integrations. Provide an accessible name and keep the name visible when the logo alone could be ambiguous.

## Light palette

| Role | Value |
| --- | --- |
| Text primary | `#1c1a17` |
| Text secondary | `#57534e` |
| Text tertiary | `#78716c` |
| Muted / placeholder / meta | `#a8a5a0` |
| Surface | `#ffffff` |
| Page backdrop | `#e9e8e5` |
| Hover | `#f5f4f2` |
| Row hover | `#faf9f7` |
| Icon well / neutral avatar | `#f0efec` |
| Divider strong | `#ecebe8` |
| Divider light | `#f2f1ee` |
| Underline field | `#ddd9d4` |
| Meta separator | `#e0ded9` |
| Empty glyph | `#d6d3ce` |
| Link / warning / blocker | `#c2410c`, hover `#9a3412` |
| Positive / linked | `#0f766e` |
| Lifecycle | `#7c5cff` |
| Dark action | `#1c1a17`, hover `#3b3733` |

Use the `quiet-*` semantic Tailwind tokens rather than these literals.

## Dark palette

Dark mode uses a cool indigo-charcoal gray ramp (never dead neutral `#141414` or warm-brown `#242320`). Prefer semantic tokens (`--background`, `--sidebar`, `--card`, `--muted`, `--quiet-*`, `--table-*`) defined under `.dark` in [index.css](../../../../frontend/src/index.css):

| Role | Value | Token(s) |
| --- | --- | --- |
| Sidebar / outer rail / backdrop | `#16171d` | `--sidebar`, `--quiet-backdrop` |
| Main workspace & table surface | `#1a1b23` | `--background`, `--quiet-surface`, `--table-surface` |
| Cards, popovers, table header | `#1f2029` | `--card`, `--popover`, `--table-header-bg` |
| Row hover | `#21222c` | `--quiet-row-hover`, `--table-row-hover` |
| Active nav pill, secondary, selected row | `#252731` | `--sidebar-accent`, `--secondary`, `--quiet-row-selected`, `--quiet-icon-well`, `--table-header-hover` |
| Hover controls & neutral pills | `#2c2d3a` | `--muted`, `--accent`, `--quiet-hover` |
| Strong borders & focusable control borders | `#3d3f52` / `rgba(255, 255, 255, 0.14)` | `--input`, dock keycaps/borders |
| Subtle / default hairlines | `rgba(255, 255, 255, 0.055)` / `0.09` | `--table-border-subtle`, `--border`, `--sidebar-border`, `--quiet-divider-*` |
| Text primary / inverse action | `#eceff4` / `#ffffff` on `#16171d` | `--foreground`, `--primary`, `--primary-foreground`, `--quiet-action` |
| Text secondary (sidebar & body) | `#dce0e5` | `--sidebar-foreground`, `--secondary-foreground`, `--quiet-text-secondary` |
| Text tertiary / muted labels | `#9ca3b0` | `--muted-foreground`, `--quiet-text-tertiary` |
| Muted / subtle meta & empty glyph | `#768194` | `--quiet-muted`, `--quiet-empty-glyph` |
| Brand / focus ring | `#638cff` (`#3e63dd` / `#8aabff`) | `--ring`, `--brand-300..600` |
| Destructive | `#fc526a` | `--destructive` |

Do not hard-code neutral or warm-stone dark hexes in new components; map surfaces to the semantic tokens above (or the matching step of this ramp when a component defines scoped light/dark literals such as `PublicPageShell` or the floating Ask Agent bar).

Avatar fallback pairs, selected by the centralized avatar seed, are:

- `#e8ecf7 / #4c5a86`
- `#eef0f6 / #4c5a86`
- `#e6f0ec / #3f6b58`
- `#eeeaf7 / #5b4c86`
- `#f7ece6 / #8a5433`
- `#eef2e6 / #5c6b3f`
- unresolved: `#f0efec / #78716c`

## Type

Use Helpin's centralized `font-sans` stack (`Plus Jakarta Sans Variable`). Reading styles inherit the app’s default body weight of 460 (with `-webkit-font-smoothing: antialiased`) and tightened per-size letter-spacing (`0em` at `text-xs`/`text-table`/`text-body`/`text-article`/code, `-0.015em` at `text-ui`/`text-sm`/sidebar/dropdowns, `-0.025em` on headings). Use weights 460, 500, and 600 for explicit UI weight changes (the left sidebar uses weight `500` / `font-medium`, with active items at `650`).

- Static route page title: `20px / 600`, letter spacing `-.018em`. Identity titles remain `24px / 600`; keep editable entity-name fields at `26px / 600` outside the compact detail-header context.
- Section or thread title: `20–21px / 600`, `-.018em`.
- Row title or subject: `13.5px / 600`, `-.008em`; this is the strongest row element.
- Use `text-body` for task and epic descriptions, posted comments, threaded replies and their editors, Support messages, internal notes and reply boxes, and Ask Agent messages and composer. At the 16px root scale it gives 14px (`0.875rem`) type on a 22px (`1.375rem`) line. Support inbox visitor and customer names use `text-body leading-tight` with the row’s read or unread weight.
- Use `text-article` for Docs article paragraphs in the editor and shared read-only view. At the 16px root scale it gives 15px (`0.9375rem`) type on a 24px (`1.5rem`) line.
- Both reading styles set only size and line height. Each surface owns paragraph spacing, measure, color, and emphasis.
- UI label & primary table name column (`TABLE_NAME_TEXT`): use Helpin's `text-sm` token (`13px` / `0.8125rem` at the 16px root scale); compact controls & toolbars: `text-ui` (`13px` / `0.8125rem`); table headers, group rows & secondary columns: `text-table` (`12px` / `0.75rem`); secondary copy: `12.5px`; meta/badges: `text-xs` (`12px` / `0.75rem`). Do not use `text-[13px]` for the UI-label role.
- Dropdown and menu options use the body font family. Keep dropdown content at `13px` (`0.8125rem`) through the centralized `--text-dropdown` token and content wrapper.
- Reserve monospace for literal code, commands, IDs, and established technical details and keyboard hints. Keep the shared button and badge typography.
- Eyebrow: `12px / 600`, `.06em`, uppercase, muted.
- Tone label: `11.5px / 600`, `.03em`, uppercase, meaning-colored word—not a pill.

## Lines, spacing, and radius

- Keep related elements close and leave larger gaps between groups. Place each control beside what it changes. Align edges and baselines, and give equivalent sibling controls the same size.
- Reserve space for loading, hover, and selected states so surrounding content stays still. Avoid weight changes on selection outside the established active tab and sidebar styles.
- Use 1px hairlines everywhere.
- Use 2px only for visible focus rules, active tab underlines, and progress bars.
- Use 3px only for an absolute left row state marker. Never use a colored left border as a decorative accent.
- Spacing steps: 2, 3, 5, 6, 7, 9, 10, 11, 12, 13, 14, 16, 18, 20, 22, 24, 26, 28, 32, and 44px.
- Radius: 6px icon actions, 7–8px dark actions, 12px genuine chat bubbles, 14px elevated overlay surfaces, 50% avatars, 10px company marks.

## Application shells

Use Helpin's existing authenticated route shell and responsive overflow behavior. The fixed backdrop/page-card prototype shell is not a production layout rule.

- Aim to show the main task and its primary controls above the fold on a typical 14-inch laptop. Check narrow widths too. Keep all content reachable when the viewport shrinks.
- Use the shared container for the view. Use its available width before wrapping or truncating text. Avoid extra page-local width caps and preserve the specified reading widths, rails, and bounded titles.
- Standard routes use the centralized Quiet viewport and page header. On [collection pages](helpin-components.md#show-applied-list-filters) such as Tasks, Epics, and Objectives, keep the shell header and full-width search/filter rows outside the results scroller and any centered container, with dividers between rows. On mobile list tables, let the controls slide away with the rows and return as soon as the user scrolls back. Keep the page title and column headings visible.
- Detail sheets/pages use the centralized detail layout, tabs, and rail.
- CRM detail tabs inherit the detail page surface. Full-height Tasks, Emails, and Meetings views must remain transparent rather than painting an opaque `bg-background`; bounded embedded task views may retain their own surface.
- Specialized editors and dense workflow toolbars may keep their own header composition, but must use the centralized workspace-sidebar safe inset so the collapsed navigation opener never covers controls.
- Module-specific sidebar utilities, such as CRM and Support settings shortcuts, stay bottom-pinned directly above the shared Cmd+K search footer. They do not follow the last navigation item up the rail.
- Multi-column Support inbox headers share one fixed height, tinted header surface (`dark:bg-card`), and divider treatment so the list title, conversation title/actions, and Details header close on one continuous horizontal hairline. In dark mode, the Inbox list, conversation thread, and Details rail share the main workspace canvas (`dark:bg-background`) so all three columns sit evenly lifted above the deeper workspace sidebar (`--sidebar`). The first Inbox header also uses the centralized sidebar-safe inset so the collapsed navigation opener stays inline without covering its title.
- Below `md`, Support remains Inbox-first: selecting a row pushes the conversation route into a full-screen right sheet while the Inbox stays mounted underneath. The sheet header keeps an accessible arrow-only Inbox return action, the truncating conversation number/subject, and icon-only task, resolve, and more actions on the same hairline. Tapping the subject opens the existing Details rail as a nested full-screen sheet. Direct links close to `/support`; list-originated sheets use browser Back and restore focus to the opened row.
- Center fixed-width route content with `margin-inline: auto`; never use flex centering that makes overflow unscrollable.
- Keep the established application widths: detail rail 300–352px, task rail 300–308px, thread list about 456px, prose measure 680–760px, detail measure 600–700px.

## Core patterns

### Page and identity headers

Page headers use a 20px title, an optional compact breadcrumb/navigation row, a compact secondary description when useful, and right-aligned actions. Identity headers use a 40–44px avatar or company mark, a 24px name, a metadata line separated by 1×11px bars, and a lifecycle/status dot plus word. Editable entity-name fields remain 26px. Actions are ghost text actions plus at most one dark primary.

Detail pages that combine breadcrumbs, editable identity, state, and specialized actions use the centralized compact detail header. The first row contains ancestor breadcrumbs only. The current entity or document title appears once below at an explicit `20px` at every breakpoint. CRM identity names stay on one line and truncate rather than increasing header height; document titles may wrap when showing the full title is necessary. Metadata stays on one line under the title, with the semantic status as its final item. Actions remain on the right. Show save feedback directly underneath them. Standard detail actions use round icon controls on phones and regain their labels from the small breakpoint upward. The shared header owns sidebar-toggle clearance, responsive geometry, accessible action labels, and its closing strong hairline; domain pages own saving, validation, permissions, and routing. In Docs, presence appears to the left of the action buttons from `sm` upward; on phones, avatar-only presence sits beneath the button row. The authenticated Docs detail page lets this header scroll with the page below `lg`, while its desktop editor retains contained scrolling.

Contact, Company, Deal, and Meeting headers keep one labeled action and group secondary actions under More actions. Keep a panel close control separate. On narrow surfaces, put actions beside the breadcrumb and give the identity its own row. Omit empty metadata, keep the most useful values first, and make full details reachable from the metadata and the menu. Use the same position for Saving, Saved, and a save error with Retry. On narrow surfaces, align feedback to the right of the title when it fits. If an error would hide the name, place the error and Retry together below the metadata. Clear successful feedback after a short delay. Keep automatic retries and let the user retry immediately.

In Support Reports, keep the title and Export CSV together at every width. Move the period and inbox selectors together to a second row on narrow screens.

PM detail headers follow the Epic reference: a visible back arrow beside the breadcrumb and a title control with an underline that appears on hover/focus, capped at 42rem rather than spanning the header. See [PM detail composition](helpin-components.md#pm-detail-composition) for the required wrapper and shared controls.

### Tabs and filters

Primary tab labels use the shared `text-sm` token in every state (`13px` / `0.8125rem` at the 16px root scale). Keep this in the shared tabs component; do not override it with a fixed pixel size on individual pages. Inactive and hover labels use weight 500; active labels use weight 600, primary text color, and a 2px underline. Hover changes only the text color, not the weight. Counts are inline muted text, never badges. Secondary quick-filter tabs are plain text; active is 12.5px/600 and inactive is 12.5px/400. Do not turn either level of tabs into pills.

On Company and Contact details, Support reports, and Flows, keep the tabs in one horizontally scrollable row. Leave adjacent actions outside the scrolling area. Show a subtle fade and chevron only at edges with more tabs. Opening a link, changing the selection, or resizing should reveal the active label and underline without moving the page. Swiping or using the chevrons should leave the selection unchanged. Keep keyboard focus distinct from the underline and respect reduced motion. In Flows, use the available content width to decide when search and scope can sit beside the tabs and when run details fit in columns.

Applied list filters follow the shared Tasks/Epics pattern: a row below the toolbar with a field label, operator, editable value, individual remove action, and Clear all. These functional pills are an explicit exception to the decorative-chip rule. Keep Owner first when present. Option selectors use the shared dropdown with 13px content text, centralized search spacing, and search shown only when needed for overflow or an explicit typing workflow. Group by keeps its label inside the trigger and remains separate from applied filters. See [Dropdowns and applied filters](helpin-components.md#dropdowns-and-applied-filters) for the component contract.

### Actions

- Default to one filled primary button per view. A second is reserved for distinct, independently important tasks. Use text, icon, or underline actions for the rest, with clear hover and focus states.
- Icon action: 15px centralized icon, 6px radius, 6px padding, tertiary ink, warm hover/focus background.
- Text action: icon plus 12.5–13px label, no border or filled background.
- Use the centralized `Button` at `size="sm"` for dark actions. Keep its standard geometry (`h-8`, `px-3`, `text-sm`, `rounded-4xl`) and apply the Quiet action color.
- Detail-header action: use the centralized responsive action. Below `sm`, it is a 32px round icon control with an accessible label; from `sm` upward it returns to the appropriate text or dark-action presentation.
- Underline control: borderless with a 1px field underline that darkens on hover and becomes 2px on focus.
- Search control: use centralized `QuietSearchInput`, which retains the Skill Catalog's compact bordered field and leading icon. Search is not an underline control.

### Property rows

For PM detail rails, preserve Epic's compact `DetailMetadataRow` presentation: 12px muted property labels and a 16px icon / 72px label / remaining-value grid. Preserve semantic option colors inside the dropdown as well as in its selected trigger. The generic property-row pattern below applies to other surfaces.

Use icon → fixed label column → truncating value. Rows are 7px vertically padded and receive only a warm row hover. Empty values show the action prompt in muted text; the field itself is the affordance. Group property rows with light bottom hairlines.

Relationship picker dialogs grow responsively from a viewport-bounded mobile width to 576px at `sm`, 672px at `lg`, and 768px at `xl`. Search results scroll vertically inside the dialog; rows and their text containers use `min-width: 0`, hide horizontal overflow, and truncate long names/details. Never let unbounded result text force the dialog or row past the overlay.

### List rows

Rows stack actor/meta, title, detail, and provenance. They use 12–13px vertical padding and a light bottom divider. Never allow snippets to run into a wide horizontal metadata strip. A 3px left marker means selected/current, blocker/overdue, or positive; do not add margins to the marker.

### Sections

Sections are full-width and stacked. A section header contains an optional 15px icon, eyebrow, inline count, spacer, and quiet action. End sections with a strong divider. Do not create side-by-side section cards.

Settings forms use stacked, subtly bordered sections with clear headers and consistent internal padding. Their boundaries communicate related controls and disclosure state; retain them when simplifying content. Use primary text and semibold weight for section headings, including collapsed headings, rather than muted placeholder styling. Follow [Settings section composition](helpin-components.md#settings-section-composition) for shared components, default disclosure behavior, and reference pages.

### Inputs and editors

PM descriptions use the same display, edit affordance, divider editor, and Cancel/Done components as Epic detail. These are description controls, separate from conversation composers; see [PM detail composition](helpin-components.md#pm-detail-composition).

Form inputs are borderless and transparent. Form dialogs default to Create Deal’s `QuietUnderlineInput` and full-width underline selectors; emphasize the bottom border on focus rather than outlining or filling the whole field. Use an adjacent underline or divider as the visible focus surface. Search fields are the deliberate exception: use `QuietSearchInput` so every product search inherits the Skill Catalog's recognizable compact bordered treatment. Keep TipTap, form, select, popover, and dialog behavior in existing Helpin components; select their plain, divider, line, or borderless presentation when available.

Human-authored conversation composers are the deliberate editor exception. Support replies define the reference contract; task and epic comments and CRM email bodies/replies consume its centralized primitives: a 12px-radius hairline shell, borderless rich-text surface, full formatting toolbar, shortcut hint, AI rewrite menu when permitted, attachment affordance when supported, and one compact dark send action. The emphasized state preserves Support's established blue border exactly: `border-blue-500 dark:border-blue-400`, with no added ring or surface lift; internal Support notes retain their semantic amber border. Product areas keep their own drafts, recipients, mentions, uploads, permissions, and send behavior. Docs comments remain on their document-anchored presentation unless a product decision explicitly migrates them.

### Timeline and activity

Use a single 1px vertical line and 7px dots for step timelines. Every step starts with its outcome or finding; machinery is demoted behind disclosure in 11.5px monospace. For table-like activity, use hairline headers and stacked rows rather than cards.

### Charts

Use straight segments and square markers for line charts. Always show isolated points, including a single observation or a value between gaps in the series.

### Provenance

Anything derived—AI summaries, enrichment, signals, or synchronized content—must say what it is based on. Use a `Based on` source list, a 5px positive dot plus `View source`, or source and drill-in link in the row meta line. Do not wrap provenance in a green-tinted container.

### Empty states

For a full-page list with no matches, use `QuietFilteredEmptyState` in the space below the toolbar and applied filters. Center the text horizontally. Place the group about 43% down the results area, with a maximum lift of 56px from center. Center it vertically in short panes and allow scrolling. Keep the search and active filters visible. Label the recovery button for what it clears. Show a load error with Retry when a request fails.

Hide sections that do not apply. For setup prompts and embedded empty states, show a left-aligned 14px/500 title, one 13px/1.6 explanation, and any useful progress rule or hairline list of what the feature watches for. Offer an add action only when the user can supply the missing data. For other blockers, show an available remedy such as “Clear filters” or “Connect inbox” as an underline action. Use plain status text when the user can only monitor or lacks permission. Avoid centered illustrations, apologies, and decorative icon wells.

### Chat

Use bubbles only for genuine turn-taking. Inbound is warm hover neutral and outbound is row-hover neutral; both use 12px radius and left-aligned text. Conversation composers use the centralized composer primitives, with an avatar when the surrounding thread identifies the sender, a borderless editor, hairline toolbar, sending identity where relevant, shortcut hint, and a single dark send action.

## Production build rules

- React components and typed props replace prototype custom elements and state toggles.
- Tailwind v4 semantic utilities replace inline styles.
- `@/lib/icons` and `@/lib/pmIcons` replace CDN Lucide imports.
- Repeated rows use normal React mapping with stable domain IDs.
- Variants use props, CVA, or existing domain presentation variants.
- Prototype populated/empty toggles are never shipped as product controls.

## Anti-patterns

Do not introduce bordered data-entry inputs, rounded field boxes, decorative section cards outside the settings pattern, decorative pills/chips for ordinary status or filter tabs, tinted enrichment cards, blue focus treatments outside the shared conversation-composer exception, blue send buttons, centered empty illustrations, raw function names without an outcome sentence, emoji, gradients, ornamental metrics, or more than two dark actions per screen. Preserve the functional exceptions above, including shared settings sections. Do not flatten meaningful settings groups to satisfy the general preference for fewer containers.
