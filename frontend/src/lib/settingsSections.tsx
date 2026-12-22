import { systemStatusEnabled } from '@edition/config';
import { billingSettingsSections } from '@edition/settings';
import type { FC, CSSProperties } from 'react';
import type { Permission, WorkspaceModule } from '@/lib/types';
import { emailDeliveryAccess } from './emailDeliveryAccess';
import { workspaceSurface } from './workspaceSurface';
import { HugeiconsIcon } from '@hugeicons/react';
import {
  UserIcon,
  Building03Icon,
  CreditCardIcon,
  PlugSocketIcon,
  SourceCodeIcon,
  Notification02Icon,
  Settings01Icon,
  UserGroupIcon,
  UserMultipleIcon,
  BookOpen01Icon,
  ArrowReloadHorizontalIcon,
  Tag01Icon,
  File01Icon,
  RepeatIcon,
  Robot01Icon,
  GitBranchIcon,
  FileImportIcon,
  HelpCircleIcon,
  LinkForwardIcon,
  FolderKanbanIcon,
  Mail01Icon,
  Calendar03Icon,
  SlidersHorizontalIcon,
  BubbleChatIcon,
  Route01Icon,
  Shield01Icon,
  Shield02Icon,
  Globe02Icon,
  Key01Icon,
  AiNetworkIcon,
  DashboardSpeed01Icon,
  ServerStack01Icon,
  UserSharingIcon,
  Timer01Icon,
  LeftToRightListBulletIcon,
  WebhookIcon,
} from '@hugeicons/core-free-icons';

export type IconComponent = FC<{ className?: string; style?: CSSProperties }>;

type HugeIconData = Parameters<typeof HugeiconsIcon>[0]['icon'];

function hi(icon: HugeIconData): IconComponent {
  const C = ({ className, style }: { className?: string; style?: CSSProperties }) => (
    <HugeiconsIcon icon={icon} className={className} style={style} strokeWidth={2} />
  );
  return C;
}

const Profile = hi(UserIcon);
const Security = hi(Shield02Icon);
const Account = hi(Building03Icon);
const Billing = hi(CreditCardIcon);
const Repositories = hi(SourceCodeIcon);
const Notifications = hi(Notification02Icon);
const General = hi(Settings01Icon);
const Members = hi(UserGroupIcon);
const Teams = hi(UserMultipleIcon);
const Knowledge = hi(BookOpen01Icon);
const Workflows = hi(ArrowReloadHorizontalIcon);
const Labels = hi(Tag01Icon);
const TaskTemplates = hi(File01Icon);
const RecurringTasks = hi(RepeatIcon);
const Automations = hi(Robot01Icon);
const Delivery = hi(GitBranchIcon);
const ImportExport = hi(FileImportIcon);
const HelpCenter = hi(HelpCircleIcon);
const Redirects = hi(LinkForwardIcon);
const Pipelines = hi(FolderKanbanIcon);
const EmailAccounts = hi(Mail01Icon);
const Meetings = hi(Calendar03Icon);
const Autonomy = hi(SlidersHorizontalIcon);
const ChatWidget = hi(BubbleChatIcon);
const CustomerPortal = hi(Globe02Icon);
const SLAPolicies = hi(Timer01Icon);
const Fields = hi(LeftToRightListBulletIcon);
const Webhooks = hi(WebhookIcon);
const Channels = hi(BubbleChatIcon);
const InboxesRouting = hi(Route01Icon);
const Access = hi(Shield01Icon);
const MCP = hi(PlugSocketIcon);
const ExternalMCP = hi(Globe02Icon);
const ExternalAgents = hi(UserSharingIcon);
const AIConnections = hi(Key01Icon);
const WorkspaceAI = hi(AiNetworkIcon);
const SystemStatus = hi(DashboardSpeed01Icon);
const Server = hi(ServerStack01Icon);

export type SettingsSection =
  | 'ai'
  | 'email-delivery'
  | 'general'
  | 'members'
  | 'teams'
  | 'access'
  | 'system-status'
  | 'server'
  | 'mcp'
  | 'external-tools'
  | 'external-agents'
  | 'billing'
  | 'repositories'
  | 'knowledge'
  | 'workflows'
  | 'labels'
  | 'task-templates'
  | 'recurring-tasks'
  | 'automations'
  | 'delivery'
  | 'import'
  | 'helpcenter'
  | 'redirects'
  | 'crm-pipelines'
  | 'crm-fields'
  | 'crm-email'
  | 'crm-meetings'
  | 'crm-autonomy'
  | 'support-ai-assistant'
  | 'support-translation'
  | 'chat-general'
  | 'customer-portal'
  | 'support-sla'
  | 'support-conversation-fields'
  | 'support-webhooks'
  | 'support-channels'
  | 'inboxes-routing';

export type SettingsRouteSection = SettingsSection | 'ai-connections' | 'profile' | 'security' | 'notifications' | 'account' | 'git-connections';

export type SettingsSectionMeta<T extends SettingsRouteSection = SettingsRouteSection> = {
  id: T;
  label: string;
  description: string;
  icon: IconComponent;
  group: string;
  requiresManageSettings?: boolean;
  requiredPermission?: Permission;
  sidebar?: boolean;
  keywords?: string[];
  scope?: 'organization';
  options?: { id: string; label: string; keywords?: string[] }[];
};

export const SETTINGS_TOP_LEVEL_GROUPS = new Set(['Billing']);
const SETTINGS_GROUP_LABELS = ['Billing', 'Personal', 'Organization', 'Workspace', 'Server', 'AI & knowledge', 'Integrations & data', 'Projects', 'Support', 'CRM'];
const SETTINGS_GROUP_ICONS: Record<string, IconComponent> = {
  Personal: Profile,
  Organization: Members,
  Workspace: General,
  Server,
  'AI & knowledge': WorkspaceAI,
  'Integrations & data': ExternalMCP,
  Projects: Pipelines,
  Support: ChatWidget,
  CRM: Autonomy,
};
export const SETTINGS_HOME_LABEL = 'Settings home';
export const SettingsHomeIcon = General;
export const SETTINGS_SIDEBAR_GROUP_LABELS: Record<string, string> = {
  'Integrations & data': 'Integration',
};

/** Settings → System status: the server-level capability checks and application email, for server admins. */
const SYSTEM_STATUS_SECTION:SettingsSectionMeta<'system-status'> = {
  id: 'system-status',
  keywords: ['server', 'health', 'doctor', 'object storage', 'background workers', 'smtp', 'email', 'github app', 'ai provider'],
  label: 'System status',
  description: 'Check the services this server provides to every workspace.',
  icon: SystemStatus,
  group: 'Server',
  requiredPermission: 'server.admin',
};

/** Settings → Server: who can sign up and who administers this server, for server admins. */
const SERVER_SECTION: SettingsSectionMeta<'server'> = {
  id: 'server',
  keywords: ['signup', 'sign up', 'registration', 'invite only', 'email domains', 'server admins', 'administrators'],
  label: 'Signup & admins',
  description: 'Choose who can create an account on this server and who administers it.',
  icon: Server,
  group: 'Server',
  requiredPermission: 'server.admin',
};

const allSettingsSections: SettingsSectionMeta[] = [
  {
    id: 'profile',
    keywords: ["name", "avatar", "photo", "timezone"],
    label: 'Profile',
    description: "Your name, avatar, and personal details.",
    icon: Profile,
    group: 'Personal',
  },
  {
    id: 'notifications',
    keywords: ["alerts", "email notifications", "desktop", "push"],
    label: 'Notifications',
    description: "Choose when and how Helpin notifies you.",
    icon: Notifications,
    group: 'Personal',
  },
  {
    id: 'security',
    keywords: ["password", "login", "authentication", "2fa"],
    label: 'Security',
    description: "Password and account security.",
    icon: Security,
    group: 'Personal',
  },
  {
    id: 'account',
    scope: 'organization',
    keywords: ["organization name"],
    label: 'Organization details',
    description: "Organization details and preferences.",
    icon: Account,
    group: 'Organization',
  },
  {
    id: 'git-connections',
    scope: 'organization',
    label: 'Git connections',
    description: 'Manage organization-level GitHub and GitLab provider connections.',
    icon: Delivery,
    group: 'Organization',
  },
  {
    id: 'general',
    keywords: ["workspace name", "logo", "timezone"],
    label: 'General',
    description: "Workspace name and preferences.",
    icon: General,
    group: 'Workspace',
  },
  {
    id: 'members',
    keywords: ["invite teammate", "invite user", "remove member", "roles"],
    label: 'Members',
    description: "Invite people and manage workspace membership.",
    icon: Members,
    group: 'Workspace',
  },
  {
    id: 'teams',
    keywords: ["team membership", "team settings"],
    label: 'Teams',
    description: "Organize people into teams.",
    icon: Teams,
    group: 'Workspace',
  },
  {
    id: 'access',
    label: 'Module access',
    description: 'Grant CRM and Support access by team or by direct workspace member exception.',
    icon: Access,
    group: 'Workspace',
    requiredPermission: 'module_access.manage',
  },
  {
    id: 'email-delivery',
    label: 'Email delivery',
    description: 'Review blocked addresses and delivery issues.',
    keywords: ['email', 'blocks', 'bounces', 'opt-outs', 'unsubscribed'],
    icon: EmailAccounts,
    group: 'Workspace',
  },
  // Server services on a Community install; platform-managed on other editions.
  ...(systemStatusEnabled ? [SYSTEM_STATUS_SECTION, SERVER_SECTION] : []),
  ...billingSettingsSections(Billing).map(section => ({ ...section, group: 'Billing', keywords: ['invoices', 'payment', 'subscription', 'plan', 'usage', 'credits'] })),
  {
    id: 'ai-connections',
    sidebar: false,
    label: 'AI models',
    description: 'Connect models for Ask Agent and agents, with personal or workspace-wide access.',
    icon: AIConnections,
    group: 'AI & knowledge',
    requiredPermission: 'workspace.read',
  },
  {
    id: 'ai',
    label: 'AI models',
    description: 'Connect models for Ask Agent and agents, with personal or workspace-wide access.',
    keywords: ['personal AI', 'workspace AI', 'API keys', 'ChatGPT', 'models', 'profiles'],
    icon: WorkspaceAI,
    group: 'AI & knowledge',
    requiredPermission: 'workspace.read',
  },
  {
    id: 'knowledge',
    label: 'Knowledge sources',
    description: 'Manage help center docs and website content sources used across AI experiences.',
    icon: Knowledge,
    group: 'AI & knowledge',
  },
  {
    id: 'repositories',
    label: 'Repositories',
    description: 'Choose which synced Git repositories are available to this workspace.',
    icon: Repositories,
    group: 'Integrations & data',
  },
  {
    id: 'external-tools',
    label: 'External tools',
    description: 'Connect workspace apps and MCP servers.',
    keywords: ['Slack', 'Telegram', 'MCP servers', 'agent tools'],
    icon: ExternalMCP,
    group: 'Integrations & data',
  },
  {
    id: 'external-agents',
    keywords: ['a2a', 'agent2agent', 'agent card', 'remote agent', 'hermes'],
    label: 'External agents',
    description: 'Connect agents that run outside Helpin and assign them tasks over A2A.',
    icon: ExternalAgents,
    group: 'Integrations & data',
    requiredPermission: 'settings.read',
  },
  {
    id: 'mcp',
    label: 'API & MCP access',
    description: 'Connect MCP clients and API service accounts to Helpin and control their workspace access.',
    icon: MCP,
    group: 'Integrations & data',
    requiredPermission: 'workspace.read',
  },
  {
    id: 'import',
    keywords: ["csv", "export", "migrate", "intercom", "helpscout", "shortcut"],
    label: 'Import & export',
    description: 'Import projects, help centers and support conversations from other tools.',
    icon: ImportExport,
    group: 'Integrations & data',
  },
  {
    id: 'labels',
    label: 'Labels',
    description: 'Categorize and filter tasks with color-coded labels.',
    icon: Labels,
    group: 'Projects',
  },
  {
    id: 'task-templates',
    label: 'Task templates',
    description: 'Define reusable templates for quick task creation.',
    icon: TaskTemplates,
    group: 'Projects',
  },
  {
    id: 'recurring-tasks',
    label: 'Recurring tasks',
    description: 'Manage recurring work templates, schedules, failures, and generated tasks.',
    icon: RecurringTasks,
    group: 'Projects',
  },
  {
    id: 'automations',
    keywords: ["rules", "triggers"],
    label: 'Automations',
    description: "Configure rules for recurring actions.",
    icon: Automations,
    group: 'Projects',
  },
  {
    id: 'delivery',
    label: 'Delivery',
    description: 'Configure project delivery repositories, branches, and team defaults.',
    icon: Delivery,
    group: 'Projects',
  },
  {
    id: 'workflows',
    label: 'Workflows',
    description: 'Manage workflows, pipeline rules, and workspace-level Git provider event rules.',
    icon: Workflows,
    group: 'Projects',
    sidebar: false,
  },
  {
    id: 'inboxes-routing',
    label: 'Inboxes & routing',
    description: 'Manage team inboxes, email forwarding, and AI conversation routing.',
    icon: InboxesRouting,
    group: 'Support',
  },
  {
    id: 'chat-general',
    label: 'Chat widget',
    description: 'Widget installation, availability, identity capture, and appearance.',
    icon: ChatWidget,
    group: 'Support',
  },
  {
    id: 'customer-portal',
    label: 'Customer portal',
    description: 'Control customer access and request intake through the portal.',
    keywords: ['portal', 'requests', 'customer access', 'anonymous intake'],
    icon: CustomerPortal,
    group: 'Support',
  },
  {
    id: 'support-sla',
    label: 'SLA policies',
    description: 'Set first response, next response and resolution targets for conversations.',
    keywords: ['sla', 'service level', 'response time', 'targets', 'breach', 'priority'],
    icon: SLAPolicies,
    group: 'Support',
  },
  {
    id: 'support-conversation-fields',
    label: 'Request types & fields',
    description: 'Choose what customers ask for on the portal and the fields conversations carry.',
    keywords: ['custom fields', 'fields', 'attributes', 'ticket fields', 'form fields', 'request types', 'ticket forms', 'forms'],
    icon: Fields,
    group: 'Support',
  },
  {
    id: 'support-channels',
    label: 'Channels',
    description: 'Manage where conversations reach your team.',
    keywords: ['slack', 'telegram', 'bot', 'messaging', 'channels', 'omnichannel', 'social'],
    icon: Channels,
    group: 'Support',
    requiredPermission: 'support.admin',
  },
  {
    id: 'support-webhooks',
    label: 'Webhooks',
    description: 'Send signed support events to your own systems as they happen.',
    keywords: ['webhook', 'integration', 'events', 'callback', 'zapier', 'api'],
    icon: Webhooks,
    group: 'Support',
    requiredPermission: 'support.admin',
  },
  {
    id: 'support-ai-assistant',
    label: 'AI assistant',
    description: 'Configure how support AI replies, drafts internal notes, and hands conversations to humans.',
    icon: Automations,
    group: 'Support',
  },
  {
    id: 'support-translation',
    label: 'Live Translate',
    description: 'Choose the reading language and Live Translate default for new support conversations.',
    keywords: ['auto translate', 'live translation', 'languages'],
    icon: ExternalMCP,
    group: 'Support',
    requiredPermission: 'support.admin',
  },
  {
    id: 'helpcenter',
    options: [{"id": "helpcenter-domain", "label": "Domain & SEO", "keywords": ["custom domain", "website address", "url", "seo"]}],
    keywords: ["custom domain", "branding", "seo", "languages"],
    label: 'Help center',
    description: 'Configure your public help center branding, domain, and SEO.',
    icon: HelpCenter,
    group: 'Support',
  },
  {
    id: 'redirects',
    label: 'Redirects',
    description: 'Manage URL redirects for the public help center.',
    icon: Redirects,
    group: 'Support',
  },
  {
    id: 'crm-email',
    options: [{"id": "email-signature", "label": "Email signature", "keywords": ["signature", "footer"]}, {"id": "email-sending-limits", "label": "Sending limits", "keywords": ["daily limit", "sending limit", "quota", "capacity", "pacing"]}, {"id": "email-sync", "label": "Sync preferences", "keywords": ["email history", "address filters", "blocklist", "allowlist"]}, {"id": "email-calendar", "label": "Calendar events", "keywords": ["private meetings", "solo meetings", "calendar sync"]}, {"id": "email-contacts", "label": "Contact creation", "keywords": ["automatic contacts", "blocked prefixes", "noreply"]}],
    keywords: ["gmail", "email sync", "mailbox", "outlook"],
    label: 'Email & calendar',
    description: 'Connected accounts, sending limits, and sync preferences.',
    icon: EmailAccounts,
    group: 'CRM',
  },
  {
    id: 'crm-pipelines',
    keywords: ["deal stages", "sales pipeline"],
    label: 'Deal pipelines',
    description: 'Configure deal pipelines and stages.',
    icon: Pipelines,
    group: 'CRM',
  },
  {
    id: 'crm-fields',
    keywords: ['custom fields', 'custom properties', 'attributes', 'contact fields', 'company fields'],
    label: 'Fields',
    description: 'Give contact and company keys a label and type.',
    icon: Fields,
    group: 'CRM',
  },
  {
    id: 'crm-meetings',
    label: 'Meeting notes',
    description: 'Choose how Helpin joins calls, takes notes, and saves recordings.',
    icon: Meetings,
    group: 'CRM',
  },
  {
    id: 'crm-autonomy',
    label: 'Deal automation',
    description: 'Configure self-driving deal automation thresholds.',
    icon: Autonomy,
    group: 'CRM',
  },
];

export const SETTINGS_ROUTE_SECTIONS = allSettingsSections;

export const SETTINGS_SECTIONS = SETTINGS_ROUTE_SECTIONS.filter(
  (section): section is SettingsSectionMeta<SettingsSection> =>
    section.id !== 'profile'
    && section.id !== 'security'
    && section.id !== 'notifications'
    && section.id !== 'account'
    && section.id !== 'git-connections',
);

export const isSettingsSection = (value: string): value is SettingsSection =>
  SETTINGS_SECTIONS.some((section) => section.id === value);

export const SETTINGS_SECTION_LABELS: Record<SettingsRouteSection, string> = SETTINGS_ROUTE_SECTIONS.reduce(
  (labels, section) => {
    labels[section.id] = section.label;
    return labels;
  },
  {} as Record<SettingsRouteSection, string>,
);

export function buildSettingsRoutePath(workspaceSlug: string, section: SettingsRouteSection): string {
  return `/w/${workspaceSlug}/settings/${section}`;
}

export function externalToolsAccess(canManageSettings: boolean, permissions?: ReadonlySet<string>, modules?: readonly WorkspaceModule[]) {
  const hasSupport = !modules || modules.includes('support');
  const slack = canManageSettings && (hasSupport || modules.includes('pm'));
  const telegram = !!permissions?.has('support.admin') && hasSupport;
  return {
    slack,
    telegram,
    apps: slack || telegram,
    mcp: !!permissions?.has('settings.read') && (!modules || modules.includes('agents')),
  };
}

export function buildExternalMCPSettingsPath(slug: string): string {
  return buildSettingsRoutePath(slug, 'external-tools') + '?tab=mcp';
}

export type SettingsSidebarGroup = {
  label: string;
  icon?: IconComponent;
  sections: SettingsSectionMeta[];
};

export function getSettingsSidebarGroups(canManageSettings: boolean, permissionSet?: Set<string>, modules?: readonly WorkspaceModule[]): SettingsSidebarGroup[] {
  const groups: SettingsSidebarGroup[] = [];

  for (const section of SETTINGS_ROUTE_SECTIONS) {
    const module = workspaceSurface(buildSettingsRoutePath('workspace', section.id));
    if (section.id === 'support-channels' && modules && !modules.includes('support')) continue;
    if (section.id === 'email-delivery') {
      const { support, crm } = emailDeliveryAccess(permissionSet, modules);
      if (!support && !crm) continue;
    }
    if (section.id === 'external-tools') {
      const access = externalToolsAccess(canManageSettings, permissionSet, modules);
      if (!access.apps && !access.mcp) continue;
    }
    if (modules && module && !modules.includes(module)) {
      continue;
    }
    if (section.requiresManageSettings && !canManageSettings) {
      continue;
    }
    if (section.requiredPermission && !permissionSet?.has(section.requiredPermission) && !(section.id === 'support-channels' && canManageSettings)) {
      continue;
    }
    if (section.sidebar === false) {
      continue;
    }

    const existingGroup = groups.find((group) => group.label === section.group);
    if (existingGroup) {
      existingGroup.sections.push(section);
      continue;
    }

    groups.push({ label: section.group, icon: SETTINGS_GROUP_ICONS[section.group], sections: [section] });
  }

  return groups.sort((a, b) => SETTINGS_GROUP_LABELS.indexOf(a.label) - SETTINGS_GROUP_LABELS.indexOf(b.label));
}
