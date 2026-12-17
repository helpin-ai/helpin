import { useState, type FormEvent, type ReactNode } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'

import { QuietEmptyState, QuietPageHeader, QuietSearchInput, QuietUnderlineInput } from '@/components/design-system/quiet'
import { Label } from '@/components/ui/label'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'

import { AdminActionDialog } from '../components/AdminActionDialog'
import { AdminAction, AdminLink, Facts, FilterTabs, SectionTitle } from '../components/AdminParts'
import {
  adminKeys,
  useAdminCan,
  useConversationDiagnostics,
  useEmailDiagnostics,
  useEmailPauses,
  useEmailQueue,
  useInboundEmail,
  useInboundEmails,
  useWebhookEvent,
  useWebhookEvents,
} from '../hooks/useAdmin'
import { adminApi, type EmailWebhookEvent } from '../lib/adminApi'
import { errorMessage, formatDateTime, yesNo } from '../lib/format'

const mono = (value?: string | null) => (value ? <span className="font-mono text-[12px]">{value}</span> : null)

function Status({ loading, error, children }: { loading: boolean; error: unknown; children: ReactNode }) {
  if (error) {
    return (
      <p role="alert" className="text-sm text-quiet-accent">
        {errorMessage(error)}
      </p>
    )
  }
  if (loading) return <p className="text-sm text-quiet-muted">Loading…</p>
  return <>{children}</>
}

function Pager({ page, totalPages, onPage }: { page: number; totalPages: number; onPage: (page: number) => void }) {
  if (totalPages <= 1) return null
  return (
    <div className="flex items-center gap-4 text-[12.5px] text-quiet-text-secondary">
      <AdminAction onClick={() => onPage(page - 1)} disabled={page <= 1}>
        Previous
      </AdminAction>
      <span>
        Page {page} of {totalPages}
      </span>
      <AdminAction onClick={() => onPage(page + 1)} disabled={page >= totalPages}>
        Next
      </AdminAction>
    </div>
  )
}

function Json({ value }: { value: unknown }) {
  let text = typeof value === 'string' ? value : JSON.stringify(value, null, 2)
  if (typeof value === 'string') {
    try {
      text = JSON.stringify(JSON.parse(value), null, 2)
    } catch {
      // Not JSON; show as sent.
    }
  }
  return (
    <pre className="max-h-[480px] overflow-auto whitespace-pre-wrap break-all border-y border-quiet-divider-light py-3 font-mono text-[11.5px] text-quiet-text-secondary">
      {text}
    </pre>
  )
}

type InboundStatus = 'attention' | 'processing' | 'recovered' | 'all'

export function InboundEmailsPage() {
  const [status, setStatus] = useState<InboundStatus>('attention')
  const [query, setQuery] = useState('')
  const [draft, setDraft] = useState('')
  const [page, setPage] = useState(1)
  const { data, isLoading, error } = useInboundEmails(status, query, page)
  const totalPages = data ? Math.max(1, Math.ceil(data.total / Math.max(1, data.per_page))) : 1
  const search = (event: FormEvent) => {
    event.preventDefault()
    setQuery(draft.trim())
    setPage(1)
  }

  return (
    <div className="space-y-5">
      <QuietPageHeader title="Inbound email" description={data ? `${data.attention_count} need attention` : undefined} />
      <div className="flex flex-wrap items-center gap-4">
        <form onSubmit={search} role="search" className="w-full max-w-md">
          <QuietSearchInput aria-label="Search inbound email" placeholder="Search sender, subject or recipient" value={draft} onChange={(event) => setDraft(event.target.value)} />
        </form>
        <FilterTabs
          label="Inbound status"
          value={status}
          options={[
            ['attention', 'Needs attention'],
            ['processing', 'Processing'],
            ['recovered', 'Recovered'],
            ['all', 'All'],
          ]}
          onChange={(next) => {
            setStatus(next)
            setPage(1)
          }}
        />
      </div>
      <Status loading={isLoading} error={error}>
        {data?.entries?.length ? (
          <>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Received</TableHead>
                  <TableHead>From</TableHead>
                  <TableHead>Subject</TableHead>
                  <TableHead>Workspace</TableHead>
                  <TableHead>Status</TableHead>
                  <TableHead>Attempts</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {data.entries.map((entry) => (
                  <TableRow key={entry.id}>
                    <TableCell className="whitespace-nowrap text-quiet-text-secondary">{formatDateTime(entry.received_at)}</TableCell>
                    <TableCell>{entry.sender_email}</TableCell>
                    <TableCell className="font-medium">
                      <AdminLink to={`/email/inbound/${entry.id}`}>{entry.subject || '(no subject)'}</AdminLink>
                    </TableCell>
                    <TableCell>{entry.workspace_name}</TableCell>
                    <TableCell>{entry.status}</TableCell>
                    <TableCell className="tabular-nums">{entry.attempts}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
            <Pager page={page} totalPages={totalPages} onPage={setPage} />
          </>
        ) : (
          <QuietEmptyState title="Nothing here" description="No inbound email matches this filter." />
        )}
      </Status>
    </div>
  )
}

export function InboundEmailDetailPage({ inboundId }: { inboundId: string }) {
  const queryClient = useQueryClient()
  const can = useAdminCan()
  const { data: email, isLoading, error } = useInboundEmail(inboundId)
  const [conversationQuery, setConversationQuery] = useState('')
  const [conversationId, setConversationId] = useState('')
  const [recovering, setRecovering] = useState(false)
  const canRecover = email && email.status !== 'completed' && email.status !== 'processing' &&
    !(email.status === 'pending' && email.recovery_requested_at)
  const conversations = useQuery({
    queryKey: [...adminKeys.inboundEmail(inboundId), 'conversations', conversationQuery],
    queryFn: () => adminApi.inboundConversations(inboundId, conversationQuery),
    enabled: recovering && !!email?.requires_destination,
  })

  return (
    <Status loading={isLoading} error={error}>
      {email ? (
        <div>
          <QuietPageHeader
            navigation={<AdminLink to="/email/inbound" className="text-[12.5px] text-quiet-text-tertiary hover:text-quiet-text-primary">← Inbound email</AdminLink>}
            title={email.subject || '(no subject)'}
            description={email.sender_email}
            actions={canRecover && can('admin.email_ops.write') ? <AdminAction onClick={() => setRecovering(true)}>Recover</AdminAction> : null}
          />
          <SectionTitle>Details</SectionTitle>
          <Facts
            items={[
              ['Status', email.status],
              ['From', `${email.sender_name} <${email.sender_email}>`],
              ['To', email.recipient],
              ['Workspace', email.workspace_name],
              ['Received', formatDateTime(email.received_at)],
              ['Attempts', String(email.attempts)],
              ['Needs a destination', yesNo(email.requires_destination)],
              ['Last error', email.last_error],
              ['Not delivered because', email.not_delivered_reason],
              ['Recovery requested', email.recovery_requested_at ? `${formatDateTime(email.recovery_requested_at)} · ${email.recovery_actor_name ?? ''}` : null],
              ['Receipt id', mono(email.id)],
              ['In reply to', mono(email.in_reply_to)],
              ['Provider id', mono(email.provider_id)],
            ]}
          />
          <AdminAction
            onClick={async () => {
              try {
                await navigator.clipboard.writeText(
                  `Receipt: ${email.id}\nProvider message: ${email.provider_id}\nStatus: ${email.status}\nAttempts: ${email.attempts}\nLast error: ${email.last_error || 'None'}`,
                )
                toast.success('Diagnostics copied')
              } catch {
                toast.error('Could not copy. Select the receipt ID to copy it manually.')
              }
            }}
          >
            Copy diagnostics
          </AdminAction>
          {email.destination ? (
            <>
              <SectionTitle>Destination</SectionTitle>
              <Facts
                items={[
                  ['Conversation', `#${email.destination.display_id} ${email.destination.subject}`],
                  ['Workspace', email.destination.workspace_name],
                  ['Customer', `${email.destination.customer_name} <${email.destination.customer_email}>`],
                ]}
              />
            </>
          ) : null}
          <SectionTitle>Attachments</SectionTitle>
          {!email.attachments?.length ? (
            <p className="text-sm text-quiet-muted">None.</p>
          ) : (
            <ul className="space-y-1 text-sm">
              {email.attachments.map((attachment) => (
                <li key={attachment.id}>
                  <a href={adminApi.inboundAttachmentUrl(email.id, attachment.id)} download className="underline-offset-2 hover:underline">
                    {attachment.name}
                  </a>{' '}
                  <span className="text-[12px] text-quiet-muted">
                    {attachment.content_type} · {Math.ceil(attachment.size / 1024)} KB
                  </span>
                </li>
              ))}
            </ul>
          )}
          <SectionTitle>Message</SectionTitle>
          <pre className="whitespace-pre-wrap break-words text-sm leading-[1.6]">{email.body}</pre>

          <AdminActionDialog<{ status: string }>
            open={recovering}
            onOpenChange={(open) => {
              setRecovering(open)
              if (!open) setConversationId('')
            }}
            title="Recover inbound email"
            description="Queues this email to be processed again. Pick a conversation to deliver it to, or retry routing."
            canSubmit={!!canRecover && (!email.requires_destination || !!conversationId)}
            confirmLabel="Recover"
            onSubmit={(reason) => adminApi.recoverInbound(email.id, reason, email.requires_destination ? conversationId : undefined)}
            onSuccess={() => {
              void queryClient.invalidateQueries({ queryKey: [...adminKeys.all, 'inbound'] })
              void queryClient.invalidateQueries({ queryKey: adminKeys.inboundEmail(inboundId) })
              toast.success('Recovery queued')
            }}
          >
            {email.requires_destination && <div className="space-y-2">
              <Label htmlFor="inbound-conversation-search" className="text-sm text-quiet-text-secondary">
                Find a conversation
              </Label>
              <QuietUnderlineInput
                id="inbound-conversation-search"
                value={conversationQuery}
                placeholder="Customer email or subject"
                onChange={(event) => setConversationQuery(event.target.value)}
              />
              <fieldset className="max-h-48 space-y-1 overflow-auto text-sm">
                <legend className="sr-only">Destination</legend>
                {(conversations.data ?? []).map((conversation) => (
                  <label key={conversation.id} className="flex items-center gap-2">
                    <input
                      type="radio"
                      name="inbound-destination"
                      checked={conversationId === conversation.id}
                      onChange={() => setConversationId(conversation.id)}
                    />
                    <span className="truncate">
                      #{conversation.display_id} {conversation.subject} · {conversation.workspace_name} · {conversation.customer_email}
                    </span>
                  </label>
                ))}
              </fieldset>
            </div>}
          </AdminActionDialog>
        </div>
      ) : null}
    </Status>
  )
}

export function EmailQueuePage() {
  const { data, isLoading, error } = useEmailQueue()
  return (
    <div className="space-y-5">
      <QuietPageHeader title="Email queue" description={data ? `${data.total} waiting` : undefined} />
      <Status loading={isLoading} error={error}>
        {data?.entries?.length ? (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Sends at</TableHead>
                <TableHead>Customer</TableHead>
                <TableHead>Subject</TableHead>
                <TableHead>Messages</TableHead>
                <TableHead>Status</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {data.entries.map((entry) => (
                <TableRow key={entry.conversation_id}>
                  <TableCell className="whitespace-nowrap text-quiet-text-secondary">{formatDateTime(entry.fire_at)}</TableCell>
                  <TableCell>{entry.customer_email}</TableCell>
                  <TableCell>
                    <AdminLink to={`/email/diagnostics?conversation=${encodeURIComponent(entry.conversation_id)}`}>{entry.subject || '(no subject)'}</AdminLink>
                  </TableCell>
                  <TableCell>
                    <details>
                      <summary>{entry.message_count} queued</summary>
                      <p>{entry.customer_name} · {entry.workspace_id} · {entry.delay_remaining_secs}s remaining</p>
                      {(entry.messages ?? []).map((message) => (
                        <p key={message.id}>{formatDateTime(message.created_at)} · {message.sender_display_name || 'Agent'} · {message.content}</p>
                      ))}
                    </details>
                  </TableCell>
                  <TableCell>{entry.status}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        ) : (
          <QuietEmptyState title="The queue is empty" description="No support emails are waiting to be sent." />
        )}
      </Status>
    </div>
  )
}

function EmailPauses({ query }: { query: ReturnType<typeof useEmailPauses> }) {
  const can = useAdminCan()
  const [selected, setSelected] = useState<string>()
  const { data, error, refetch } = query
  const incident = data?.find(item => item.id === selected)
  const mayRestore = can('admin.email_ops.write')
  if (error) return <p role="alert">Could not load paused senders. <AdminAction onClick={() => void refetch()}>Retry</AdminAction></p>
  if (!data?.length) return null
  return (
    <>
      <SectionTitle>Outgoing email paused</SectionTitle>
      {data.map(pause => (
        <div key={pause.id} className="flex flex-wrap items-center justify-between gap-3 border-b py-3 text-sm">
          <div className="min-w-0 break-words">
            <p className="font-medium">{pause.workspace_name || pause.workspace_id} · {formatDateTime(pause.created_at)}</p>
            <p>{pause.reason === 'burst' ? `${pause.burst} hard bounces in 10 minutes` : `${pause.bounced} hard bounces out of ${pause.sent} recipient deliveries`}</p>
            <p className="text-xs text-quiet-text-secondary">Incident {pause.id}</p>
          </div>
          {mayRestore && <AdminAction onClick={() => setSelected(pause.id)}>Restore sending</AdminAction>}
        </div>
      ))}
      {mayRestore && incident && (
        <AdminActionDialog<{ status: string }>
          key={incident.id}
          open
          onOpenChange={open => { if (!open) setSelected(undefined) }}
          title="Restore outgoing email?"
          description={
            <>
              Resume sending for <strong>{incident.workspace_name || incident.workspace_id}</strong> and any other
              workspaces in its organization. Monitoring restarts now. Blocked addresses stay blocked. No messages will be resent.
            </>
          }
          confirmLabel="Restore sending"
          onSubmit={reason => adminApi.restoreEmail(incident.id, reason)}
          onSuccess={() => {
            setSelected(undefined)
            toast.success('Email sending restored.')
            void refetch()
          }}
        />
      )}
    </>
  )
}

export function EmailDiagnosticsPage() {
  const initial = typeof window === 'undefined' ? '' : new URLSearchParams(window.location.search).get('conversation') ?? ''
  const { data, isLoading, error, refetch, isFetching } = useEmailDiagnostics()
  const pauses = useEmailPauses()
  const [draft, setDraft] = useState(initial)
  const [conversationId, setConversationId] = useState(initial)
  const conversation = useConversationDiagnostics(conversationId)

  return (
    <div>
      <QuietPageHeader title="Email diagnostics" actions={<AdminAction disabled={isFetching || pauses.isFetching} onClick={() => { void refetch(); void pauses.refetch() }}>Refresh</AdminAction>} />
      <EmailPauses query={pauses} />
      <SectionTitle>Conversation</SectionTitle>
      <form
        role="search"
        className="max-w-md"
        onSubmit={(event) => {
          event.preventDefault()
          setConversationId(draft.trim())
        }}
      >
        <QuietSearchInput aria-label="Conversation id" placeholder="Conversation id" value={draft} onChange={(event) => setDraft(event.target.value)} />
      </form>
      {conversationId ? (
        <div className="mt-3">
          <Status loading={conversation.isLoading} error={conversation.error}>
            <Json value={conversation.data} />
          </Status>
        </div>
      ) : null}
      <Status loading={isLoading} error={error}>
        {data ? (
          <>
            {data.inbound_backlog ? (
              <>
                <SectionTitle>Inbound backlog</SectionTitle>
                <Facts
                  items={[
                    ['Waiting', String(data.inbound_backlog.waiting)],
                    ['Retrying', String(data.inbound_backlog.retrying)],
                    ['Oldest waiting since', formatDateTime(data.inbound_backlog.oldest_waiting_since)],
                    ['Delayed', yesNo(data.inbound_backlog.delayed)],
                  ]}
                />
              </>
            ) : null}
            <SectionTitle>Configuration</SectionTitle>
            <Facts items={Object.entries(data.config).map(([key, value]) => [key, typeof value === 'boolean' ? yesNo(value) : value])} />
            <SectionTitle>Email log counts</SectionTitle>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Direction</TableHead>
                  <TableHead>Status</TableHead>
                  <TableHead>Count</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {(data.log_counts ?? []).map((row) => (
                  <TableRow key={`${row.direction}-${row.status}`}>
                    <TableCell>{row.direction}</TableCell>
                    <TableCell>{row.status}</TableCell>
                    <TableCell className="tabular-nums">{row.count}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
            <SectionTitle>Recent emails</SectionTitle>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>When</TableHead>
                  <TableHead>Direction</TableHead>
                  <TableHead>To</TableHead>
                  <TableHead>Subject</TableHead>
                  <TableHead>Status</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {(data.recent_logs ?? []).map((log) => (
                  <TableRow key={log.id}>
                    <TableCell className="whitespace-nowrap text-quiet-text-secondary">{formatDateTime(log.created_at)}</TableCell>
                    <TableCell>{log.direction}</TableCell>
                    <TableCell>{log.to_email}</TableCell>
                    <TableCell>{log.subject}</TableCell>
                    <TableCell>{log.status}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
            <SectionTitle>Recent webhooks</SectionTitle>
            <WebhookTable events={data.recent_webhooks} />
          </>
        ) : null}
      </Status>
    </div>
  )
}

function WebhookTable({ events }: { events: EmailWebhookEvent[] }) {
  if (!events?.length) return <p className="text-sm text-quiet-muted">None.</p>
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Received</TableHead>
          <TableHead>Provider</TableHead>
          <TableHead>Event</TableHead>
          <TableHead>Message</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {events.map((event) => (
          <TableRow key={event.id}>
            <TableCell className="whitespace-nowrap text-quiet-text-secondary">{formatDateTime(event.received_at || event.created_at)}</TableCell>
            <TableCell>{event.provider}</TableCell>
            <TableCell className="font-medium">
              <AdminLink to={`/email/webhooks/${event.id}`}>{event.event_type}</AdminLink>
            </TableCell>
            <TableCell>{mono(event.postmark_message_id)}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

export function WebhookEventsPage() {
  const [page, setPage] = useState(1)
  const [provider, setProvider] = useState('')
  const [eventType, setEventType] = useState('')
  const [draftProvider, setDraftProvider] = useState('')
  const [draftType, setDraftType] = useState('')
  const { data, isLoading, error } = useWebhookEvents(page, provider, eventType)
  return (
    <div className="space-y-5">
      <QuietPageHeader title="Email webhooks" />
      <form
        className="flex flex-wrap items-end gap-4"
        onSubmit={(event) => {
          event.preventDefault()
          setProvider(draftProvider.trim())
          setEventType(draftType.trim())
          setPage(1)
        }}
      >
        <div className="space-y-1">
          <Label htmlFor="webhook-provider" className="text-[12.5px] text-quiet-text-secondary">
            Provider
          </Label>
          <QuietUnderlineInput id="webhook-provider" value={draftProvider} placeholder="postmark" onChange={(event) => setDraftProvider(event.target.value)} />
        </div>
        <div className="space-y-1">
          <Label htmlFor="webhook-type" className="text-[12.5px] text-quiet-text-secondary">
            Event type
          </Label>
          <QuietUnderlineInput id="webhook-type" value={draftType} placeholder="bounce" onChange={(event) => setDraftType(event.target.value)} />
        </div>
        <AdminAction type="submit">Filter</AdminAction>
      </form>
      <Status loading={isLoading} error={error}>
        {data ? (
          <>
            <WebhookTable events={data.data} />
            <Pager page={data.page} totalPages={data.total_pages} onPage={setPage} />
          </>
        ) : null}
      </Status>
    </div>
  )
}

export function WebhookEventDetailPage({ eventId }: { eventId: string }) {
  const { data: event, isLoading, error } = useWebhookEvent(eventId)
  const can = useAdminCan()
  const client = useQueryClient()
  const [confirming, setConfirming] = useState<string>()
  const address = can('admin.email_ops.write') ? event?.reactivation_address : undefined
  return (
    <Status loading={isLoading} error={error}>
      {event ? (
        <div>
          <QuietPageHeader
            navigation={<AdminLink to="/email/webhooks" className="text-[12.5px] text-quiet-text-tertiary hover:text-quiet-text-primary">← Email webhooks</AdminLink>}
            title={event.event_type}
            description={event.provider}
            actions={address ? (
              <AdminAction onClick={() => setConfirming(event.id)}>Reactivate in Postmark</AdminAction>
            ) : null}
          />
          {address && (
            <AdminActionDialog<{ status: string }>
              key={event.id}
              open={confirming === event.id}
              onOpenChange={(open) => setConfirming(open ? event.id : undefined)}
              title="Reactivate in Postmark?"
              description={
                <>
                  Allow delivery to <strong className="break-all">{address}</strong> across all workspaces sharing this stream.
                  Workspace blocks stay in place. No email will be sent.
                </>
              }
              confirmLabel="Reactivate"
              onSubmit={(reason) => adminApi.reactivateBounce(event.id, reason, address)}
              onSuccess={() => {
                toast.success('Postmark allows delivery. Unblock the address in Support or CRM.')
                void client.invalidateQueries({ queryKey: adminKeys.webhookEvent(event.id) })
              }}
            />
          )}
          <SectionTitle>Details</SectionTitle>
          <Facts
            items={[
              ['Received', formatDateTime(event.received_at || event.created_at)],
              ['Workspace', mono(event.workspace_id)],
              ['Conversation', mono(event.conversation_id)],
              ['Message id', mono(event.postmark_message_id)],
              ['Stream', event.message_stream],
            ]}
          />
          <SectionTitle>Payload</SectionTitle>
          <Json value={event.raw_payload} />
        </div>
      ) : null}
    </Status>
  )
}
