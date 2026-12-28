import { TablePage } from '@/components/design-system/table-toolbar';
import { useCallback, useDeferredValue, useMemo, useState } from 'react';
import { useNavigate, useSearch } from '@tanstack/react-router';
import { PlusSignIcon } from '@/lib/icons';
import { QuietPageHeader, QuietPrimaryAction } from '@/components/design-system/quiet';
import { QueryFilterEmptyState } from '@/components/ui/query-builder/QueryFilterBar';
import { useWorkspaceStore } from '@/stores/workspaceStore';
import { useInfiniteCompanies } from '@/hooks/useInfiniteCompanies';
import { useAssignableWorkspaceMembers } from '@/hooks/useAssignableWorkspaceMembers';
import { buildAssignableMemberNameMap } from '@/lib/assignableMembers';
import {
  CompaniesTable,
  type CompanyGroupByOption,
} from '@/components/crm/CompaniesTable';
import { CreateCompanyDialog } from '@/components/crm/CreateCompanyDialog';
import { CompanySLATierBulkBar } from '@/components/crm/CompanySLATierBulkBar';
import { usePermissions, useWorkspaceAccess } from '@/hooks/queries';
import { useSLATiers } from '@/hooks/queries/useSupportSLATiers';
import { useCustomFields } from '@/hooks/queries/useCustomFields';
import { CRMDataEmptyState, CRMListError } from '@/components/crm/CRMDataEmptyState';
import { CompaniesFilterBar } from '@/components/crm/CompaniesFilterBar';
import { useCompanyFilterOptions } from '@/hooks/useCompanyFilterOptions';
import { useTitle } from '@/hooks/useTitle';
import { buildCompanyFilterDefinitions, readCompanyFilters } from '@/lib/crmCompanyFilters';
import { serializeQueryFilterGroup, type QueryFilterGroup } from '@/lib/queryBuilder';

export function CompaniesPage() {
  useTitle('Companies');
  const [tableToolbarContainer, setTableToolbarContainer] = useState<HTMLSpanElement | null>(null);
  const { currentWorkspace } = useWorkspaceStore();
  const wsId = currentWorkspace?.id ?? '';
  const wsSlug = currentWorkspace?.slug ?? '';
  const navigate = useNavigate();
  // Support admins set SLA tiers in bulk once the workspace has tiers.
  const { data: workspaceAccess } = useWorkspaceAccess(wsId);
  const canAdministerSupport = usePermissions(workspaceAccess).has('support.admin');
  const { data: slaTiers } = useSLATiers(wsId, canAdministerSupport);
  const canSetSLATier = canAdministerSupport && (slaTiers?.length ?? 0) > 0;
  const [search, setSearch] = useState('');
  const [groupBy, setGroupBy] = useState<CompanyGroupByOption>('none');
  const [showCreate, setShowCreate] = useState(false);

  // Applied filters live in the URL as a query-builder group, as on Deals and Contacts.
  const routeSearch = useSearch({ strict: false }) as { filters?: string };
  const { data: filterOptions } = useCompanyFilterOptions(wsId);
  const { members: assignableMembers, loading: loadingOwners } = useAssignableWorkspaceMembers(wsId);
  const { fields: fieldDefinitions } = useCustomFields(wsId, 'crm_company');
  const filterDefinitions = useMemo(
    () => buildCompanyFilterDefinitions(filterOptions, assignableMembers, fieldDefinitions),
    [filterOptions, assignableMembers, fieldDefinitions],
  );
  const appliedFilters = readCompanyFilters(routeSearch.filters);
  const serializedFilters = serializeQueryFilterGroup(appliedFilters);
  const setAppliedFilters = useCallback((next?: QueryFilterGroup) => {
    void navigate({
      search: (previous: Record<string, unknown>) => ({
        ...previous,
        filters: serializeQueryFilterGroup(next),
      }),
      replace: true,
    } as never);
  }, [navigate]);
  const hasActiveFilters = Boolean(serializedFilters);

  const customPropertyKeys = useMemo(
    () => (filterOptions?.custom_properties ?? []).map((summary) => summary.key),
    [filterOptions],
  );

  const {
    data,
    isLoading,
    isError,
    refetch,
    fetchNextPage,
    hasNextPage,
    isFetchingNextPage,
  } = useInfiniteCompanies(wsId, { search: search || undefined, filters: serializedFilters });
  const companies = useMemo(
    () => data?.pages.flatMap((page) => page.data) ?? [],
    [data],
  );
  const deferredCompanies = useDeferredValue(companies);
  const totalCount = data?.pages[0]?.total ?? 0;
  const normalizedSearch = search.trim();
  const isNarrowed = !!normalizedSearch || hasActiveFilters;
  const showCompaniesEmptyState = !isLoading && deferredCompanies.length === 0 && totalCount === 0 && !isNarrowed;
  const showNoResultsState = !isLoading && deferredCompanies.length === 0 && isNarrowed;

  const ownerNameMap = useMemo(
    () => buildAssignableMemberNameMap(assignableMembers),
    [assignableMembers],
  );

  const clearSearchAndFilters = () => {
    setSearch('');
    setAppliedFilters(undefined);
  };

  return (
    <TablePage className="flex h-full flex-col">
      <QuietPageHeader
        variant="shell"
        tableToolbar
        title="Companies"
        className="max-[360px]:[&>div]:gap-1.5"
        context={!isLoading ? totalCount : undefined}
        actions={(
          <QuietPrimaryAction className="gap-1.5 max-[430px]:size-9 max-[430px]:p-0" title="Add company" onClick={() => setShowCreate(true)}>
            <PlusSignIcon className="h-4 w-4" />
            <span className="max-[430px]:sr-only">Add company</span>
          </QuietPrimaryAction>
        )}
      />

      <CompaniesFilterBar key={wsId} definitions={filterDefinitions} members={assignableMembers} loadingOwners={loadingOwners}
        value={appliedFilters} onChange={setAppliedFilters} search={search} onSearch={setSearch}
        groupBy={groupBy} onGroupBy={setGroupBy}>
        <span ref={setTableToolbarContainer} className="contents" />
      </CompaniesFilterBar>

      {/* Content */}
      <div className="min-h-0 flex-1 overflow-hidden p-3">
        {isError && !data ? (
          <CRMListError entity="companies" retry={() => void refetch()} />
        ) : showCompaniesEmptyState ? (
          <CRMDataEmptyState
            kind="companies"
            onCreateClick={() => setShowCreate(true)}
          />
        ) : showNoResultsState ? (
          <QueryFilterEmptyState
            entity="companies"
            search={normalizedSearch}
            hasFilters={hasActiveFilters}
            onClear={clearSearchAndFilters}
          />
        ) : (
          <CompaniesTable
            key={wsId}
            companies={deferredCompanies}
            customPropertyKeys={customPropertyKeys}
            workspaceId={wsId}
            assignableMembers={assignableMembers}
            ownerNameMap={ownerNameMap}
            groupBy={groupBy}
            isLoading={isLoading}
            hasNextPage={!!hasNextPage}
            isFetchingNextPage={isFetchingNextPage}
            onFetchNextPage={fetchNextPage}
            onRowClick={(id) => navigate({ to: '/w/$slug/crm/companies/$companyId', params: { slug: wsSlug, companyId: id } })}
            onCreateClick={() => setShowCreate(true)}
            onCompanyUpdated={() => refetch()}
            onCompanyDeleted={() => refetch()}
            toolbarContainer={tableToolbarContainer}
            renderBulkActions={canSetSLATier ? (companyIds, clearSelection) => (
              <CompanySLATierBulkBar workspaceId={wsId} companyIds={companyIds} tiers={slaTiers ?? []} onClearSelection={clearSelection} />
            ) : undefined}
          />
        )}
      </div>

      <CreateCompanyDialog open={showCreate} onOpenChange={setShowCreate} />
    </TablePage>
  );
}
