import { useState } from 'react';
import { createRoot } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { CompaniesTable } from '@/components/crm/CompaniesTable';
import { TooltipProvider } from '@/components/ui/tooltip';
import type { CRMCompany } from '@/lib/crmTypes';
import '@/index.css';

const companies: CRMCompany[] = Array.from({ length: 60 }, (_, index) => ({
  id: String(index),
  workspace_id: 'test',
  display_id: 'C-' + index,
  name: index % 2 ? 'Example manufacturing company ' + index : 'Example ' + index,
  employee_count: index + 1,
  custom_properties: {},
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
}));

export function CompaniesTableHarness() {
  const [selected, setSelected] = useState('');
  return (
    <main className="flex h-screen flex-col px-3">
      <output>{selected}</output>
      <CompaniesTable
        companies={companies}
        workspaceId="test"
        assignableMembers={[]}
        ownerNameMap={new Map()}
        groupBy="none"
        isLoading={false}
        onRowClick={setSelected}
      />
    </main>
  );
}

createRoot(document.getElementById('root')!).render(
  <QueryClientProvider client={new QueryClient()}>
    <TooltipProvider><CompaniesTableHarness /></TooltipProvider>
  </QueryClientProvider>,
);
