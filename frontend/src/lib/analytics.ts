import { APP_ANALYTICS_HOST, USERMAVEN_KEY, CUSTOMER_IO_WRITE_KEY } from '@edition/config';
export { APP_ANALYTICS_HOST, USERMAVEN_KEY, CUSTOMER_IO_WRITE_KEY } from '@edition/config';
import type { UsermavenOptions } from '@usermaven/sdk-js';
import { isImpersonating } from '@helpin-ai/support-core';
import { isImpersonationEntry } from './impersonationEntry';
import { getPageTitle } from './pageTitle';
import type { OrganizationWithRole, User, Workspace, WorkspaceAccess } from './types';




export const CUSTOMER_IO_WORKSPACE_OBJECT_TYPE_ID = '1';

type UsermavenInitOptions = Pick<UsermavenOptions, 'key' | 'tracking_host' | 'autocapture' | 'cookie_domain'>;

export type AnalyticsTraits = Record<string, unknown>;

export type AnalyticsClients = {
  usermaven: {
    init: (options: UsermavenInitOptions) => void;
    id: (traits: AnalyticsTraits) => void | Promise<void>;
    group: (traits: AnalyticsTraits) => void | Promise<void>;
    track: (eventName: string, properties?: Record<string, unknown>) => void;
    reset: () => void | Promise<void>;
  };
  customerio: {
    load: (settings: { writeKey: string }) => void;
    page: (properties: Record<string, string>) => void | Promise<unknown>;
    identify: (userId: string, traits?: AnalyticsTraits) => void | Promise<unknown>;
    group: (groupId: string, traits?: AnalyticsTraits) => void | Promise<unknown>;
    track: (eventName: string, properties?: Record<string, unknown>) => void | Promise<unknown>;
    reset: () => void;
  };
};

export type AnalyticsOptions = {
  hostname?: string;
  clients?: AnalyticsClients;
};

let initialized = false;
let defaultUsermavenClient: AnalyticsClients['usermaven'] | null = null;
let defaultCustomerIoClient: AnalyticsClients['customerio'] | null = null;
let defaultSdkPromise: Promise<void> | null = null;
let pendingUsermavenOptions: UsermavenInitOptions | null = null;
let pendingCustomerIoSettings: { writeKey: string } | null = null;
let customerIoLoaded = false;
const lastCustomerIoPath = new WeakMap<AnalyticsClients['customerio'], string>();
const customerIoIdentity = new WeakMap<AnalyticsClients['customerio'], string>();
const usermavenIdentityFingerprints = new WeakMap<AnalyticsClients['usermaven'], Map<string, string>>();

function identifyUsermavenWhenChanged(
  client: AnalyticsClients['usermaven'],
  scope: string,
  traits: AnalyticsTraits,
) {
  const fingerprint = JSON.stringify(traits);
  let fingerprints = usermavenIdentityFingerprints.get(client);
  if (!fingerprints) {
    fingerprints = new Map();
    usermavenIdentityFingerprints.set(client, fingerprints);
  }
  if (fingerprints.get(scope) === fingerprint) return;
  fingerprints.set(scope, fingerprint);
  void client.id(traits);
}

function ensureDefaultSdkClients() {
  if (!defaultSdkPromise) {
    defaultSdkPromise = Promise.all([
      import('@usermaven/sdk-js'),
      import('@customerio/cdp-analytics-browser'),
    ]).then(([usermavenSdk, customerIoSdk]) => {
      if (pendingUsermavenOptions && !defaultUsermavenClient) {
        const client = usermavenSdk.usermavenClient(pendingUsermavenOptions);
        defaultUsermavenClient = {
          init() {},
          id: (traits) => client.id(traits),
          group: (traits) => client.group(traits as Parameters<typeof client.group>[0]),
          track: (eventName, properties) => client.track(eventName, properties),
          reset: () => client.reset(),
        };
      }

      if (!defaultCustomerIoClient) {
        const client = new customerIoSdk.AnalyticsBrowser();
        // Override the SDK's raw URL, referrer and document title on every event.
        // Session restoration can identify a user before the first route resolves.
        let page = customerIoPageProperties('/');
        defaultCustomerIoClient = {
          load: (settings) => {
            client.load(settings, {
              globalAnalyticsKey: 'cioanalytics',
              initialPageview: false,
              integrations: { 'Customer.io In-App Plugin': { anonymousInApp: false } },
            });
          },
          page: (properties) => {
            page = properties;
            return client.page(page, { context: { page } });
          },
          identify: (userId, traits) => client.identify(userId, traits, { context: { page } }),
          group: (groupId, traits) => client.group(groupId, traits, { context: { page } }),
          track: (eventName, properties) => client.track(eventName, properties, { context: { page } }),
          reset: () => client.reset(),
        };
      }

      if (pendingCustomerIoSettings && defaultCustomerIoClient && !customerIoLoaded) {
        defaultCustomerIoClient.load(pendingCustomerIoSettings);
        customerIoLoaded = true;
      }
    });
  }
  return defaultSdkPromise;
}

const defaultClients: AnalyticsClients = {
  usermaven: {
    init(options) {
      pendingUsermavenOptions = options;
      void ensureDefaultSdkClients();
    },
    id(traits) {
      void ensureDefaultSdkClients().then(() => defaultUsermavenClient?.id(traits));
    },
    group(traits) {
      void ensureDefaultSdkClients().then(() => defaultUsermavenClient?.group(traits));
    },
    track(eventName, properties) {
      void ensureDefaultSdkClients().then(() => defaultUsermavenClient?.track(eventName, properties));
    },
    reset() {
      void ensureDefaultSdkClients().then(() => defaultUsermavenClient?.reset());
    },
  },
  customerio: {
    load(settings) {
      pendingCustomerIoSettings = settings;
      void ensureDefaultSdkClients();
    },
    page(properties) {
      void ensureDefaultSdkClients().then(() => defaultCustomerIoClient?.page(properties));
    },
    identify(userId, traits) {
      void ensureDefaultSdkClients().then(() => defaultCustomerIoClient?.identify(userId, traits));
    },
    group(groupId, traits) {
      void ensureDefaultSdkClients().then(() => defaultCustomerIoClient?.group(groupId, traits));
    },
    track(eventName, properties) {
      void ensureDefaultSdkClients().then(() => defaultCustomerIoClient?.track(eventName, properties));
    },
    reset() {
      void ensureDefaultSdkClients().then(() => defaultCustomerIoClient?.reset());
    },
  },
};

function currentHostname() {
  return typeof window === 'undefined' ? '' : window.location.hostname;
}

function clientsFor(options?: AnalyticsOptions) {
  return options?.clients ?? defaultClients;
}

function hostFor(options?: AnalyticsOptions) {
  return options?.hostname ?? currentHostname();
}

export function getUsermavenAnonymousId() {
  if (typeof document === 'undefined') return undefined;
  const cookie = document.cookie.split('; ').find((entry) => entry.startsWith('__eventn_id_'));
  if (!cookie) return undefined;
  const value = cookie.slice(cookie.indexOf('=') + 1);
  try {
    return decodeURIComponent(value);
  } catch {
    return value;
  }
}

export function shouldEnableAppAnalytics(hostname = currentHostname()) {
  // A view-as tab must not be recorded as the customer.
  if (isImpersonating() || isImpersonationEntry) return false;
  return Boolean(APP_ANALYTICS_HOST) && hostname === APP_ANALYTICS_HOST;
}

export function initializeAppAnalytics(options?: AnalyticsOptions) {
  if (!shouldEnableAppAnalytics(hostFor(options))) return false;
  if (!options?.clients && initialized) return true;

  const clients = clientsFor(options);
  clients.usermaven.init({
    key: USERMAVEN_KEY,
    tracking_host: 'https://events.usermaven.com',
    autocapture: true,
    cookie_domain: 'helpin.ai',
  });
  clients.customerio.load({ writeKey: CUSTOMER_IO_WRITE_KEY });
  if (!options?.clients) initialized = true;
  return true;
}

function splitFullName(fullName: string) {
  const parts = fullName.trim().split(/\s+/).filter(Boolean);
  if (parts.length === 0) return { firstName: undefined, lastName: undefined };
  if (parts.length === 1) return { firstName: parts[0], lastName: undefined };
  return { firstName: parts[0], lastName: parts.slice(1).join(' ') };
}

function emailDomain(email: string) {
  const [, domain] = email.split('@');
  return domain?.toLowerCase() || undefined;
}

function websiteDomain(websiteUrl?: string) {
  if (!websiteUrl) return undefined;
  try {
    return new URL(websiteUrl).hostname.replace(/^www\./, '').toLowerCase();
  } catch {
    return undefined;
  }
}

function daysUntil(isoDate?: string) {
  if (!isoDate) return undefined;
  const time = new Date(isoDate).getTime();
  if (!Number.isFinite(time)) return undefined;
  return Math.max(0, Math.ceil((time - Date.now()) / 86_400_000));
}

function isAnalyticsOptions(value: unknown): value is AnalyticsOptions {
  return !!value && typeof value === 'object' && ('hostname' in value || 'clients' in value);
}

function normalizeUserArgs(
  organizationOrOptions?: OrganizationWithRole | AnalyticsOptions | null,
  maybeOptions?: AnalyticsOptions,
) {
  if (isAnalyticsOptions(organizationOrOptions)) {
    return { organization: undefined, options: organizationOrOptions };
  }
  return { organization: organizationOrOptions ?? undefined, options: maybeOptions };
}

function normalizeWorkspaceArgs(
  organizationOrOptions?: OrganizationWithRole | AnalyticsOptions | null,
  maybeOptions?: AnalyticsOptions,
) {
  if (isAnalyticsOptions(organizationOrOptions)) {
    return { organization: undefined, options: organizationOrOptions };
  }
  return { organization: organizationOrOptions ?? undefined, options: maybeOptions };
}

export function buildAnalyticsOrganizationTraits(organization: OrganizationWithRole, workspaces?: Workspace[]): AnalyticsTraits {
  const traits: AnalyticsTraits = {
    id: organization.id,
    name: organization.name,
    created_at: organization.created_at,
    custom: {
      organization_slug: organization.slug,
      owner_user_id: organization.owner_id,
      organization_role: organization.role,
      has_logo: !!organization.logo_url,
    },
  };
  if (workspaces) {
    const paid = workspaces.filter((workspace) => workspace.billing?.status === 'active');
    const trialing = workspaces.filter((workspace) => workspace.billing?.trialing);
    traits.custom = {
      ...(traits.custom as Record<string, unknown>),
      workspace_count: workspaces.length,
      paid_workspace_count: paid.length,
      trialing_workspace_count: trialing.length,
      organization_trialing: trialing.length > 0,
      organization_plan_mix: [...new Set(workspaces.map((workspace) => getWorkspaceAnalyticsPlan(workspace)))].sort(),
    };
  }
  return traits;
}

export function buildAnalyticsUserTraits(user: User, organization?: OrganizationWithRole | null, workspaces?: Workspace[]): AnalyticsTraits {
  const { firstName, lastName } = splitFullName(user.full_name);
  const traits: AnalyticsTraits = {
    id: user.id,
    email: user.email,
    full_name: user.full_name,
    first_name: firstName,
    last_name: lastName,
    created_at: user.created_at,
    updated_at: user.updated_at,
    email_verified: !!user.email_verified,
    email_verified_at: user.email_verified_at,
    default_workspace_id: user.default_workspace_id,
    two_fa_enabled: !!user.two_fa_enabled,
    mfa_satisfied_in_token: !!user.mfa_satisfied_in_token,
    avatar_style: user.avatar_style,
    avatar_background_mode: user.avatar_background_mode,
    custom: {
      has_default_workspace: !!user.default_workspace_id,
      signup_domain: emailDomain(user.email),
      has_avatar: !!user.avatar_url || !!user.avatar_style,
      profile_complete: !!user.full_name?.trim() && !!user.email_verified,
    },
  };
  if (organization) {
    traits.company = buildAnalyticsOrganizationTraits(organization, workspaces);
  }
  return traits;
}

export function getWorkspaceAnalyticsPlan(workspace: Workspace) {
  return workspace.billing?.plan ?? 'unknown';
}

export function buildAnalyticsWorkspaceTraits(
  workspace: Workspace,
  access?: WorkspaceAccess | null,
  organization?: OrganizationWithRole | null,
): AnalyticsTraits {
  const billing = workspace.billing;
  const modules = access?.modules ?? [];
  return {
    id: workspace.id,
    name: workspace.name,
    created_at: workspace.created_at,
    website: workspace.website_url,
    plan: getWorkspaceAnalyticsPlan(workspace),
    custom: {
      workspace_slug: workspace.slug,
      workspace_key: workspace.workspace_key,
      organization_id: workspace.organization_id,
      organization_name: organization?.name,
      organization_slug: organization?.slug,
      organization_role: organization?.role,
      owner_user_id: workspace.owner_id,
      website_domain: websiteDomain(workspace.website_url),
      billing_status: billing?.status,
      billing_interval: billing?.billing_interval,
      trialing: !!billing?.trialing,
      trial_ends_at: billing?.trial_ends_at,
      trial_days_left: daysUntil(billing?.trial_ends_at),
      locked: !!billing?.locked,
      ai_usage_used_microusd: billing?.ai_usage_used_microusd,
      ai_usage_remaining_microusd: billing?.ai_usage_remaining_microusd,
      ai_usage_model: 'percentage_allowance',
      seat_limit: billing?.seat_limit,
      seat_usage: billing?.seat_usage,
      seat_over_limit: billing?.seat_over_limit,
      has_company_product_context: !!workspace.company_product_context?.trim(),
      modules,
      module_count: modules.length,
      team_membership_count: access?.team_memberships?.length ?? 0,
      workspace_role: access?.membership?.role ?? workspace.role,
      membership_status: access?.membership?.status,
    },
  };
}


export function buildCustomerIoWorkspaceTraits(workspace: Workspace, access?: WorkspaceAccess | null): AnalyticsTraits {
  const billing = workspace.billing;
  const modules = access?.modules ?? [];
  return {
    objectTypeId: CUSTOMER_IO_WORKSPACE_OBJECT_TYPE_ID,
    name: workspace.name,
    created_at: workspace.created_at,
    website: workspace.website_url,
    workspace_id: workspace.id,
    workspace_slug: workspace.slug,
    workspace_key: workspace.workspace_key,
    organization_id: workspace.organization_id,
    owner_user_id: workspace.owner_id,
    website_domain: websiteDomain(workspace.website_url),
    plan: getWorkspaceAnalyticsPlan(workspace),
    billing_status: billing?.status,
    billing_interval: billing?.billing_interval,
    trialing: !!billing?.trialing,
    trial_ends_at: billing?.trial_ends_at,
    trial_days_left: daysUntil(billing?.trial_ends_at),
    locked: !!billing?.locked,
    ai_usage_used_microusd: billing?.ai_usage_used_microusd,
    ai_usage_remaining_microusd: billing?.ai_usage_remaining_microusd,
    seat_limit: billing?.seat_limit,
    seat_usage: billing?.seat_usage,
    seat_over_limit: billing?.seat_over_limit,
    has_company_product_context: !!workspace.company_product_context?.trim(),
    modules,
    module_count: modules.length,
    relationshipAttributes: {
      workspace_role: access?.membership?.role ?? workspace.role,
      membership_status: access?.membership?.status,
      team_membership_count: access?.team_memberships?.length ?? 0,
    },
  };
}

export function identifyAnalyticsUser(
  user: User | null | undefined,
  organizationOrOptions?: OrganizationWithRole | AnalyticsOptions | null,
  maybeOptions?: AnalyticsOptions,
) {
  const { organization, options } = normalizeUserArgs(organizationOrOptions, maybeOptions);
  if (!user || !shouldEnableAppAnalytics(hostFor(options))) return;
  const traits = buildAnalyticsUserTraits(user, organization);
  const clients = clientsFor(options);
  identifyUsermavenWhenChanged(clients.usermaven, `user:${user.id}`, traits);
  const fingerprint = JSON.stringify(traits);
  if (customerIoIdentity.get(clients.customerio) === fingerprint) return;
  customerIoIdentity.set(clients.customerio, fingerprint);
  void clients.customerio.identify(user.id, traits);
}

export function identifyAnalyticsWorkspace(
  workspace: Workspace | null | undefined,
  access?: WorkspaceAccess | null,
  organizationOrOptions?: OrganizationWithRole | AnalyticsOptions | null,
  maybeOptions?: AnalyticsOptions,
) {
  const { options } = normalizeWorkspaceArgs(organizationOrOptions, maybeOptions);
  if (!workspace || !shouldEnableAppAnalytics(hostFor(options))) return;
  const customerIoTraits = buildCustomerIoWorkspaceTraits(workspace, access);
  const clients = clientsFor(options);
  void clients.customerio.group(workspace.id, customerIoTraits);
}

export function identifyAnalyticsOrganization(
  organization: OrganizationWithRole | null | undefined,
  user?: User | null,
  options?: AnalyticsOptions,
  workspaces?: Workspace[],
) {
  if (!organization || !shouldEnableAppAnalytics(hostFor(options))) return;
  const clients = clientsFor(options);
  if (user) {
    identifyUsermavenWhenChanged(
      clients.usermaven,
      `organization:${organization.id}:user:${user.id}`,
      buildAnalyticsUserTraits(user, organization, workspaces),
    );
  }
}

function customerIoPageProperties(route: string): Record<string, string> {
  return {
    path: route,
    url: `https://${APP_ANALYTICS_HOST}${route}`,
    title: getPageTitle(route),
    referrer: '',
    search: '',
  };
}

export function trackAnalyticsPage(pathname: string, route: string, options?: AnalyticsOptions) {
  if (!shouldEnableAppAnalytics(hostFor(options))) return;
  const { customerio } = clientsFor(options);
  // Count visits to different records, but send only the route template.
  if (lastCustomerIoPath.get(customerio) === pathname) return;
  lastCustomerIoPath.set(customerio, pathname);
  void customerio.page(customerIoPageProperties(route));
}

export function trackAnalyticsEvent(
  eventName: string,
  properties?: Record<string, unknown>,
  options?: AnalyticsOptions,
) {
  if (!shouldEnableAppAnalytics(hostFor(options))) return;
  const clients = clientsFor(options);
  clients.usermaven.track(eventName, properties);
  void clients.customerio.track(eventName, properties);
}



export function resetAnalytics(options?: AnalyticsOptions) {
  if (!shouldEnableAppAnalytics(hostFor(options))) return;
  const clients = clientsFor(options);
  usermavenIdentityFingerprints.delete(clients.usermaven);
  customerIoIdentity.delete(clients.customerio);
  lastCustomerIoPath.delete(clients.customerio);
  void clients.usermaven.reset();
  clients.customerio.reset();
}
