import { describe, expect, it } from 'vitest';

import { normalizeCommandSearchText } from '@/components/search/searchCommandPaletteModel';

describe('normalizeCommandSearchText', () => {
  it('treats punctuation as word separators', () => {
    expect(normalizeCommandSearchText('Billing | Invoices / API-v2')).toBe('billing invoices api v2');
  });
});
