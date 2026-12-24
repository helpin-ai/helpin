import { useMemo, type ReactNode } from 'react';
import { QueryFilterBar } from '@/components/ui/query-builder/QueryFilterBar';
import { useContactsSearchParams } from '@/hooks/useContactsSearchParams';
import { useContactFilterOptions } from '@/hooks/useContactFilterOptions';
import { useCustomFields } from '@/hooks/queries/useCustomFields';
import { buildCRMContactQueryFields } from '@/lib/crmContactQueryBuilder';
import { serializeQueryFilterGroup, type QueryFilterGroup } from '@/lib/queryBuilder';
import type { AssignableMember } from '@/lib/types';
import { crmFilterFields } from './crmFilterFields';

const legacyFields = [
  ['owner', 'owner_member_id'],
  ['stage', 'lifecycle_stage'],
  ['status', 'lead_status'],
] as const;
const clearLegacy = { stage: undefined, status: undefined, owner: undefined };

export function ContactsFilterBar({ workspaceId, assignableMembers, loadingOwners, searchInput, children }: {
  workspaceId: string;
  assignableMembers: AssignableMember[];
  loadingOwners?: boolean;
  searchInput: ReactNode;
  children: ReactNode;
}) {
  const { search, filterGroup, setParam, setParams, setFilterGroup } = useContactsSearchParams();
  const { data: options } = useContactFilterOptions(workspaceId);
  const { fields: definitions } = useCustomFields(workspaceId, 'crm_contact');
  const fields = useMemo(() => crmFilterFields(
    buildCRMContactQueryFields(assignableMembers, options, definitions), assignableMembers, { loadingOwners },
  ), [assignableMembers, options, definitions, loadingOwners]);

  // Legacy query parameters are ANDed with the structured group by the server.
  // Fold them into an AND group only when edited, never into an OR group.
  const legacy = legacyFields.flatMap(([key, field]) => {
    const value = search[key];
    return value ? [{ field, value, setValue: (next?: string) => setParam(key, next) }] : [];
  });
  const merge = legacy.length > 0 && filterGroup?.logic !== 'or';
  const value: QueryFilterGroup | undefined = merge ? {
    logic: 'and',
    rules: [
      ...(filterGroup?.rules ?? []),
      ...legacy.map(({ field, value }) => ({ field, operator: 'is' as const, value })),
    ],
  } : filterGroup;

  return (
    <QueryFilterBar padded label="Contact view controls" fields={fields} search={searchInput} value={value}
      scope={merge ? [] : legacy}
      onClearAll={() => setParams({ ...clearLegacy, filters: undefined })}
      onChange={merge ? next => setParams({ ...clearLegacy, filters: serializeQueryFilterGroup(next) }) : setFilterGroup}>
      {children}
    </QueryFilterBar>
  );
}
