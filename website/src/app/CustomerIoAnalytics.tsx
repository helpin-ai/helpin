'use client';

import { usePathname } from 'next/navigation';
import { useEffect } from 'react';
import { trackCustomerIoPage } from '@/lib/customer-io.mjs';

export function CustomerIoAnalytics() {
  const pathname = usePathname();
  useEffect(() => {
    trackCustomerIoPage(pathname);
  }, [pathname]);
  return null;
}
