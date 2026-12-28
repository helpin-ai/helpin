import type { CRMContact } from '@/lib/crmTypes';
import { cn } from '@/lib/utils';

export function getContactHeaderSubtitleParts(jobTitle?: string, companyName?: string): string[] {
  return [jobTitle, companyName].map((value) => value?.trim()).filter((value): value is string => Boolean(value));
}

export const contactDetailOverviewSectionOrder = ['summary_signals', 'activity'] as const;
export const contactDetailSidebarSectionTitles = ['Details', 'Enrichment', 'Company', 'Deals', 'Open tasks', 'Support'] as const;
export const contactDetailDefaultFieldKeys = [
  'email',
  'phone',
  'job_title',
  'linkedin_url',
  'primary_location',
  'labels',
  'description',
  'last_interaction',
  'lifecycle_stage',
  'lead_status',
] as const;
export const contactDetailExpandedFieldKeys = [
  'source',
  'facebook_url',
  'instagram_url',
  'x_url',
  'angellist_url',
  'first_email',
  'last_email',
  'first_calendar',
  'last_calendar',
  'next_calendar',
  'first_interaction',
  'created_at',
  'updated_at',
] as const;

export function nonEmptyString(value: unknown): string | null {
  if (typeof value !== 'string') return null;
  const trimmed = value.trim();
  return trimmed.length > 0 ? trimmed : null;
}

export function isHttpUrl(value: string): boolean {
  return /^https?:\/\//i.test(value);
}

export function externalHref(value: string): string | undefined {
  if (isHttpUrl(value)) return value;
  if (/^[a-z0-9.-]+\.[a-z]{2,}(?:\/.*)?$/i.test(value)) return `https://${value}`;
  return undefined;
}

export function formatCRMContactLocation(contact: Pick<CRMContact, 'primary_location' | 'country_name'>): string {
  const primaryLocation = nonEmptyString(contact.primary_location);
  const countryName = nonEmptyString(contact.country_name);
  if (!primaryLocation) return countryName ?? '';
  if (!countryName) return primaryLocation;
  if (primaryLocation.toLowerCase().includes(countryName.toLowerCase())) return primaryLocation;
  return `${primaryLocation}, ${countryName}`;
}

export function normalizeCRMContactLabels(value: string | string[] | null | undefined): string[] {
  const rawLabels = Array.isArray(value) ? value : (value ?? '').split(',');
  const seen = new Set<string>();
  const labels: string[] = [];

  for (const rawLabel of rawLabels) {
    const label = rawLabel.trim();
    const key = label.toLowerCase();
    if (!label || seen.has(key)) continue;
    seen.add(key);
    labels.push(label);
  }

  return labels;
}

type ContactInteractionKind = 'email' | 'calendar' | 'activity' | 'support';
type ContactInteractionPoint = {
  kind: ContactInteractionKind;
  timestamp: string;
};

export function deriveCRMContactInteractionSummary({
  emails = [],
  meetings = [],
  activities = [],
  supportConversations = [],
}: {
  emails?: Array<{ sent_at?: string | null }>;
  meetings?: Array<{ start_time?: string | null }>;
  activities?: Array<{ occurred_at?: string | null }>;
  supportConversations?: Array<{ updated_at?: string | null; created_at?: string | null }>;
}) {
  const makePoint = (kind: ContactInteractionKind, value?: string | null): ContactInteractionPoint[] => {
    const timestamp = nonEmptyString(value);
    return timestamp ? [{ kind, timestamp }] : [];
  };
  const emailPoints = emails.flatMap((email) => makePoint('email', email.sent_at));
  const calendarPoints = meetings.flatMap((meeting) => makePoint('calendar', meeting.start_time));
  const activityPoints = activities.flatMap((activity) => makePoint('activity', activity.occurred_at));
  const supportPoints = supportConversations.flatMap((conversation) => {
    const timestamp = nonEmptyString(conversation.updated_at) ?? nonEmptyString(conversation.created_at);
    return makePoint('support', timestamp);
  });

  const validDate = (point: ContactInteractionPoint) => !Number.isNaN(new Date(point.timestamp).getTime());
  const sortAsc = (left: ContactInteractionPoint, right: ContactInteractionPoint) =>
    new Date(left.timestamp).getTime() - new Date(right.timestamp).getTime();
  const allPoints = [...emailPoints, ...calendarPoints, ...activityPoints, ...supportPoints]
    .filter(validDate)
    .sort(sortAsc);
  const sortedEmails = emailPoints.filter(validDate).sort(sortAsc);
  const sortedCalendar = calendarPoints.filter(validDate).sort(sortAsc);
  const now = Date.now();
  const futureCalendar = sortedCalendar.filter((point) => new Date(point.timestamp).getTime() >= now);

  return {
    firstInteraction: allPoints[0],
    lastInteraction: allPoints.at(-1),
    firstEmail: sortedEmails[0],
    lastEmail: sortedEmails.at(-1),
    firstCalendar: sortedCalendar[0],
    lastCalendar: sortedCalendar.at(-1),
    nextCalendar: futureCalendar[0],
  };
}

function isBlankEditableValue(value: string | null | undefined): boolean {
  return !value || value.trim().length === 0;
}

export function editableRailFieldClassName(
  value: string | null | undefined,
  options: { mono?: boolean; link?: boolean } = {},
): string {
  const empty = isBlankEditableValue(value);
  return cn(
    'w-full rounded-sm border px-1.5 py-0.5 outline-none transition-colors placeholder:text-muted-foreground/70 focus:border-primary/40 focus:bg-background',
    options.mono ? 'font-mono text-[11.5px]' : 'text-xs',
    empty
      ? 'border-border/60 bg-transparent text-muted-foreground hover:border-border'
      : 'border-transparent bg-transparent text-foreground hover:border-border/50 hover:bg-background/60',
    options.link && !empty && externalHref(value ?? '') && 'text-primary',
  );
}
