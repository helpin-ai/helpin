import type { ReactNode } from 'react';
import { SettingsSection } from '@/components/settings/SettingsSection';

/** Shares settings section styling while preserving drafts and search deep links. */
export function CRMEmailSettingsSection({ title, children, optionId, summary }: {
  title: string;
  optionId?: string;
  summary?: string;
  children: ReactNode;
}) {
  return (
    <SettingsSection title={title} optionId={optionId} summary={summary}>
      {children}
    </SettingsSection>
  );
}
