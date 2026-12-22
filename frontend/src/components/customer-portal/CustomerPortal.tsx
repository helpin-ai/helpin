import { PortalRatingCard } from './PortalRatingCard'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/design-system/quiet-dropdown-select'
import { PortalCCEditor, PortalRequestCC } from './PortalCCEditor'
import { usePortalCCOptions } from './usePortalCCOptions'
import { PortalRequestTypeFields, PortalRequestTypePicker } from './PortalRequestTypeFields'
import { portalFieldsForSubmit, type PortalFieldValues } from '@/lib/portalRequestFields'
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type FormEvent,
  type ReactNode,
} from 'react'
import { Link, Outlet, useNavigate, useRouterState } from '@tanstack/react-router'
import {
  QuietBreadcrumbs,
  QuietConversationComposer,
  QuietComposerEditorSurface,
  QuietEmptyState,
  QuietMetaLine,
  QuietPageHeader,
  QuietPrimaryAction,
  QuietTextAction,
  QuietUnderlineInput,
  QuietUnderlineTextarea,
} from '@/components/design-system/quiet'
import { Label } from '@/components/ui/label'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'
import { PortalActivityRow, PortalMessage } from './PortalConversation'
import { PortalFrame, type PortalFrameWidth } from './PortalFrame'
import { portalPublicRedirect } from './portalPaths'
import { PortalRequestTable, RequestStatusText } from './PortalRequestTable'
import { COPIED_SCOPE, MINE_SCOPE, usePortalRequestScope } from './portalRequestScope'
import { requestNumber } from './portalRequestFormat'
import { formatPortalRelativeTime, formatPortalReplyBy } from './portalTime'
import { usePortalLiveUpdates } from './usePortalLiveUpdates'
import { PortalAttachmentTray } from './PortalAttachmentTray'
import { pastedFiles, usePortalFileDrop } from './portalFileDrop'
import { usePortalAttachmentUploads } from './usePortalAttachmentUploads'
import { PortalArticleSuggestions } from './PortalArticleSuggestions'
import { PortalHelpArticleView, PortalHelpList } from './PortalHelp'
import { PortalAskAI } from './PortalAssistant'
import { usePortalArticleSuggestions } from './usePortalArticleSuggestions'
import { clearPortalDrafts, usePortalDraft } from './usePortalDraft'
import {
  CustomerPortalApiError,
  customerPortalService,
  type CustomerPortalAttachmentPolicy,
  type CustomerPortalRequestType,
  type CustomerPortalTeam,
  type CustomerPortalConfiguration,
  type CustomerPortalRequest,
  type CustomerPortalRequestDetail,
  type CustomerPortalSession,
} from '@/lib/services/customerPortalService'


// ── Shell and shared pieces ─────────────────────────────────────────────

/** PortalShell frames portal pages with the portal's own branding. */
function PortalShell({ children, account, width = 'prose' }: { children: ReactNode; account?: ReactNode; width?: PortalFrameWidth }) {
  const { configuration } = usePortalOptional()
  const branding = configuration?.branding
  return (
    <PortalFrame name={branding?.name || 'Customer support'} logoUrl={branding?.logo_url} color={branding?.brand_color} account={account} width={width}>
      {children}
    </PortalFrame>
  )
}

function PortalAccount() {
  const { session, signOut } = usePortal()
  return (
    <div className="flex min-w-0 items-center gap-4">
      {session?.customer.email ? (
        <span className="hidden min-w-0 truncate text-[12.5px] text-quiet-text-tertiary sm:block">{session.customer.email}</span>
      ) : null}
      <QuietTextAction onClick={() => void signOut()}>Sign out</QuietTextAction>
    </div>
  )
}

/** PortalField stacks a label above an underline control, as in Quiet form dialogs. */
function PortalField({ id, label, children }: { id: string; label: string; children: ReactNode }) {
  return (
    <div className="min-w-0 space-y-1">
      <Label htmlFor={id} className="text-sm font-medium text-quiet-text-secondary">{label}</Label>
      {children}
    </div>
  )
}

function PortalError({ children, className }: { children: ReactNode; className?: string }) {
  return <p role="alert" className={cn('text-sm text-destructive', className)}>{children}</p>
}

/** PortalDropCue tells the customer a drag over the form will attach files. */
function PortalDropCue({ visible }: { visible: boolean }) {
  if (!visible) return null
  return <p aria-hidden="true" className="text-[12.5px] font-medium text-quiet-text-secondary">Drop files to attach them</p>
}

/**
 * usePortalComposerFiles wires uploads, drop and paste for one portal form.
 * Uploads are disabled when the workspace turns file uploads off.
 */
function usePortalComposerFiles(upload: Parameters<typeof usePortalAttachmentUploads>[0]['upload'], policy: CustomerPortalAttachmentPolicy | undefined, enabled: boolean) {
  const uploads = usePortalAttachmentUploads({ upload, policy })
  const { dragging, dropProps } = usePortalFileDrop(uploads.addFiles, enabled)
  const onPaste = useCallback((event: React.ClipboardEvent) => {
    if (!enabled) return
    const files = pastedFiles(event)
    if (files.length === 0) return
    event.preventDefault()
    uploads.addFiles(files)
  }, [enabled, uploads])
  return { uploads, dragging, dropProps, onPaste }
}

// ── Session context ─────────────────────────────────────────────────────

type PortalStatus = 'loading' | 'unavailable' | 'anonymous' | 'authenticated'

interface PortalContextValue {
  slug: string
  configuration: CustomerPortalConfiguration | null
  session: CustomerPortalSession | null
  status: PortalStatus
  authenticate: (session: CustomerPortalSession) => void
  signOut: () => Promise<void>
  handleSessionError: (error: unknown) => boolean
}

const PortalContext = createContext<PortalContextValue | null>(null)

function usePortal() {
  const context = useContext(PortalContext)
  if (!context) throw new Error('usePortal must be used within CustomerPortalProvider')
  return context
}

// The shell also renders before the provider has a configuration.
function usePortalOptional(): Partial<PortalContextValue> {
  return useContext(PortalContext) ?? {}
}

function PortalLoading() {
  return (
    <PortalShell>
      <div role="status" aria-label="Loading">
        <Skeleton className="h-6 w-48 rounded-sm" />
        <Skeleton className="mt-3 h-4 w-full max-w-sm rounded-sm" />
      </div>
    </PortalShell>
  )
}

export function PortalUnavailable() {
  return (
    <PortalShell>
      <QuietPageHeader
        title="This portal is unavailable"
        description="The customer portal isn’t available right now. Please contact support through your usual channel."
      />
    </PortalShell>
  )
}

export function CustomerPortalProvider({ slug }: { slug: string }) {
  const navigate = useNavigate()
  const pathname = useRouterState({ select: (state) => state.location.pathname })
  const entryPath = useRef(pathname)
  const [configuration, setConfiguration] = useState<CustomerPortalConfiguration | null>(null)
  const [session, setSession] = useState<CustomerPortalSession | null>(null)
  const [status, setStatus] = useState<PortalStatus>('loading')

  const goToSignIn = useCallback(() => {
    setSession(null)
    setStatus('anonymous')
    if (!pathname.endsWith('/sign-in')) {
      void navigate({ to: '/portal/$slug/sign-in', params: { slug }, replace: true })
    }
  }, [navigate, pathname, slug])

  const handleSessionError = useCallback(
    (error: unknown) => {
      if (error instanceof CustomerPortalApiError && error.status === 401) {
        goToSignIn()
        return true
      }
      return false
    },
    [goToSignIn],
  )

  useEffect(() => {
    let active = true

    async function loadPortal() {
      try {
        const nextConfiguration = await customerPortalService.configuration(slug)
        if (!active) return
        if (!nextConfiguration.enabled) {
          setStatus('unavailable')
          return
        }
        // A portal served on the help center is reached there, not in the app.
        const publicPage = portalPublicRedirect(nextConfiguration.public_url, window.location, slug)
        if (publicPage) {
          window.location.replace(publicPage)
          return
        }
        setConfiguration(nextConfiguration)

        // The callback exchanges its own token. A concurrent session check can
        // return 401 after the exchange succeeds and overwrite the new session.
        if (entryPath.current.endsWith('/callback')) {
          setStatus('anonymous')
          return
        }

        try {
          const nextSession = await customerPortalService.session(slug)
          if (!active) return
          setSession(nextSession)
          setStatus('authenticated')
          if (entryPath.current.endsWith('/sign-in')) {
            void navigate({ to: '/portal/$slug', params: { slug }, replace: true })
          }
        } catch (error) {
          if (!active) return
          if (error instanceof CustomerPortalApiError && error.status === 401) {
            setStatus('anonymous')
            if (!entryPath.current.endsWith('/sign-in') && !entryPath.current.endsWith('/callback')) {
              void navigate({ to: '/portal/$slug/sign-in', params: { slug }, replace: true })
            }
            return
          }
          throw error
        }
      } catch {
        if (active) setStatus('unavailable')
      }
    }

    void loadPortal()
    return () => {
      active = false
    }
  }, [navigate, slug])

  const signOut = useCallback(async () => {
    try {
      await customerPortalService.signOut(slug)
    } finally {
      clearPortalDrafts(slug)
      goToSignIn()
    }
  }, [goToSignIn, slug])

  const authenticate = useCallback((nextSession: CustomerPortalSession) => {
    setSession(nextSession)
    setStatus('authenticated')
  }, [])

  const value = useMemo(
    () => ({ slug, configuration, session, status, authenticate, signOut, handleSessionError }),
    [authenticate, configuration, handleSessionError, session, signOut, slug, status],
  )

  if (status === 'loading') return <PortalLoading />
  if (status === 'unavailable') return <PortalUnavailable />

  return (
    <PortalContext.Provider value={value}>
      <Outlet />
    </PortalContext.Provider>
  )
}

// ── Sign in and requests without sign-in ────────────────────────────────

function AnonymousIntakeForm({ slug, fileUploadsEnabled, policy, requestTypes }: { slug: string; fileUploadsEnabled: boolean; policy?: CustomerPortalAttachmentPolicy; requestTypes: CustomerPortalRequestType[] }) {
  const [email, setEmail] = useState('')
  const [token, setToken] = useState('')
  const [subject, setSubject] = useState('')
  const [message, setMessage] = useState('')
  const [requestTypeId, setRequestTypeId] = useState('')
  const [fieldValues, setFieldValues] = useState<PortalFieldValues>({})
  const requestType = requestTypes.find((type) => type.id === requestTypeId) ?? (requestTypes.length === 1 ? requestTypes[0] : undefined)
  const suggestions = usePortalArticleSuggestions(slug, token ? subject : '', token ? message : '')
  const upload = useCallback<Parameters<typeof usePortalAttachmentUploads>[0]['upload']>(
    (file, options) => customerPortalService.uploadAnonymousAttachment(slug, token, file, options),
    [slug, token],
  )
  const { uploads, dragging, dropProps, onPaste } = usePortalComposerFiles(upload, policy, fileUploadsEnabled && Boolean(token))
  const [working, setWorking] = useState(false)
  const [submitted, setSubmitted] = useState(false)
  const [error, setError] = useState<string | null>(null)

  async function start(event: FormEvent) {
    event.preventDefault()
    setWorking(true)
    setError(null)
    try {
      const session = await customerPortalService.startAnonymousIntake(slug, email.trim())
      setToken(session.intake_token)
    } catch {
      setError('Unable to start a request. Please try again.')
    } finally { setWorking(false) }
  }

  async function send(event: FormEvent) {
    event.preventDefault()
    if (uploads.blocked || !token) return
    if (requestTypes.length > 0 && !requestType) {
      setError('Choose what your request is about.')
      return
    }
    const typed = portalFieldsForSubmit(requestType, fieldValues)
    if (typed.error) {
      setError(typed.error)
      return
    }
    setWorking(true)
    setError(null)
    try {
      await customerPortalService.createAnonymousRequest(slug, token, {
        subject: subject.trim(), message: message.trim(), attachment_ids: uploads.attachmentIds, intake: suggestions.intake(),
        ...(requestType ? { request_type_id: requestType.id, fields: typed.fields } : {}),
      })
      setSubmitted(true)
      setToken('')
      uploads.clear()
    } catch (requestError) {
      setError(portalRequestErrorMessage(requestError))
    } finally { setWorking(false) }
  }

  return (
    <section className="mt-10 border-t border-quiet-divider-strong pt-6" aria-labelledby="anonymous-intake-heading">
      <h2 id="anonymous-intake-heading" className="text-[14px] font-semibold text-quiet-text-primary">Send a request without signing in</h2>
      {submitted ? (
        <p className="mt-2 text-sm leading-[1.6] text-quiet-text-tertiary" role="status">Request received. If you get a confirmation email, follow the link to view your request.</p>
      ) : !token ? (
        <form className="mt-4 space-y-5" onSubmit={start}>
          <PortalField id="intake-email" label="Your email address">
            <QuietUnderlineInput id="intake-email" type="email" autoComplete="email" required value={email} onChange={(event) => setEmail(event.target.value)} />
          </PortalField>
          {error ? <PortalError>{error}</PortalError> : null}
          <QuietTextAction type="submit" disabled={working} className="text-sm font-medium text-quiet-text-primary">
            {working ? 'Starting…' : 'Continue'}
          </QuietTextAction>
        </form>
      ) : (
        <form className={cn('-mx-3 mt-1 space-y-5 rounded-lg px-3 py-3 transition-colors', dragging && 'bg-quiet-row-hover')} onSubmit={send} {...dropProps}>
          <p className="text-[12.5px] text-quiet-text-tertiary">
            Requesting as <span className="text-quiet-text-secondary">{email}</span>
            <span aria-hidden="true"> · </span>
            <QuietTextAction type="button" onClick={() => { setToken(''); uploads.clear() }}>Change email</QuietTextAction>
          </p>
          {requestTypes.length > 1 ? (
            <PortalRequestTypePicker types={requestTypes} value={requestType?.id ?? ''} onChange={setRequestTypeId} />
          ) : null}
          <PortalField id="intake-subject" label="Subject">
            <QuietUnderlineInput id="intake-subject" required maxLength={200} value={subject} onChange={(event) => setSubject(event.target.value)} />
          </PortalField>
          <PortalField id="intake-message" label="How can we help?">
            <QuietUnderlineTextarea id="intake-message" required rows={4} className="max-h-none min-h-24" value={message} onPaste={onPaste} onChange={(event) => setMessage(event.target.value)} />
          </PortalField>
          {requestType ? <PortalRequestTypeFields idPrefix="intake" type={requestType} values={fieldValues} onChange={setFieldValues} /> : null}
          <PortalArticleSuggestions slug={slug} articles={suggestions.articles} onOpen={suggestions.recordOpened} />
          <PortalDropCue visible={dragging} />
          {fileUploadsEnabled ? <PortalAttachmentTray uploads={uploads} policy={policy} /> : null}
          {error ? <PortalError>{error}</PortalError> : null}
          <QuietPrimaryAction type="submit" disabled={working || uploads.blocked}>{working ? 'Sending…' : 'Send request'}</QuietPrimaryAction>
        </form>
      )}
    </section>
  )
}

export function CustomerPortalSignIn() {
  const { configuration, slug, status } = usePortal()
  const [email, setEmail] = useState('')
  const [submitted, setSubmitted] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState<string | null>(null)

  async function submit(event: FormEvent) {
    event.preventDefault()
    setSubmitting(true)
    setError(null)
    try {
      await customerPortalService.requestMagicLink(slug, email.trim())
      setSubmitted(true)
    } catch (requestError) {
      setError(
        requestError instanceof CustomerPortalApiError
          ? requestError.message
          : 'We could not send the sign-in link. Please try again.',
      )
    } finally {
      setSubmitting(false)
    }
  }

  if (status === 'authenticated') return null

  return (
    <PortalShell width="form">
      {submitted ? (
        <div role="status">
          <QuietPageHeader
            title="Check your email"
            description={<>If <span className="font-medium text-quiet-text-primary">{email}</span> has access to this portal, a sign-in link is on its way. It works once and expires after 15 minutes.</>}
          />
          <QuietTextAction className="mt-5" onClick={() => setSubmitted(false)}>Use a different email</QuietTextAction>
        </div>
      ) : (
        <>
          <QuietPageHeader title="Sign in to your requests" description="We’ll email you a secure link. No password needed." />
          <form className="mt-8 space-y-6" onSubmit={submit}>
            <PortalField id="portal-email" label="Email address">
              <QuietUnderlineInput
                id="portal-email"
                type="email"
                autoComplete="email"
                required
                value={email}
                onChange={(event) => setEmail(event.target.value)}
                placeholder="you@company.com"
              />
            </PortalField>
            {error ? <PortalError>{error}</PortalError> : null}
            <QuietPrimaryAction type="submit" disabled={submitting}>
              {submitting ? 'Sending link…' : 'Email me a sign-in link'}
            </QuietPrimaryAction>
          </form>
        </>
      )}
      {configuration?.anonymous_intake_enabled ? <AnonymousIntakeForm slug={slug} fileUploadsEnabled={configuration.file_uploads_enabled} policy={configuration.attachments} requestTypes={configuration.request_types ?? []} /> : null}
    </PortalShell>
  )
}

export function CustomerPortalCallback({ token }: { token?: string }) {
  const { authenticate, slug } = usePortal()
  const navigate = useNavigate()
  const [error, setError] = useState(!token)
  // A temporary server failure leaves the link unused, so it can be retried.
  const [temporaryFailure, setTemporaryFailure] = useState(false)
  const [attempt, setAttempt] = useState(0)
  // Sign-in links are single-use. StrictMode and remounts re-run this effect,
  // so every run shares the first exchange instead of spending the link twice.
  const exchange = useRef<{ token: string; attempt: number; session: Promise<CustomerPortalSession> } | null>(null)

  useEffect(() => {
    let active = true
    if (!token) return

    if (exchange.current?.token !== token || exchange.current.attempt !== attempt) {
      exchange.current = { token, attempt, session: customerPortalService.exchangeMagicLink(slug, token) }
    }
    exchange.current.session
      .then((nextSession) => {
        if (!active) return
        authenticate(nextSession)
        void navigate({ to: '/portal/$slug', params: { slug }, replace: true })
      })
      .catch((reason) => {
        if (!active) return
        if (reason instanceof CustomerPortalApiError && reason.status === 401) setError(true)
        else setTemporaryFailure(true)
      })

    return () => {
      active = false
    }
  }, [attempt, authenticate, navigate, slug, token])

  if (temporaryFailure) {
    return (
      <PortalShell width="form">
        <QuietPageHeader title="We couldn’t sign you in right now" description="Something went wrong on our side. Your link still works, so try again in a moment." />
        <QuietPrimaryAction
          className="mt-6"
          onClick={() => {
            setTemporaryFailure(false)
            setAttempt((current) => current + 1)
          }}
        >
          Try again
        </QuietPrimaryAction>
      </PortalShell>
    )
  }

  if (error) {
    return (
      <PortalShell width="form">
        <QuietPageHeader title="This link is no longer valid" description="Sign-in links expire and can only be used once. Request a new link to continue." />
        <QuietPrimaryAction asChild className="mt-6">
          <Link to="/portal/$slug/sign-in" params={{ slug }}>Request a new link</Link>
        </QuietPrimaryAction>
      </PortalShell>
    )
  }

  return (
    <PortalShell width="form">
      <div role="status">
        <QuietPageHeader title="Signing you in…" />
        <Skeleton className="mt-4 h-4 w-full max-w-xs rounded-sm" />
      </div>
    </PortalShell>
  )
}

// ── Requests ────────────────────────────────────────────────────────────

function NewRequestForm({ slug, fileUploadsEnabled, policy, onCancel, onCreated, handleSessionError }: {
  slug: string
  fileUploadsEnabled: boolean
  policy?: CustomerPortalAttachmentPolicy
  onCancel: () => void
  onCreated: (reference: string) => void
  handleSessionError: (error: unknown) => boolean
}) {
  const { session, configuration } = usePortal()
  // A help assistant handoff opens this form with the conversation filled in.
  const [prefill] = useState(readRequestPrefill)
  const { draft, setDraft, clearDraft } = usePortalDraft(slug, session!.customer.id, prefill && { subject: prefill.subject, message: prefill.message, requestTypeId: prefill.requestType })
  useEffect(() => {
    if (prefill) clearRequestPrefill()
  }, [prefill])
  const { subject, message } = draft
  const fieldValues = draft.fields ?? {}
  const setSubject = (value: string) => setDraft({ ...draft, subject: value })
  const setMessage = (value: string) => setDraft({ ...draft, message: value })
  const requestTypes = configuration?.request_types ?? []
  const requestType = requestTypes.find((type) => type.id === draft.requestTypeId) ?? (requestTypes.length === 1 ? requestTypes[0] : undefined)
  const ccEnabled = Boolean(configuration?.cc_mode)
  const ccOptions = usePortalCCOptions(slug, ccEnabled)
  const [ccPending, setCCPending] = useState('')
  const suggestions = usePortalArticleSuggestions(slug, subject, message)
  const upload = useCallback<Parameters<typeof usePortalAttachmentUploads>[0]['upload']>(
    (file, options) => customerPortalService.uploadAttachment(slug, file, undefined, options),
    [slug],
  )
  const { uploads, dragging, dropProps, onPaste } = usePortalComposerFiles(upload, policy, fileUploadsEnabled)
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState<string | null>(null)

  async function createRequest(event: FormEvent) {
    event.preventDefault()
    if (uploads.blocked) return
    if (requestTypes.length > 0 && !requestType) {
      setError('Choose what your request is about.')
      return
    }
    const typed = portalFieldsForSubmit(requestType, fieldValues)
    if (typed.error) {
      setError(typed.error)
      return
    }
    if (ccEnabled && ccPending) {
      setError(`Press Enter to copy ${ccPending}, or clear it.`)
      return
    }
    setSubmitting(true)
    setError(null)
    try {
      const created = await customerPortalService.createRequest(slug, {
        subject: subject.trim(),
        message: message.trim(),
        attachment_ids: uploads.attachmentIds,
        intake: { ...suggestions.intake(), assistant_session_id: prefill?.assistantSession },
        ...(requestType ? { request_type_id: requestType.id, fields: typed.fields } : {}),
        ...(ccEnabled && draft.cc?.length ? { cc_emails: draft.cc } : {}),
      })
      uploads.clear()
      clearDraft()
      onCreated(created.reference)
    } catch (requestError) {
      if (handleSessionError(requestError)) return
      setError(portalRequestErrorMessage(requestError))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div className="mt-8 lg:grid lg:grid-cols-[minmax(0,1fr)_300px] lg:gap-12">
      <form className={cn('-mx-3 max-w-[784px] space-y-6 rounded-lg px-3 py-3 transition-colors', dragging && 'bg-quiet-row-hover')} onSubmit={createRequest} aria-label="New request" {...dropProps}>
        {requestTypes.length > 1 ? (
          <PortalRequestTypePicker types={requestTypes} value={requestType?.id ?? ''} onChange={(id) => setDraft({ ...draft, requestTypeId: id })} />
        ) : null}
        <PortalField id="request-subject" label="Subject">
          <QuietUnderlineInput id="request-subject" value={subject} onChange={(event) => setSubject(event.target.value)} required maxLength={200} placeholder="A short summary, e.g. “Invoices export is missing VAT”" />
        </PortalField>
        <PortalField id="request-message" label="How can we help?">
          <QuietUnderlineTextarea id="request-message" rows={6} className="max-h-none min-h-32" value={message} onPaste={onPaste} onChange={(event) => setMessage(event.target.value)} required placeholder="What happened, what you expected, and any steps to reproduce it." />
        </PortalField>
        {requestType ? (
          <PortalRequestTypeFields idPrefix="request" type={requestType} values={fieldValues} onChange={(fields) => setDraft({ ...draft, fields })} />
        ) : null}
        {ccEnabled ? (
          <PortalCCEditor label="Copy colleagues (optional)" value={draft.cc ?? []} options={ccOptions} onChange={(cc) => setDraft({ ...draft, cc })} onPendingChange={setCCPending} />
        ) : null}
        <PortalArticleSuggestions slug={slug} className="lg:hidden" articles={suggestions.articles} onOpen={suggestions.recordOpened} />
        <PortalDropCue visible={dragging} />
        {fileUploadsEnabled ? <PortalAttachmentTray uploads={uploads} policy={policy} /> : null}
        {error ? <PortalError>{error}</PortalError> : null}
        <div className="flex items-center gap-5">
          <QuietPrimaryAction type="submit" disabled={submitting || uploads.blocked}>{submitting ? 'Sending…' : 'Send request'}</QuietPrimaryAction>
          <QuietTextAction type="button" onClick={() => { clearDraft(); onCancel() }}>Cancel</QuietTextAction>
        </div>
      </form>
      <PortalArticleSuggestions slug={slug} className="hidden pt-3 lg:block" articles={suggestions.articles} onOpen={suggestions.recordOpened} />
    </div>
  )
}

/** readRequestPrefill reads a request filled in from the help assistant. */
function readRequestPrefill(): { subject: string; message: string; assistantSession?: string; requestType?: string } | undefined {
  const params = new URLSearchParams(window.location.search)
  // The router JSON-quotes values that would otherwise parse as JSON.
  const read = (key: string) => {
    const value = params.get(key) ?? ''
    try {
      return value.startsWith('"') ? String(JSON.parse(value)) : value
    } catch {
      return value
    }
  }
  const subject = read('subject').trim().slice(0, 200)
  const message = read('message').trim().slice(0, 8000)
  const assistantSession = read('assistant_session').trim()
  const requestType = read('request_type').trim()
  const uuid = /^[0-9a-f-]{36}$/i
  return subject || message || uuid.test(requestType)
    ? { subject, message, assistantSession: uuid.test(assistantSession) ? assistantSession : undefined, requestType: uuid.test(requestType) ? requestType : undefined }
    : undefined
}

/** A request the server refused for a reason the customer can fix shows that reason. */
function portalRequestErrorMessage(error: unknown): string {
  if (error instanceof CustomerPortalApiError && error.status === 400 && error.message) return error.message
  return 'Your request could not be sent. Please try again.'
}

/** clearRequestPrefill drops the prefill from the address, so a reload starts from the saved draft. */
function clearRequestPrefill() {
  const url = new URL(window.location.href)
  url.searchParams.delete('subject')
  url.searchParams.delete('message')
  url.searchParams.delete('assistant_session')
  url.searchParams.delete('request_type')
  window.history.replaceState(window.history.state, '', url.toString())
}

export function CustomerPortalHome() {
  const { configuration, handleSessionError, session, slug, status } = usePortal()
  const [reload, setReload] = useState(0)
  const requestScope = usePortalRequestScope(slug, session?.companies ?? [], Boolean(configuration?.cc_mode))
  // The skeleton shows only on the first load of a list, so live refreshes
  // keep the table, its filters and its open groups in place.
  const [result, setResult] = useState<{ scope: string; requests: CustomerPortalRequest[]; error: string | null } | null>(null)
  const supportName = configuration?.branding.name || 'Support'
  const refresh = useCallback(() => setReload((current) => current + 1), [])
  const scopeKey = requestScope.key

  usePortalLiveUpdates(slug, status === 'authenticated', { onChange: refresh })

  // The Help link shows only when the team shares articles with signed-in customers.
  const [hasHelp, setHasHelp] = useState(false)
  useEffect(() => {
    if (status !== 'authenticated') return
    let active = true
    customerPortalService.helpArticles(slug)
      .then((articles) => { if (active) setHasHelp(articles.length > 0) })
      .catch((error) => { if (active) handleSessionError(error) })
    return () => { active = false }
  }, [handleSessionError, slug, status])

  useEffect(() => {
    if (status !== 'authenticated') return
    let active = true
    // Every request is loaded once; the table filters and counts them locally.
    customerPortalService
      .requests(slug, 'all', scopeKey === MINE_SCOPE ? { kind: 'mine' } : scopeKey === COPIED_SCOPE ? { kind: 'copied' } : { kind: 'company', companyId: scopeKey })
      .then((nextRequests) => {
        if (active) setResult({ scope: scopeKey, requests: nextRequests, error: null })
      })
      .catch((requestError) => {
        if (!active || handleSessionError(requestError)) return
        setResult((previous) => previous?.scope === scopeKey && previous.requests.length ? previous : { scope: scopeKey, requests: [], error: 'Your requests could not be loaded.' })
      })
    return () => {
      active = false
    }
  }, [handleSessionError, slug, status, reload, scopeKey])

  if (status !== 'authenticated') return null
  const current = result?.scope === scopeKey ? result : null
  const companyName = requestScope.company?.name

  return (
    <PortalShell account={<PortalAccount />} width="wide">
      <QuietPageHeader
        title={companyName ? `${companyName} requests` : scopeKey === COPIED_SCOPE ? 'Copied to you' : 'Your requests'}
        actions={hasHelp || configuration?.intake_enabled || configuration?.assistant_enabled || requestScope.company?.role === 'admin' ? (
          <>
            {configuration?.assistant_enabled ? <PortalAskAI slug={slug} /> : null}
            {hasHelp ? (
              <QuietTextAction asChild>
                <Link to="/portal/$slug/help" params={{ slug }}>Help articles</Link>
              </QuietTextAction>
            ) : null}
            {requestScope.company?.role === 'admin' ? (
              <QuietTextAction asChild>
                <Link to="/portal/$slug/team/$companyId" params={{ slug, companyId: requestScope.company.id }}>Team</Link>
              </QuietTextAction>
            ) : null}
            {configuration?.intake_enabled ? (
              <QuietPrimaryAction asChild>
                <Link to="/portal/$slug/new" params={{ slug }}>New request</Link>
              </QuietPrimaryAction>
            ) : null}
          </>
        ) : null}
      />

      {requestScope.memberCompanies.length > 0 || requestScope.copiedEnabled ? (
        <Tabs value={scopeKey} onValueChange={requestScope.select} className="mt-4 gap-0">
          <TabsList variant="quiet" aria-label="Which requests to show">
            <TabsTrigger value={MINE_SCOPE}>My requests</TabsTrigger>
            {requestScope.memberCompanies.map((company) => (
              <TabsTrigger key={company.id} value={company.id}>{company.name}</TabsTrigger>
            ))}
            {requestScope.copiedEnabled ? <TabsTrigger value={COPIED_SCOPE}>Copied to me</TabsTrigger> : null}
          </TabsList>
        </Tabs>
      ) : null}

      <section className="mt-4" aria-label="Request history">
        {!current ? (
          <div className="border-t border-quiet-divider-strong" role="status" aria-label="Loading requests">
            {[0, 1, 2].map((item) => (
              <div key={item} className="space-y-2 border-b border-quiet-divider-light px-2 py-3 motion-safe:animate-pulse">
                <div className="h-2 w-16 bg-quiet-icon-well" />
                <div className="h-3 w-3/5 bg-quiet-icon-well" />
                <div className="h-2 w-2/5 bg-quiet-icon-well" />
              </div>
            ))}
          </div>
        ) : current.error ? (
          <QuietEmptyState
            title={current.error}
            description="Check your connection and try again."
            action={<QuietTextAction onClick={refresh}>Try again</QuietTextAction>}
          />
        ) : (
          <PortalRequestTable key={scopeKey} requests={current.requests} slug={slug} supportName={supportName} onRefresh={refresh} companyName={companyName} copied={scopeKey === COPIED_SCOPE}
            scope={scopeKey === MINE_SCOPE ? { kind: 'mine' } : scopeKey === COPIED_SCOPE ? { kind: 'copied' } : { kind: 'company', companyId: scopeKey }} />
        )}
      </section>
    </PortalShell>
  )
}

export function CustomerPortalNewRequestPage() {
  const { configuration, handleSessionError, slug, status } = usePortal()
  const navigate = useNavigate()
  if (status !== 'authenticated') return null
  const backToRequests = () => void navigate({ to: '/portal/$slug', params: { slug } })
  return (
    <PortalShell account={<PortalAccount />} width="wide">
      <QuietPageHeader
        navigation={<QuietBreadcrumbs onBack={backToRequests} backLabel="Back to all requests" items={[{ id: 'requests', label: 'Requests', onClick: backToRequests }]} />}
        title="New request"
        description="Tell us what you need. We’ll reply here and by email."
        actions={configuration?.assistant_enabled ? <PortalAskAI slug={slug} /> : null}
      />
      {configuration?.intake_enabled ? (
        <NewRequestForm
          slug={slug}
          fileUploadsEnabled={Boolean(configuration?.file_uploads_enabled)}
          policy={configuration?.attachments}
          handleSessionError={handleSessionError}
          onCancel={backToRequests}
          onCreated={(reference) => void navigate({ to: '/portal/$slug/requests/$reference', params: { slug, reference } })}
        />
      ) : (
        <QuietEmptyState className="mt-8" title="New requests are turned off" description="Contact support through your usual channel." action={<QuietTextAction onClick={backToRequests}>All requests</QuietTextAction>} />
      )}
    </PortalShell>
  )
}

// ── Help articles for signed-in customers ──────────────────────────────

export function CustomerPortalHelpPage() {
  const { configuration, handleSessionError, slug, status } = usePortal()
  const navigate = useNavigate()
  if (status !== 'authenticated') return null
  const backToRequests = () => void navigate({ to: '/portal/$slug', params: { slug } })
  return (
    <PortalShell account={<PortalAccount />}>
      <QuietPageHeader
        navigation={<QuietBreadcrumbs onBack={backToRequests} backLabel="Back to all requests" items={[{ id: 'requests', label: 'Requests', onClick: backToRequests }]} />}
        title="Help articles"
        description="Guides your support team shares with signed-in customers."
        actions={configuration?.assistant_enabled ? <PortalAskAI slug={slug} /> : null}
      />
      <PortalHelpList slug={slug} onSessionError={handleSessionError} />
    </PortalShell>
  )
}

export function CustomerPortalHelpArticlePage({ articleId }: { articleId: string }) {
  const { handleSessionError, slug, status } = usePortal()
  const navigate = useNavigate()
  const [title, setTitle] = useState('')
  if (status !== 'authenticated') return null
  const backToHelp = () => void navigate({ to: '/portal/$slug/help', params: { slug } })
  return (
    <PortalShell account={<PortalAccount />}>
      <QuietPageHeader
        navigation={<QuietBreadcrumbs onBack={backToHelp} backLabel="Back to help articles" items={[{ id: 'help', label: 'Help articles', onClick: backToHelp }]} />}
        title={title || 'Help article'}
      />
      <PortalHelpArticleView slug={slug} articleId={articleId} onSessionError={handleSessionError} onTitle={setTitle} />
    </PortalShell>
  )
}

// ── Request detail ──────────────────────────────────────────────────────

function ReplyComposer({ slug, reference, fileUploadsEnabled, policy, sending, onSend }: {
  slug: string
  reference: string
  fileUploadsEnabled: boolean
  policy?: CustomerPortalAttachmentPolicy
  sending: boolean
  onSend: (content: string, attachmentIds: string[]) => Promise<boolean>
}) {
  const [reply, setReply] = useState('')
  const [focused, setFocused] = useState(false)
  const upload = useCallback<Parameters<typeof usePortalAttachmentUploads>[0]['upload']>(
    (file, options) => customerPortalService.uploadAttachment(slug, file, reference, options),
    [reference, slug],
  )
  const { uploads, dragging, dropProps, onPaste } = usePortalComposerFiles(upload, policy, fileUploadsEnabled)
  // As in chat, a reply may be text, files, or both.
  const canSend = (reply.trim().length > 0 || uploads.attachmentIds.length > 0) && !uploads.blocked && !sending

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (!canSend) return
    if (await onSend(reply.trim(), uploads.attachmentIds)) {
      setReply('')
      uploads.clear()
    }
  }

  // Portal messages are plain text, so the composer omits rich-text formatting.
  return (
    <form onSubmit={(event) => void submit(event)} className="mt-6">
      <Label htmlFor="portal-reply" className="sr-only">Reply</Label>
      <div {...dropProps}>
        <QuietConversationComposer focused={focused || dragging}>
          <QuietComposerEditorSurface>
            <textarea
              id="portal-reply"
              value={reply}
              onChange={(event) => setReply(event.target.value)}
              onPaste={onPaste}
              onFocus={() => setFocused(true)}
              onBlur={() => setFocused(false)}
              rows={3}
              placeholder={dragging ? 'Drop files to attach them' : fileUploadsEnabled ? 'Write a reply, or drop files here…' : 'Write a reply…'}
              className="block max-h-72 min-h-16 w-full resize-none border-0 bg-transparent p-0 text-[14px] leading-[1.7] text-quiet-text-primary shadow-none outline-none placeholder:text-quiet-muted focus-visible:ring-0"
            />
          </QuietComposerEditorSurface>
          <div className="flex items-end justify-between gap-4 border-t border-quiet-divider-light px-4 py-2.5">
            {fileUploadsEnabled ? <PortalAttachmentTray uploads={uploads} policy={policy} /> : <span />}
            <QuietPrimaryAction type="submit" disabled={!canSend} className="shrink-0">
              {sending ? 'Sending…' : 'Send reply'}
            </QuietPrimaryAction>
          </div>
        </QuietConversationComposer>
      </div>
    </form>
  )
}

export function CustomerPortalRequestPage({ reference }: { reference: string }) {
  const { slug, status, configuration, handleSessionError } = usePortal()
  const navigate = useNavigate()
  const [request, setRequest] = useState<CustomerPortalRequestDetail | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [sending, setSending] = useState(false)
  const [rating, setRating] = useState(false)
  const [ratingError, setRatingError] = useState<string | null>(null)
  const [refreshKey, setRefreshKey] = useState(0)
  const [typing, setTyping] = useState(false)
  const typingTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)

  usePortalLiveUpdates(slug, status === 'authenticated', {
    onChange: (changed) => {
      if (changed === null || changed === reference) setRefreshKey((current) => current + 1)
    },
    onTyping: (changed, isTyping) => {
      if (changed !== reference) return
      clearTimeout(typingTimer.current)
      setTyping(isTyping)
      // A lost "stopped" signal must not leave the indicator on forever.
      if (isTyping) typingTimer.current = setTimeout(() => setTyping(false), 8000)
    },
  })
  useEffect(() => () => clearTimeout(typingTimer.current), [])

  useEffect(() => {
    if (status !== 'authenticated') return
    let active = true
    customerPortalService.requestDetail(slug, reference)
      .then((detail) => {
        if (!active) return
        setRequest(detail)
        setError(null)
      })
      .catch((reason) => {
        if (!active || handleSessionError(reason)) return
        setError(reason instanceof CustomerPortalApiError && reason.status === 404 ? 'This request is unavailable.' : 'Unable to load this request. Please try again.')
      })
      .finally(() => { if (active) setLoading(false) })
    return () => { active = false }
  }, [slug, reference, status, handleSessionError, refreshKey])

  async function send(content: string, attachmentIds: string[]) {
    if (!request?.can_reply) return false
    setSending(true)
    setError(null)
    try {
      setRequest(await customerPortalService.reply(slug, reference, content, attachmentIds))
      return true
    } catch (reason) {
      if (handleSessionError(reason)) return false
      if (reason instanceof CustomerPortalApiError && (reason.status === 409 || reason.status === 404)) {
        setRequest((previous) => previous ? { ...previous, can_reply: false } : previous)
        setError('This request can no longer receive replies.')
      } else setError('Your reply could not be sent. Please try again.')
      return false
    } finally { setSending(false) }
  }

  async function rate(value: number, comment: string) {
    setRating(true)
    setRatingError(null)
    try {
      setRequest(await customerPortalService.rate(slug, reference, value, comment))
      return true
    } catch (reason) {
      if (handleSessionError(reason)) return false
      setRatingError(reason instanceof CustomerPortalApiError && reason.status === 409
        ? 'This request can no longer be rated.'
        : 'Your rating could not be saved. Please try again.')
      return false
    } finally { setRating(false) }
  }

  if (status !== 'authenticated') return null

  const backToRequests = () => void navigate({ to: '/portal/$slug', params: { slug } })

  const replyBy = request ? formatPortalReplyBy(request.reply_expected_by) : null
  return (
    <PortalShell account={<PortalAccount />} width="wide">
      <QuietPageHeader
        navigation={<QuietBreadcrumbs onBack={backToRequests} backLabel="Back to all requests" items={[{ id: 'requests', label: 'Requests', onClick: backToRequests }]} />}
        title={request?.subject ?? 'Request'}
        description={request ? (
          <QuietMetaLine
            className="text-[12px]"
            items={[
              requestNumber(request),
              request.request_type ?? null,
              request.own === false ? `Asked by ${request.requester_name || 'a colleague'}` : null,
              request.last_activity_at ? `Updated ${formatPortalRelativeTime(request.last_activity_at)}` : null,
              replyBy ? <span key="reply-by" className="font-medium text-quiet-text-secondary">Expect a reply by {replyBy}</span> : null,
            ]}
          />
        ) : null}
        actions={request ? <RequestStatusText status={request.status} /> : null}
      />

      {loading ? (
        <div className="mt-8 space-y-4" role="status" aria-label="Loading request">
          <Skeleton className="h-20 w-full rounded-xl" />
          <Skeleton className="h-20 w-5/6 rounded-xl" />
        </div>
      ) : error && !request ? (
        <QuietEmptyState className="mt-8" title={error} description="Go back to your requests to see what you can open." action={<QuietTextAction onClick={backToRequests}>All requests</QuietTextAction>} />
      ) : request ? (
        <>
          {request.fields?.length ? (
            <dl className="mt-5 grid gap-x-8 gap-y-2 text-[13px] sm:grid-cols-2" aria-label="Request details">
              {request.fields.map((field, index) => (
                <div key={`${index}:${field.label}`} className="min-w-0">
                  <dt className="text-[12px] text-quiet-text-tertiary">{field.label}</dt>
                  <dd className="whitespace-pre-wrap break-words text-quiet-text-primary">{field.value}</dd>
                </div>
              ))}
            </dl>
          ) : null}
          {configuration?.cc_mode || request.cc?.length ? (
            <PortalRequestCC slug={slug} request={request} onUpdated={setRequest} />
          ) : null}
          <ol className="mt-6 border-t border-quiet-divider-strong pt-3" aria-label="Messages">
            {request.messages.map((message) => <PortalMessage key={message.id} message={message} supportName={configuration?.branding.name || 'Support'} />)}
            {typing ? <PortalActivityRow label={`${configuration?.branding.name || 'Support'} is replying…`} /> : null}
          </ol>
          {error ? <PortalError className="mt-4">{error}</PortalError> : null}
          {request.can_rate ? (
            <PortalRatingCard key={request.csat?.submitted_at ?? 'unrated'} current={request.csat} saving={rating} error={ratingError} onSubmit={rate} />
          ) : null}
          {request.can_reply ? (
            <ReplyComposer slug={slug} reference={reference} fileUploadsEnabled={Boolean(configuration?.file_uploads_enabled)} policy={configuration?.attachments} sending={sending} onSend={send} />
          ) : (
            <p className="mt-6 border-t border-quiet-divider-strong pt-4 text-sm text-quiet-text-tertiary">This request cannot receive replies.</p>
          )}
        </>
      ) : null}
    </PortalShell>
  )
}

// ── Company team (company admins) ───────────────────────────────────────

const TEAM_ROLES: Array<{ value: 'admin' | 'member' | 'requester'; label: string; description: string }> = [
  { value: 'admin', label: 'Admin', description: 'Sees company requests and manages people' },
  { value: 'member', label: 'Member', description: 'Sees every company request' },
  { value: 'requester', label: 'Requester', description: 'Sees only their own requests' },
]

function teamRoleLabel(role: string) {
  return TEAM_ROLES.find((item) => item.value === role)?.label ?? 'No role'
}

function portalTeamErrorMessage(error: unknown, fallback: string) {
  return error instanceof CustomerPortalApiError && error.status < 500 && error.message ? error.message : fallback
}

/** A company's people, for its portal admins: invite, change roles, remove. */
export function CustomerPortalTeamPage({ companyId }: { companyId: string }) {
  const { configuration, handleSessionError, slug, status } = usePortal()
  const navigate = useNavigate()
  const [team, setTeam] = useState<CustomerPortalTeam | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [actionError, setActionError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [email, setEmail] = useState('')
  const [name, setName] = useState('')
  const [role, setRole] = useState<'member' | 'requester'>('member')
  const [invited, setInvited] = useState<string | null>(null)

  useEffect(() => {
    if (status !== 'authenticated') return
    let active = true
    customerPortalService.team(slug, companyId)
      .then((result) => { if (active) setTeam(result) })
      .catch((reason) => {
        if (!active || handleSessionError(reason)) return
        setError(portalTeamErrorMessage(reason, 'The team could not be loaded.'))
      })
    return () => { active = false }
  }, [companyId, handleSessionError, slug, status])

  if (status !== 'authenticated') return null
  const backToRequests = () => void navigate({ to: '/portal/$slug', params: { slug } })

  const run = async (action: () => Promise<CustomerPortalTeam>, done?: () => void) => {
    setBusy(true)
    setActionError(null)
    try {
      const next = await action()
      setTeam(next)
      done?.()
      // Stepping down as admin ends access to this page.
      if (!next.members.some((member) => member.you && member.role === 'admin')) backToRequests()
    } catch (reason) {
      if (!handleSessionError(reason)) setActionError(portalTeamErrorMessage(reason, 'That change could not be saved. Please try again.'))
    } finally {
      setBusy(false)
    }
  }

  const invite = (event: FormEvent) => {
    event.preventDefault()
    const address = email.trim()
    if (!address) return
    void run(() => customerPortalService.inviteColleague(slug, companyId, { email: address, name: name.trim(), role }), () => {
      setInvited(address)
      setEmail('')
      setName('')
    })
  }

  return (
    <PortalShell account={<PortalAccount />} width="wide">
      <QuietPageHeader
        navigation={<QuietBreadcrumbs onBack={backToRequests} backLabel="Back to requests" items={[{ id: 'requests', label: 'Requests', onClick: backToRequests }]} />}
        title={team ? `${team.company_name} team` : 'Team'}
        description="People at your company who use this support portal."
      />
      {error ? (
        <QuietEmptyState className="mt-8" title={error} description="Only company admins manage the team." action={<QuietTextAction onClick={backToRequests}>All requests</QuietTextAction>} />
      ) : !team ? (
        <div className="mt-8 space-y-3" role="status" aria-label="Loading team">
          <Skeleton className="h-10 w-full rounded-lg" />
          <Skeleton className="h-10 w-full rounded-lg" />
        </div>
      ) : (
        <>
          <ul className="mt-6 divide-y divide-quiet-divider-light border-y border-quiet-divider-strong" aria-label="Team members">
            {team.members.map((member) => (
              <li key={member.contact_id} className="flex flex-wrap items-center gap-x-4 gap-y-2 py-3">
                <div className="min-w-0 flex-1">
                  <div className="truncate text-[13.5px] font-medium text-quiet-text-primary">
                    {member.name || member.email}
                    {member.you ? <span className="ml-1.5 text-[12px] font-normal text-quiet-text-tertiary">(you)</span> : null}
                  </div>
                  <div className="truncate text-[12px] text-quiet-text-tertiary">
                    {[member.email, member.can_sign_in ? null : 'Cannot sign in', member.last_signed_in_at ? `Signed in ${formatPortalRelativeTime(member.last_signed_in_at)}` : 'Never signed in'].filter(Boolean).join(' · ')}
                  </div>
                </div>
                <Select value={member.role || 'requester'} disabled={busy} onValueChange={(value) => void run(() => customerPortalService.setColleagueRole(slug, companyId, member.contact_id, value as 'admin' | 'member' | 'requester'))}>
                  <SelectTrigger aria-label={`Role of ${member.name || member.email}`} variant="underline" className="w-36 px-0.5"><SelectValue>{teamRoleLabel(member.role)}</SelectValue></SelectTrigger>
                  <SelectContent>
                    {TEAM_ROLES.map((item) => <SelectItem key={item.value} value={item.value}>{item.label}</SelectItem>)}
                  </SelectContent>
                </Select>
                <QuietTextAction
                  type="button"
                  disabled={busy}
                  aria-label={`Remove ${member.name || member.email} from ${team.company_name}`}
                  onClick={() => void run(() => customerPortalService.removeColleague(slug, companyId, member.contact_id))}
                >
                  Remove
                </QuietTextAction>
              </li>
            ))}
          </ul>
          <p className="mt-2 text-[12px] text-quiet-text-tertiary">Removing someone keeps their own requests; they stop seeing the company’s. {TEAM_ROLES.map((item) => `${item.label}: ${item.description.toLowerCase()}`).join('. ')}.</p>
          {actionError ? <PortalError className="mt-3">{actionError}</PortalError> : null}

          <section className="mt-10 border-t border-quiet-divider-strong pt-6" aria-labelledby="team-invite-heading">
            <h2 id="team-invite-heading" className="text-[14px] font-semibold text-quiet-text-primary">Invite a colleague</h2>
            {team.can_invite ? (
              <form className="mt-4 grid max-w-2xl gap-5 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_9rem]" onSubmit={invite}>
                <PortalField id="team-invite-email" label="Email address">
                  <QuietUnderlineInput id="team-invite-email" type="email" required value={email} placeholder={team.any_domain || !team.domains[0] ? 'name@company.com' : `name@${team.domains[0]}`} onChange={(event) => { setEmail(event.target.value); setInvited(null) }} />
                </PortalField>
                <PortalField id="team-invite-name" label="Name (optional)">
                  <QuietUnderlineInput id="team-invite-name" value={name} maxLength={120} onChange={(event) => setName(event.target.value)} />
                </PortalField>
                <PortalField id="team-invite-role" label="Role">
                  <Select value={role} onValueChange={(value) => setRole(value as 'member' | 'requester')}>
                    <SelectTrigger id="team-invite-role" aria-label="Role" variant="underline" className="w-full px-0.5"><SelectValue /></SelectTrigger>
                    <SelectContent>
                      <SelectItem value="member">Member</SelectItem>
                      <SelectItem value="requester">Requester</SelectItem>
                    </SelectContent>
                  </Select>
                </PortalField>
                <div className="flex items-center gap-4 sm:col-span-3">
                  <QuietPrimaryAction type="submit" disabled={busy}>{busy ? 'Inviting…' : 'Send invitation'}</QuietPrimaryAction>
                  {invited ? <p role="status" className="text-[12.5px] text-quiet-text-tertiary">Invited {invited}. They’ll get a sign-in link by email.</p> : null}
                </div>
                {!team.any_domain && team.domains[0] ? <p className="text-[12px] text-quiet-text-tertiary sm:col-span-3">You can invite addresses ending in @{team.domains[0]}.</p> : null}
              </form>
            ) : (
              <p className="mt-2 text-sm text-quiet-text-tertiary">{configuration?.branding.name || 'Support'} adds people for your company. Ask them to turn on invitations if you’d like to add colleagues yourself.</p>
            )}
          </section>
        </>
      )}
    </PortalShell>
  )
}
