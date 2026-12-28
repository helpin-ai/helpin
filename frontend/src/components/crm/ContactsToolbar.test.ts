import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

describe('Contacts toolbar layout', () => {
  it('keeps search and filters on the left and table controls on the right', () => {
    const pageSource = readFileSync(resolve(__dirname, '../../pages/crm/Contacts.tsx'), 'utf8');
    const tableSource = readFileSync(resolve(__dirname, './ContactsTable.tsx'), 'utf8');

    const toolbar = readFileSync(resolve(__dirname, '../ui/query-builder/QueryFilterBar.tsx'), 'utf8');
    expect(pageSource).toContain('<ContactsFilterBar');
    expect(pageSource).toContain('placeholder="Search contacts"');
    expect(toolbar).toContain('{search}');
    expect(toolbar.indexOf('{search}')).toBeLessThan(toolbar.indexOf('<QueryBuilderPopover'));
    expect(toolbar.indexOf('<QueryBuilderPopover')).toBeLessThan(toolbar.indexOf('{children}'));
    expect(pageSource).toContain('context={!isLoading ? totalCount : undefined}');
    expect(pageSource).toContain('max-w-full flex-wrap items-center justify-end');
    expect(pageSource).toContain('hidden h-7 text-xs sm:inline-flex');
    expect(pageSource).toContain('<span ref={setTableToolbarContainer} className="contents" />');
    expect(toolbar).toContain('aria-label="Applied filters"');
    expect(toolbar.indexOf('</header>')).toBeLessThan(toolbar.indexOf('aria-label="Applied filters"'));
    expect(pageSource).toContain('toolbarContainer={tableToolbarContainer}');
    expect(tableSource).toContain('createPortal(tableToolbar, toolbarContainer)');
    expect(tableSource).toContain('<QuietFilterDropdown label="Group by" showLabel="inline"');
    expect(tableSource).not.toContain('totalCount?: number');
  });

  it('uses the Tasks display-columns icon across CRM list controls', () => {
    const taskMenuSource = readFileSync(resolve(__dirname, '../pm/ListDisplayMenu.tsx'), 'utf8');
    const sharedMenuSource = readFileSync(resolve(__dirname, './ColumnVisibilityPopover.tsx'), 'utf8');
    const dealMenuSource = readFileSync(resolve(__dirname, './DealDisplayMenu.tsx'), 'utf8');
    const companiesPageSource = readFileSync(resolve(__dirname, '../../pages/crm/Companies.tsx'), 'utf8');

    expect(readFileSync(resolve(__dirname, '../design-system/display-settings-menu.tsx'), 'utf8')).toContain('ColumnsThreeCogIcon');
    expect(taskMenuSource).toContain('DisplaySettingsMenu');
    expect(sharedMenuSource).toContain('<ColumnsThreeCogIcon');
    expect(sharedMenuSource).not.toContain('ViewIcon');
    expect(dealMenuSource).toContain('DisplaySettingsMenu');
    expect(dealMenuSource).not.toContain('Settings02Icon');
    expect(companiesPageSource).toContain('toolbarContainer={tableToolbarContainer}');
  });
});
