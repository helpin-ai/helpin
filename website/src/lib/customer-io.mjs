// Customer.io's generated browser snippet, with the page call owned by the router.
function loadCustomerIo() {
  const globalKey = 'cioanalytics';
  const analytics = (window[globalKey] = window[globalKey] || []);
  if (analytics.initialize || analytics.invoked) return analytics;

  analytics.invoked = true;
  analytics.methods = [
    'trackSubmit', 'trackClick', 'trackLink', 'trackForm', 'pageview', 'identify',
    'reset', 'group', 'track', 'ready', 'alias', 'debug', 'page', 'once', 'off',
    'on', 'addSourceMiddleware', 'addIntegrationMiddleware', 'setAnonymousId',
    'addDestinationMiddleware', 'setUserJwt',
  ];
  analytics.factory = (method) => (...args) => {
    analytics.push([method, ...args]);
    return analytics;
  };
  for (const method of analytics.methods) analytics[method] = analytics.factory(method);
  analytics.load = (key, options) => {
    const script = document.createElement('script');
    script.type = 'text/javascript';
    script.async = true;
    script.setAttribute('data-global-customerio-analytics-key', globalKey);
    script.src = 'https://cdp.customer.io/v1/analytics-js/snippet/' + key + '/analytics.min.js';
    const first = document.getElementsByTagName('script')[0];
    first.parentNode.insertBefore(script, first);
    analytics._writeKey = key;
    analytics._loadOptions = options;
  };
  analytics.SNIPPET_VERSION = '4.15.3';
  analytics.load('pk_us_9OOkSpdHrsAwV03mD3mtStRcGCEqGelj_07bOsq', {
    integrations: { 'Customer.io In-App Plugin': { anonymousInApp: true } },
  });
  return analytics;
}

let lastPath;

export function trackCustomerIoPage(pathname) {
  if (window.location.hostname !== 'helpin.ai' || !pathname || pathname === lastPath) return;
  lastPath = pathname;
  const analytics = window.cioanalytics?.page ? window.cioanalytics : loadCustomerIo();
  analytics.page();
}
