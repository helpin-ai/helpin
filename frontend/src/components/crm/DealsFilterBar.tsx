import { useMemo, type ReactNode } from 'react';
import { QuietDropdown } from '@/components/design-system/quiet';
import { QueryFilterBar } from '@/components/ui/query-builder/QueryFilterBar';
import { ArrowDown01Icon } from '@/lib/icons';
import type { CRMPipeline } from '@/lib/crmTypes';
import { buildCRMDealQueryFields } from '@/lib/crmDealQueryBuilder';
import { normalizeQueryFilterGroup, type QueryFilterGroup } from '@/lib/queryBuilder';
import type { AssignableMember } from '@/lib/types';
import { crmFilterFields } from './crmFilterFields';

export function DealsFilterBar({
  pipelines, pipeline, onPipelineChange, members, loadingOwners, loadingStages, value, onChange, children, searchInput, footer,
}: {
  pipelines?: CRMPipeline[];
  pipeline?: CRMPipeline;
  onPipelineChange: (id: string) => void;
  members: AssignableMember[];
  loadingOwners?: boolean;
  loadingStages?: boolean;
  value?: QueryFilterGroup;
  onChange: (group?: QueryFilterGroup) => void;
  searchInput: ReactNode;
  footer?: ReactNode;
  children: ReactNode;
}) {
  const fields = useMemo(() => crmFilterFields(
    buildCRMDealQueryFields(members, pipeline?.stages ?? []), members,
    { stages: pipeline?.stages, loadingOwners, loadingStages },
  ), [members, pipeline, loadingOwners, loadingStages]);

  function selectPipeline(id: string) {
    if (id === pipeline?.id) return;
    if (value?.rules.some(rule => rule.field === 'stage_id')) {
      onChange(normalizeQueryFilterGroup({ ...value, rules: value.rules.filter(rule => rule.field !== 'stage_id') }));
    }
    onPipelineChange(id);
  }

  return (
    <QueryFilterBar key={pipeline?.id} label="Deal view controls" fields={fields}
      value={value} onChange={onChange} search={searchInput} footer={footer}
      prefix={pipelines && pipelines.length > 1 && (
        <QuietDropdown label="Pipeline" contentClassName="w-64" selected={pipeline ? [pipeline.id] : []}
          options={pipelines.map(p => ({ value: p.id, label: p.name }))} onSelect={selectPipeline}
          trigger={(
            <button type="button" aria-label={'Pipeline: ' + (pipeline?.name ?? 'Select pipeline')}
              className="inline-flex h-8 min-w-0 max-w-[calc(100%-7.5rem)] items-center gap-1.5 rounded-md px-1.5 text-sm font-medium hover:bg-quiet-hover max-sm:order-1 max-sm:flex-1 sm:max-w-[38%]">
              <span className="hidden text-quiet-text-tertiary lg:inline">Pipeline</span>
              <span className="truncate" title={pipeline?.name}>{pipeline?.name ?? 'Select pipeline'}</span>
              <ArrowDown01Icon className="size-3.5 shrink-0 text-quiet-text-tertiary" />
            </button>
          )} />
      )}>
      {children}
    </QueryFilterBar>
  );
}
