import { useMemo, type ReactNode } from 'react';
import { QuietFilterDropdown, QuietSearchInput } from '@/components/design-system/quiet';
import { QueryFilterBar } from '@/components/ui/query-builder/QueryFilterBar';
import { companyFilterForAPI, companyFilterForDisplay } from '@/lib/crmCompanyFilters';
import type { QueryBuilderFieldDefinition, QueryFilterGroup } from '@/lib/queryBuilder';
import type { AssignableMember } from '@/lib/types';
import type { CompanyGroupByOption } from './CompaniesTable';
import { crmFilterFields } from './crmFilterFields';

const groups = [
  { value: 'none', label: 'None' },
  { value: 'industry', label: 'Industry' },
  { value: 'owner', label: 'Owner' },
];

export function CompaniesFilterBar({
  definitions, members, loadingOwners, value, onChange, search, onSearch, groupBy, onGroupBy, children,
}: {
  definitions: QueryBuilderFieldDefinition[];
  members: AssignableMember[];
  loadingOwners: boolean;
  value?: QueryFilterGroup;
  onChange: (group?: QueryFilterGroup) => void;
  search: string;
  onSearch: (search: string) => void;
  groupBy: CompanyGroupByOption;
  onGroupBy: (group: CompanyGroupByOption) => void;
  children: ReactNode;
}) {
  const fields = useMemo(() => crmFilterFields(definitions, members, { loadingOwners }), [definitions, members, loadingOwners]);
  return (
    <QueryFilterBar label="Company view controls" fields={fields} uniqueFields value={companyFilterForDisplay(value, fields)}
      onChange={next => onChange(companyFilterForAPI(next, fields))}
      search={<QuietSearchInput toolbar containerClassName="max-sm:min-w-0 max-sm:flex-1" placeholder="Search companies"
        value={search} onValueChange={onSearch} />}>
      <div className="ml-auto flex max-w-full items-center gap-1">
        <QuietFilterDropdown label="Group by" showLabel="inline" value={groupBy} options={groups}
          onChange={next => onGroupBy(next as CompanyGroupByOption)} popoverClassName="w-48" />
        {children}
      </div>
    </QueryFilterBar>
  );
}
