import assert from 'node:assert/strict';
import test from 'node:test';
import { trackCustomerIoPage } from '../src/lib/customer-io.mjs';

test('only production loads Customer.io and counts a page once per navigation', (t) => {
  const scripts = [];
  const otherAnalytics = {};
  globalThis.window = { location: {}, analytics: otherAnalytics };
  globalThis.document = {
    createElement: () => ({ setAttribute(name, value) { this[name] = value; } }),
    getElementsByTagName: () => [{ parentNode: { insertBefore: (tag) => scripts.push(tag) } }],
  };
  t.after(() => {
    delete globalThis.window;
    delete globalThis.document;
  });

  for (const hostname of ['localhost', 'stage.helpin.ai', 'app.helpin.ai', 'preview.pages.dev']) {
    window.location.hostname = hostname;
    trackCustomerIoPage('/');
  }
  assert.equal(scripts.length, 0);
  assert.equal(window.cioanalytics, undefined);

  window.location.hostname = 'helpin.ai';
  trackCustomerIoPage('/');
  trackCustomerIoPage('/');
  trackCustomerIoPage('/pricing');
  assert.equal(window.analytics, otherAnalytics);
  assert.equal(scripts[0]['data-global-customerio-analytics-key'], 'cioanalytics');
  assert.equal(new URL(scripts[0].src).origin, 'https://cdp.customer.io');
  assert.equal(window.cioanalytics._loadOptions.integrations['Customer.io In-App Plugin'].anonymousInApp, true);
  assert.deepEqual([...window.cioanalytics], [['page'], ['page']]);

  let pages = 0;
  window.cioanalytics = { page() { pages++; } };
  trackCustomerIoPage('/pricing');
  trackCustomerIoPage('/');
  assert.equal(pages, 1);
  assert.equal(scripts.length, 1);
});
