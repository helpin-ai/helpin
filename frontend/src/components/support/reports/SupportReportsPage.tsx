import { useEffect, useMemo, useState } from 'react'
import { format } from 'date-fns'
import { toast } from 'sonner'
import { QuietEmptyState, QuietFilterDropdown, QuietPageHeader } from '@/components/design-system/quiet'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useInboxScopes } from '@/hooks/queries/useSupport'
import { useSupportReportOverview } from '@/hooks/queries/useSupportReports'
import { Download04Icon, Loading01Icon } from '@/lib/icons'
import { supportReportsService } from '@/lib/services/supportReportsService'
import {
  SUPPORT_REPORT_RANGE_OPTIONS, SUPPORT_REPORT_TABS, supportReportParams,
  type SupportReportRangePreset, type SupportReportSearch,
} from '@/lib/supportReportFormat'
import { useWorkspaceStore } from '@/stores/workspaceStore'
import { ReportAI } from './ReportAI'
import { ReportOverview } from './ReportOverview'
import { ReportQuality } from './ReportQuality'
import { ReportSection } from './ReportLayout'
import { ReportTeam } from './ReportTeam'
import { ReportTopicsTable } from './ReportTopicsTable'

const ALL_INBOXES = 'all'
const REPORT_REFRESH_MS = 60_000
const periodFormat = new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric', year: 'numeric' })

export function SupportReportsPage({ search, onChange }: { search: SupportReportSearch; onChange: (changes: SupportReportSearch) => void }) {
  const workspace = useWorkspaceStore((s) => s.currentWorkspace)
  const workspaceId = workspace?.id ?? ''
  const workspaceSlug = workspace?.slug ?? ''
  const { tab = 'overview', period: preset = '30d', inbox = ALL_INBOXES } = search
  const [exporting, setExporting] = useState(false)
  const { data: scopes } = useInboxScopes(workspaceId)

  // The period ends "now"; advance it every minute and when the tab regains
  // focus, so ratings and replies made meanwhile show up.
  const [now, setNow] = useState(() => new Date())
  useEffect(() => {
    const advance = () => setNow(new Date())
    const onVisible = () => {
      if (document.visibilityState === 'visible') advance()
    }
    const timer = window.setInterval(advance, REPORT_REFRESH_MS)
    window.addEventListener('focus', advance)
    document.addEventListener('visibilitychange', onVisible)
    return () => {
      window.clearInterval(timer)
      window.removeEventListener('focus', advance)
      document.removeEventListener('visibilitychange', onVisible)
    }
  }, [])
  const params = useMemo(
    () => supportReportParams(preset, inbox === ALL_INBOXES ? [] : [inbox], now),
    [preset, inbox, now],
  )
  const { data: report, isLoading, isFetching, error, refetch } = useSupportReportOverview(workspaceId, params)

  const inboxOptions = useMemo(() => {
    const options = [{ value: ALL_INBOXES, label: 'All inboxes' }]
    if (scopes?.shared_inbox) options.push({ value: 'shared', label: scopes.shared_inbox.name || 'Shared inbox' })
    for (const mailbox of scopes?.mailboxes ?? []) options.push({ value: mailbox.id, label: mailbox.name })
    return options
  }, [scopes])

  const handleExport = async () => {
    setExporting(true)
    try {
      const { blob, filename } = await supportReportsService.exportConversations(workspaceId, params)
      const url = URL.createObjectURL(blob)
      const link = document.createElement('a')
      link.href = url
      link.download = filename
      document.body.appendChild(link)
      link.click()
      link.remove()
      URL.revokeObjectURL(url)
    } catch (exportError) {
      toast.error(exportError instanceof Error ? exportError.message : 'Could not export conversations.')
    } finally {
      setExporting(false)
    }
  }

  // The range end is exclusive and can coincide with the start of tomorrow.
  const rangeLabel = periodFormat.formatRange(new Date(params.from), new Date(Math.max(Date.parse(params.from), Date.parse(params.to) - 1)))
  const searchFilters = { created_from: format(new Date(params.from), 'yyyy-MM-dd'), mailbox_ids: inbox === ALL_INBOXES ? undefined : inbox }

  return (
    <Tabs value={tab} onValueChange={(value) => onChange({ tab: value as SupportReportSearch['tab'] })} className="@container h-full min-w-0 gap-0 bg-quiet-surface dark:bg-sidebar">
      <QuietPageHeader
        variant="shell"
        title="Reports"
        description={rangeLabel}
        className="mx-auto w-full max-w-7xl shrink-0 border-b-0 pb-1 [&>div]:flex-wrap [&>div>div:last-child]:max-w-full [&>div>div:last-child]:justify-start [&>div>div:last-child]:gap-1"
        actions={
          <>
            {isFetching && !isLoading && <Loading01Icon className="size-3.5 animate-spin text-quiet-muted" aria-label="Refreshing" />}
            <QuietFilterDropdown label="Period" value={preset} options={SUPPORT_REPORT_RANGE_OPTIONS} onChange={(value) => onChange({ period: value as SupportReportRangePreset })} searchable={false} />
            <QuietFilterDropdown label="Inbox" value={inbox} options={inboxOptions} onChange={(value) => onChange({ inbox: value === ALL_INBOXES ? undefined : value })} />
            <Button variant="ghost" size="sm" onClick={handleExport} disabled={exporting || !workspaceId} aria-label="Export conversations as CSV" title="Export conversations created in this period as CSV">
              {exporting ? <Loading01Icon className="size-4 animate-spin" /> : <Download04Icon className="size-4" />}
              <span className="hidden @lg:inline">Export CSV</span>
            </Button>
          </>
        }
      />
      <div className="shrink-0 border-b border-quiet-divider-strong">
        <TabsList variant="quiet" aria-label="Support reports" className="mx-auto flex w-full max-w-7xl gap-5 overflow-x-auto px-4 sm:px-6 lg:px-8 data-[variant=quiet]:border-b-0">
          {SUPPORT_REPORT_TABS.map(({ value, label }) => <TabsTrigger key={value} value={value}>{label}</TabsTrigger>)}
        </TabsList>
      </div>
      <TabsContent key={tab} value={tab} className="min-h-0 min-w-0 overflow-y-auto">
        <div className="mx-auto w-full max-w-7xl space-y-10 px-4 pt-6 pb-16 sm:px-6 lg:px-8 lg:pt-8">
          {error ? (
            <QuietEmptyState
              title="The report could not load"
              description={error instanceof Error ? error.message : 'Try again in a moment.'}
              action={<Button variant="outline" size="sm" onClick={() => void refetch()}>Try again</Button>}
            />
          ) : isLoading || !report ? (
            <div className="space-y-5" aria-busy="true" aria-label="Loading report">
              <Skeleton className="h-5 w-36" />
              <Skeleton className="h-16 max-w-3xl" />
              <Skeleton className="h-40 w-full" />
            </div>
          ) : (
            <>
              {tab === 'overview' && <ReportOverview report={report} />}
              {tab === 'topics' && (
                <ReportSection title="Conversation tags" detail="Change in new conversations from previous period">
                  <ReportTopicsTable topics={report.topics} totalCreated={report.summary.conversations_created} workspaceSlug={workspaceSlug} searchFilters={searchFilters} />
                </ReportSection>
              )}
              {tab === 'ai' && <ReportAI report={report} workspaceSlug={workspaceSlug} filteredInbox={inbox !== ALL_INBOXES} />}
              {tab === 'team' && <ReportTeam teammates={report.teammates} />}
              {tab === 'quality' && <ReportQuality report={report} workspaceId={workspaceId} workspaceSlug={workspaceSlug} params={params} />}
            </>
          )}
        </div>
      </TabsContent>
    </Tabs>
  )
}
