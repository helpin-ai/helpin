# Widget quick options

This is the working plan for adding quick-option buttons to the chat widget. Today the widget opens with a greeting and leaves visitors to work out what to type. Workspaces will configure a few buttons, such as **Talk to sales** or **Partnerships and affiliates**. Visitors see them above the launcher before they open the widget and again under the greeting once it's open. A click starts a conversation that is already in the right inbox and tagged.

Phase 1 is built on `feat/widget-quick-options`. Phases 2 and 3 get their own detailed plans once phase 1 ships.

## What exists today

Checked against `develop` on 2026-12-05.

| Area | State |
| --- | --- |
| Button component | `packages/widget-core/src/components/QuickReplies.tsx` has tests and CSS but nothing renders it. The SDK always passes `[]`, and the component only appears in `MessagesView`, not in `ConversationView` where the greeting lives. |
| Greeting | `SupportInboxSettings.WelcomeMessage`, one language, stored in the JSONB `support_widget_installations.settings` (one widget per workspace). The widget draws it on the client (`ConversationView.tsx`, id `__intro__`). It is never saved as a message. |
| First open | `open()` in `sdk-js/src/core/widget.ts` sends a first-time visitor straight to the conversation view, past Home. Later opens return to the last view. |
| Sending | `handleSendMessage` queues the message in `pendingOutgoingMessages` (kept in session storage) and flushes it once the socket connects. A first message sends `conversation:new` and then `message:send {content, attachment_ids}`. |
| Email capture | The email form replaces the composer only after an AI reply or before a handoff (`ConversationView.tsx`, `showEmailForm`). It never blocks the first message. |
| Inbox at creation | `createWidgetConversation` calls `maybeApplyMailboxRoutingForChannel`, which already accepts an explicit inbox. It then sets the owner and flow state from that inbox (`determineMailboxOwner`). `sanitizeMailboxSelection` returns an error for a missing or inactive inbox. |
| AI or person | Each inbox decides. If it auto-assigns (round robin or assignment members), a teammate owns the conversation at creation and the AI stays out. If its AI replies are off, the AI doesn't answer (`SupportAIReplyAllowed`). Otherwise the workspace's AI agent answers first. |
| Triage | Post-message triage only auto-moves conversations still in the shared or default inbox (`shouldAutoMove`, `mailboxIsSharedOrDefault`). AI escalation, however, prefers triage's suggestion over the conversation's current inbox (`resolveEscalationMailbox`), and no test covers that choice. |
| Pickers | `frontend/src/components/support/MacroActionsEditor.tsx` already has inbox and tag pickers. |

## Phase 1: configured options, routing and closed-state bubble

### Behaviour

**Options.** Each workspace configures up to 4 options. An option has a label (1 to 40 characters), an optional inbox, and optional tags. With no inbox, the conversation follows default routing; the tags still apply.

**Widget closed.** For a visitor who has no conversations yet, the greeting and the options appear as stacked pills in a bubble above the launcher.
- Clicking a pill opens the widget, posts the label as the visitor's first message and routes the conversation.
- Clicking the greeting or the launcher opens the widget.
- The bubble goes away for the rest of the browser session once the visitor opens the widget or dismisses it with ×.
- It waits until the visitor's conversations have loaded, so it never flashes up and disappears for a returning visitor.
- It doesn't show on screens narrower than 480px or when the launcher is hidden.
- An admin toggle, **Show options above the launcher when closed**, is on by default.

**Widget open.** On the first-open conversation view, the same options appear as stacked full-width pills between the greeting and the composer until the visitor sends something. Typing hides them, and that conversation follows default routing. Visitors who go back to Home and start a new conversation see them again.

**Who answers.** The workspace's existing AI agent answers every option. It sees the label as the first message, so it knows the intent. Whether the AI answers first or a teammate gets the chat straight away is decided by the target inbox's own settings (assignment mode and AI replies), so phase 1 adds no AI setting per option.

**Handoff.** A conversation routed to Sales stays in Sales when the AI hands it to a person. See the escalation change below.

**Reporting.** The tag an option adds is enough for this phase.

**Stale config.** The SDK caches widget config for 10 minutes. If a visitor clicks an option that was since deleted, or whose inbox was archived, the message still goes through and follows default routing. Deleted tags are skipped.

### Checklist

- [x] **Settings.** Add `quick_options` (list of `{id, label, mailbox_id, tag_ids}`) and `quick_options_show_when_closed` to `SupportInboxSettings`, its patch DTO and the merge. Keep option IDs stable across saves. Reject more than 4 options, empty labels and labels over 40 characters, and inbox or tag IDs that don't belong to the workspace.
  - The editor creates each option's UUID, because settings autosave never reloads the form from the response. The server keeps a valid, unrepeated UUID and replaces anything else.
  - Only inboxes and tags that are new compared with the saved options are checked. One archived or deleted after it was saved doesn't block unrelated saves; sending skips it.
- [x] **Public config.** Expose `{id, label}` and the toggle through `buildWidgetConfigResponse` and the shared `widget-config.ts` type. Inbox and tag IDs stay on the server.
- [x] **Server routing.** Add an optional `quick_option_id` to `WidgetMessageSendData`.
  - When `WidgetCreateMessage` creates a new conversation, look the option up in the stored settings and pass its inbox to `maybeApplyMailboxRoutingForChannel` as the explicit inbox. If that inbox is missing or inactive, fall back to default routing instead of failing the message.
  - After the conversation is created, add the option's tags and skip any that no longer exist.
  - Ignore the ID on existing conversations and when it's unknown.
- [x] **Escalation.** In `resolveEscalationMailbox`, keep the current inbox when it is active and isn't the shared or default inbox, before asking triage. This is the same rule auto-move already follows. It also changes escalation for conversations a teammate or an email address put in a specific inbox, which now stay there too. Add tests for both branches.
- [x] **SDK.** Carry `quickOptionId` through `handleSendMessage` and `PendingOutgoingMessage`, including the session-storage copy, so routing survives a reconnect or reload. A pill click starts a new conversation.
- [x] **Widget open state.** Change `QuickReplies` to take `{id, label}[]` and stacked styling, and render it in `ConversationView` while there's no visitor message.
- [x] **Widget closed state.** Add a bubble next to `WidgetLauncher` with the avatar, the greeting (via `resolveWelcomeMessage`), the pills and a dismiss button. Store the dismissal in session storage. Make it keyboard reachable and label it for screen readers.
- [x] **Admin.** Add a quick-options editor under the welcome message in `ChatGeneralTab`, with label, inbox and tags reusing the `MacroActionsEditor` pickers, plus the toggle. Show the pills in `WidgetPreview`.
- [x] **Tests.**
  - Go: settings validation; routing for a known option, an unknown ID and an archived inbox; the escalation rule.
  - widget-core: pill clicks in the open view and in the closed bubble; pills hiding after the first message.
  - sdk-js: `quick_option_id` reaches `message:send` after a reconnect.

### Not in phase 1

- Link buttons, a priority per option and an AI agent per option. Each would be an additive field on the option.
- Routing through the HTTP `POST /widget/messages` endpoint. The SDK sends over the WebSocket, so HTTP callers get default routing.
- Translated labels. The greeting is single-language today, and the options match it.

## Phase 2: different options per page (later)

Show different options and greeting text depending on the page the visitor is on, for example **Talk to sales** on `/pricing` and **Report a problem** in the docs. Likely shape: an optional URL-match rule on each option, or option sets keyed by URL pattern, evaluated in the widget against `page_url`. This needs its own detailed plan.

## Phase 3: AI-suggested follow-up buttons (later)

After an AI answer, offer two or three likely next steps as buttons, such as **Book a demo** or **Talk to a person**. This needs a structured field in the AI reply contract (`AIResponseContract` is text-only today), an allowlisted metadata field in `PublicWidgetMetadata`, and rendering under the AI message. Decide whether suggestions are free text, picked from the configured options, or both. This needs its own detailed plan.
