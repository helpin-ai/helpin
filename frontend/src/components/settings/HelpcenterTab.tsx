import { useEffect, useRef, useState, useCallback, useMemo, type FormEvent } from 'react';
import { Link } from '@tanstack/react-router';
import {
  DndContext,
  closestCenter,
  KeyboardSensor,
  PointerSensor,
  useSensor,
  useSensors,
  type DragEndEvent,
} from '@dnd-kit/core';
import {
  SortableContext,
  sortableKeyboardCoordinates,
  verticalListSortingStrategy,
  arrayMove,
  useSortable,
} from '@dnd-kit/sortable';
import { CSS } from '@dnd-kit/utilities';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Skeleton } from '@/components/ui/skeleton';
import { Checkbox } from '@/components/ui/checkbox';
import { Separator } from '@/components/ui/separator';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { toast } from 'sonner';
import { useDocsHelpcenterLocales, useUpdateDocsHelpcenterLocales } from '@/hooks/queries';
import { HelpcenterLocalesCard } from '@/components/settings/helpcenter/HelpcenterLocalesCard';
import { HelpcenterCustomDomainStatus, type HelpcenterDomainVerification } from '@/components/settings/helpcenter/HelpcenterCustomDomainStatus';
import { HelpcenterTranslationsTable } from '@/components/settings/helpcenter/HelpcenterTranslationsTable';
import { StickyFormFooter } from '@/components/settings/StickyFormFooter';
import { useHelpAssistantSetting } from './useHelpAssistantSetting';
import { SettingsSection } from './SettingsSection';
import { SettingsRow, SettingsSubheading, SettingsSwitch } from './SettingsFields';
import { BrandingSummary, SettingsImage, ThemeSetting } from './SettingsBranding';
import { BrandColorPicker } from '@/components/pm/ColorPicker';
import { getHelpcenterLocaleLabel } from '@/lib/docsTypes';
import { QuietSelect, QuietUnderlineInput, QuietUnderlineTextarea } from '@/components/design-system/quiet';
import { SortableFooterLinkRow, SortableHeaderLinkRow, SortableSocialLinkRow } from '@/components/settings/helpcenter/HelpcenterSortableRows';
import {
  PlusSignIcon, ArrowDown01Icon, Cancel01Icon,
  GlobeIcon, PaintBoardIcon, LayoutGridIcon, Link01Icon, Image01Icon,
  LanguageCircleIcon, DragDropVerticalIcon, Copy01Icon, Tick01Icon,
  Folder01Icon, Message01Icon, Search01Icon, ArrowRight01Icon,
} from '@/lib/icons';
import { cn } from '@/lib/utils';
import { IconPicker, StoredIcon } from '@/components/ui/icon-picker';
import { buildCollectionTreeOptions } from '@/components/docs/docsCollectionTree';
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover';
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command';

import type {
  HelpcenterHeaderLink,
  HelpcenterFooterLink,
  HelpcenterSocialLink,
  HelpcenterPublicUrlMode,
  HelpcenterThemeMode,
  HomepageFeaturedCard,
  DocsHelpcenterLocalesConfig,
  DocsSpace,
  DocsCollection,
} from '@/lib/docsTypes';

type HeaderLinkWithId = HelpcenterHeaderLink & { _id: string };

let _linkIdCounter = 0;
function nextLinkId() { return `link-${++_linkIdCounter}-${Date.now()}`; }
function withIds(links: HelpcenterHeaderLink[]): HeaderLinkWithId[] {
  return links.map(l => ({ ...l, _id: nextLinkId() }));
}

function findCollectionByCardLinkValue(
  collections: DocsCollection[],
  linkValue: string,
): DocsCollection | undefined {
  return collections.find((collection) =>
    collection.id === linkValue || collection.slug === linkValue,
  );
}

function findFeaturedCardForCollection(
  cards: HomepageFeaturedCard[],
  collection: DocsCollection,
  spaceSlug: string,
): HomepageFeaturedCard | undefined {
  return cards.find((card) =>
    card.link_type === 'collection' &&
    card.space_slug === spaceSlug &&
    (card.link_value === collection.id || card.link_value === collection.slug),
  );
}

function syncFeaturedCardsForCollections(
  cards: HomepageFeaturedCard[],
  collections: DocsCollection[],
  spaceSlug: string,
): HomepageFeaturedCard[] {
  return cards.map((card) => {
    if (card.link_type !== 'collection' || card.space_slug !== spaceSlug) {
      return card;
    }
    const collection = findCollectionByCardLinkValue(collections, card.link_value);
    if (!collection) {
      return card;
    }
    return {
      ...card,
      title: collection.name,
      icon: collection.icon ?? '',
      link_value: collection.slug,
      space_slug: spaceSlug,
    };
  });
}

function orderCollectionsForFeaturedCards(
  collections: DocsCollection[],
  cards: HomepageFeaturedCard[],
  spaceSlug: string,
): DocsCollection[] {
  const orderedSelectedCollections = cards
    .filter((card) => card.link_type === 'collection' && card.space_slug === spaceSlug)
    .map((card) => findCollectionByCardLinkValue(collections, card.link_value))
    .filter((collection): collection is DocsCollection => !!collection);
  const selectedIds = new Set(orderedSelectedCollections.map((collection) => collection.id));
  const remainingCollections = collections.filter((collection) => !selectedIds.has(collection.id));
  return [...orderedSelectedCollections, ...remainingCollections];
}

function reorderFeaturedCardsForSpace(
  cards: HomepageFeaturedCard[],
  collections: DocsCollection[],
  spaceSlug: string,
  reorderedCollectionIds: string[],
): HomepageFeaturedCard[] {
  const selectedCards = cards.filter(
    (card) => card.link_type === 'collection' && card.space_slug === spaceSlug,
  );
  const selectedByCollectionId = new Map(
    selectedCards.map((card) => {
      const collection = findCollectionByCardLinkValue(collections, card.link_value);
      return [collection?.id ?? card.link_value, card] as const;
    }),
  );
  const reorderedSelectedCards = reorderedCollectionIds
    .map((id) => selectedByCollectionId.get(id))
    .filter((card): card is HomepageFeaturedCard => !!card);

  if (reorderedSelectedCards.length !== selectedCards.length) {
    return cards;
  }

  let selectedIndex = 0;
  return cards.map((card) => {
    if (card.link_type !== 'collection' || card.space_slug !== spaceSlug) {
      return card;
    }
    const nextCard = reorderedSelectedCards[selectedIndex];
    selectedIndex += 1;
    return nextCard;
  });
}

function SortableFeaturedCollectionRow({
  id,
  collection,
  card,
  pathLabel,
  onToggle,
  onDescriptionChange,
  onIconChange,
}: {
  id: string;
  collection: DocsCollection;
  card: HomepageFeaturedCard;
  /**
   * Optional breadcrumb-style ancestor path, e.g. "Parent / Middle".
   * When present, rendered as a small muted line above the collection
   * name so users can disambiguate nested collections that share a
   * leaf name across different parents.
   */
  pathLabel?: string;
  onToggle: () => void;
  onDescriptionChange: (value: string) => void;
  onIconChange: (value: string) => void;
}) {
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({ id });
  const style = {
    transform: CSS.Transform.toString(transform),
    transition,
    opacity: isDragging ? 0.5 : 1,
  };

  return (
    <div
      ref={setNodeRef}
      style={style}
      className="group/row flex items-center gap-3 rounded-lg border border-primary/20 bg-primary/[0.03] p-3"
    >
      <button
        type="button"
        {...attributes}
        {...listeners}
        className="shrink-0 cursor-grab touch-none text-muted-foreground/50 hover:text-muted-foreground active:cursor-grabbing"
        aria-label={`Reorder ${collection.name}`}
      >
        <DragDropVerticalIcon className="h-4 w-4" />
      </button>
      <div className="flex-1 grid gap-2 grid-cols-[40px_140px_1fr] items-center">
        <IconPicker
          value={card.icon}
          onChange={onIconChange}
        />
        <div className="min-w-0">
          {pathLabel && (
            <div className="text-[10px] text-muted-foreground/70 truncate">{pathLabel}</div>
          )}
          <span className="text-sm font-medium truncate block">{collection.name}</span>
        </div>
        <Input
          value={card.description}
          onChange={(event) => onDescriptionChange(event.target.value)}
          placeholder="Description shown on the homepage card"
          className="h-8 text-sm"
        />
      </div>
      <button
        type="button"
        onClick={onToggle}
        className="shrink-0 rounded-md p-1 text-muted-foreground/50 opacity-0 transition-all group-hover/row:opacity-100 hover:bg-muted hover:text-muted-foreground"
        aria-label={`Remove ${collection.name}`}
      >
        <Cancel01Icon className="h-3.5 w-3.5" />
      </button>
    </div>
  );
}

function CollectionTreeMultiSelect({
  collections,
  spaceId,
  selectedIds,
  onToggle,
}: {
  collections: DocsCollection[];
  spaceId: string;
  selectedIds: string[];
  onToggle: (collectionId: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const options = buildCollectionTreeOptions(spaceId, collections);
  const selectedSet = new Set(selectedIds);
  const count = selectedIds.length;
  const label =
    count === 0
      ? 'Select collections'
      : count === 1
        ? '1 collection selected'
        : `${count} collections selected`;

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button
          type="button"
          className="flex w-48 items-center justify-between gap-2 rounded-md border border-input bg-background px-3 py-2 text-left text-sm shadow-sm transition-colors hover:bg-accent/40"
        >
          <span className="min-w-0 truncate text-muted-foreground">{label}</span>
          <ArrowDown01Icon className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
        </button>
      </PopoverTrigger>
      <PopoverContent className="w-[280px] p-0" align="start">
        <Command>
          <CommandInput placeholder="Search collections…" className="h-9" />
          <CommandList>
            <CommandEmpty>No collections.</CommandEmpty>
            <CommandGroup>
              {options.map((option) => (
                <CommandItem
                  key={option.id}
                  value={option.path}
                  onSelect={() => onToggle(option.id)}
                  className="flex items-center gap-2 text-sm"
                >
                  <Checkbox
                    checked={selectedSet.has(option.id)}
                    className="pointer-events-none"
                  />
                  <span
                    className="flex min-w-0 flex-1 items-center gap-1.5"
                    style={{ paddingLeft: `${option.depth * 12}px` }}
                  >
                    <Folder01Icon className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
                    <span className="truncate">{option.name}</span>
                  </span>
                </CommandItem>
              ))}
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}

interface ConfigState {
  subdomain: string;
  custom_domain: string;
  public_url_mode: HelpcenterPublicUrlMode;
  reverse_proxy_host: string;
  reverse_proxy_base_path: string;
  brand_name: string;
  brand_logo_url: string;
  brand_logo_dark_url: string;
  brand_color: string;
  favicon_url: string;
  theme_mode: HelpcenterThemeMode;
  header_links: HeaderLinkWithId[];
  footer_show_copyright: boolean;
  footer_copyright_text: string;
  footer_links: HelpcenterFooterLink[];
  footer_social_links: HelpcenterSocialLink[];
  homepage_hero_title: string;
  homepage_hero_subtitle: string;
  homepage_featured_cards: HomepageFeaturedCard[];
  search_placeholder: string;
  protected_terms: string[];
  is_published: boolean;
  chat_widget_enabled: boolean;
  ai_answers_enabled: boolean;
  demo_mode: boolean;
  search_indexing_enabled: boolean;
  official_docs_url: string;
  seo_title: string;
  seo_description: string;
  og_title: string;
  og_description: string;
  og_image_url: string;
  og_image_alt: string;
  support_email: string;
}

const DEFAULT_REVERSE_PROXY_BASE_PATH = '/docs';

const DEFAULT_CONFIG: ConfigState = {
  subdomain: '',
  custom_domain: '',
  public_url_mode: 'hosted_subdomain',
  reverse_proxy_host: '',
  reverse_proxy_base_path: DEFAULT_REVERSE_PROXY_BASE_PATH,
  brand_name: '',
  brand_logo_url: '',
  brand_logo_dark_url: '',
  brand_color: '#3b82f6',
  favicon_url: '',
  theme_mode: 'system',
  header_links: [],
  footer_show_copyright: true,
  footer_copyright_text: '',
  footer_links: [],
  footer_social_links: [],
  homepage_hero_title: '',
  homepage_hero_subtitle: '',
  homepage_featured_cards: [],
  search_placeholder: '',
  protected_terms: [],
  is_published: false,
  chat_widget_enabled: true,
  ai_answers_enabled: true,
  demo_mode: false,
  search_indexing_enabled: true,
  official_docs_url: '',
  seo_title: '',
  seo_description: '',
  og_title: '',
  og_description: '',
  og_image_url: '',
  og_image_alt: '',
  support_email: '',
};

const DEFAULT_LOCALES_CONFIG: DocsHelpcenterLocalesConfig = {
  default_locale: 'en',
  enabled_locales: ['en'],
  show_language_switcher: true,
  fallback_to_default_locale: true,
};

function normalizeReverseProxyBasePath(value: string): string {
  const trimmed = value.trim();
  if (!trimmed || trimmed === '/') return DEFAULT_REVERSE_PROXY_BASE_PATH;

  const withSlash = trimmed.startsWith('/') ? trimmed : `/${trimmed}`;
  const withoutTrailingSlash = withSlash.replace(/\/+$/, '');
  if (
    !withoutTrailingSlash ||
    withoutTrailingSlash === '/' ||
    withoutTrailingSlash.includes('//') ||
    withoutTrailingSlash.includes('\\')
  ) {
    return DEFAULT_REVERSE_PROXY_BASE_PATH;
  }

  const segments = withoutTrailingSlash.split('/').filter(Boolean);
  if (segments.some((segment) => segment === '.' || segment === '..')) {
    return DEFAULT_REVERSE_PROXY_BASE_PATH;
  }

  return withoutTrailingSlash;
}

function normalizeDomainForDisplay(value: string): string {
  return value
    .trim()
    .replace(/^https?:\/\//i, '')
    .replace(/\/.*$/, '')
    .toLowerCase();
}

function buildReverseProxyOrigin(subdomain: string, brandName: string, workspaceName: string): string {
  const fallback = slugifyBrand(brandName || workspaceName) || 'yourcompany';
  return `https://${subdomain || fallback}.helpin.center`;
}

function buildCloudflareWorkerSnippet(originUrl: string, tenant: string, publicHost: string, basePath: string): string {
  const originHost = normalizeDomainForDisplay(originUrl);
  const safeTenant = tenant || 'yourcompany';
  const safePublicHost = publicHost || 'yourdomain.com';

  return `export default {
  async fetch(request) {
    const url = new URL(request.url)

    const HELPIN_BASE_PATH = '${basePath}'

    if (url.pathname === HELPIN_BASE_PATH) {
      url.pathname = '/'
    } else if (url.pathname.startsWith(\`\${HELPIN_BASE_PATH}/\`)) {
      url.pathname = url.pathname.slice(HELPIN_BASE_PATH.length)
    } else {
      return fetch(request)
    }

    url.hostname = '${originHost}'

    const headers = new Headers(request.headers)
    headers.set('X-Helpin-HC-Tenant', '${safeTenant}')
    headers.set('X-Helpin-HC-Basepath', HELPIN_BASE_PATH)
    headers.set('X-Forwarded-Host', '${safePublicHost}')
    headers.set('X-Forwarded-Proto', 'https')

    const init = {
      method: request.method,
      headers,
      redirect: 'manual',
    }

    if (request.method !== 'GET' && request.method !== 'HEAD') {
      init.body = request.body
    }

    return fetch(url.toString(), init)
  },
}`;
}

function buildVercelRewriteSnippet(originUrl: string, tenant: string, basePath: string): string {
  const safeTenant = tenant || 'yourcompany';

  return `const DOCS_ORIGIN =
  process.env.DOCS_WEBSITE_URL || '${originUrl}'
const DOCS_TENANT = process.env.DOCS_HELPIN_TENANT || '${safeTenant}'
const DOCS_BASE_PATH =
  process.env.DOCS_HELPIN_BASE_PATH || '${basePath}'

export default {
  async rewrites() {
    const proxyContext =
      \`helpin_tenant=\${DOCS_TENANT}&helpin_basepath=\${encodeURIComponent(DOCS_BASE_PATH)}\`

    return [
      { source: DOCS_BASE_PATH, destination: \`\${DOCS_ORIGIN}/?\${proxyContext}\` },
      { source: \`\${DOCS_BASE_PATH}/:path*\`, destination: \`\${DOCS_ORIGIN}/:path*?\${proxyContext}\` },
    ]
  },
}`;
}

function buildAwsProxySnippet(originUrl: string, tenant: string, publicHost: string, basePath: string): string {
  const originHost = normalizeDomainForDisplay(originUrl);
  const safeTenant = tenant || 'yourcompany';
  const safePublicHost = publicHost || 'yourdomain.com';

  return `Origin domain: ${originHost}
Path behavior: ${basePath}/*
Forward headers:
  X-Helpin-HC-Tenant: ${safeTenant}
  X-Helpin-HC-Basepath: ${basePath}
  X-Forwarded-Host: ${safePublicHost}
  X-Forwarded-Proto: https`;
}

function CodeSnippet({
  code,
  onCopy,
}: {
  code: string;
  onCopy: (value: string, label: string) => void;
}) {
  return (
    <div className="relative overflow-hidden rounded-lg border border-border/70 bg-zinc-950 text-zinc-100">
      <button
        type="button"
        onClick={() => onCopy(code, 'Snippet')}
        className="absolute right-3 top-3 inline-flex h-8 w-8 items-center justify-center rounded-md border border-white/10 bg-white/5 text-zinc-300 transition-colors hover:bg-white/10 hover:text-white"
        aria-label="Copy reverse proxy snippet"
      >
        <Copy01Icon className="h-4 w-4" />
      </button>
      <pre className="max-h-[360px] overflow-auto p-4 pr-14 text-[12px] leading-6">
        <code>{code}</code>
      </pre>
    </div>
  );
}

function ReverseProxyGuideCard({
  title,
  description,
  badge,
  code,
  onCopy,
}: {
  title: string;
  description: string;
  badge: string;
  code: string;
  onCopy: (value: string, label: string) => void;
}) {
  return (
    <div className="flex flex-wrap items-center gap-3 border-t border-quiet-divider-strong py-3">
      <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-md border bg-background text-xs font-semibold text-foreground">
        {badge}
      </div>
      <div className="min-w-0 flex-1 basis-36">
        <p className="text-sm font-medium">{title}</p>
        <p className="mt-0.5 text-xs leading-relaxed text-muted-foreground">{description}</p>
      </div>
      <Button type="button" variant="outline" size="sm" onClick={() => onCopy(code, `${title} guide`)}>
        <Copy01Icon className="mr-1.5 h-3.5 w-3.5" />
        Copy guide
      </Button>
    </div>
  );
}

// Derive a URL-safe slug from a brand name.
function slugifyBrand(name: string): string {
  return name
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '');
}

// Generate smart defaults from a brand name (only fills empty fields).
function deriveDefaults(brandName: string, current: ConfigState): Partial<ConfigState> {
  const name = brandName.trim();
  if (!name) return {};
  const year = new Date().getFullYear();
  const defaults: Partial<ConfigState> = {};
  if (!current.subdomain) defaults.subdomain = slugifyBrand(name);
  if (!current.seo_title) defaults.seo_title = `${name} Help Center`;
  if (!current.seo_description) defaults.seo_description = `Find answers, guides, and documentation for ${name}.`;
  if (!current.homepage_hero_title) defaults.homepage_hero_title = 'How can we help?';
  if (!current.homepage_hero_subtitle) defaults.homepage_hero_subtitle = 'Search our knowledge base or browse topics below';
  if (!current.search_placeholder) defaults.search_placeholder = 'Search for articles...';
  if (!current.footer_copyright_text) defaults.footer_copyright_text = `\u00A9 ${year} ${name}. All rights reserved.`;
  return defaults;
}

export function HelpcenterTab({
  workspaceId,
  workspaceName,
  workspaceSlug,
}: {
  workspaceId: string;
  workspaceName: string;
  workspaceSlug: string;
}) {
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [config, setConfig] = useState<ConfigState>(DEFAULT_CONFIG);
  // The saved custom domain's verification, as the server last reported it.
  const [domainVerification, setDomainVerification] = useState<HelpcenterDomainVerification | null>(null);
  const [reverseProxyBasePathInput, setReverseProxyBasePathInput] = useState(DEFAULT_REVERSE_PROXY_BASE_PATH);
  const [savedConfig, setSavedConfig] = useState<ConfigState | null>(null);
  const [spaces, setSpaces] = useState<DocsSpace[]>([]);
  const assistant = useHelpAssistantSetting(workspaceId);
  const savedSnapshot = useMemo(() => JSON.stringify(savedConfig), [savedConfig]);
  const [homepageSpaceSlug, setHomepageSpaceSlug] = useState('');
  const [spaceCollections, setSpaceCollections] = useState<DocsCollection[]>([]);
  const { data: localesConfig } = useDocsHelpcenterLocales(workspaceId);
  const updateLocales = useUpdateDocsHelpcenterLocales(workspaceId);
  const normalizedLocalesConfig: DocsHelpcenterLocalesConfig = localesConfig
    ? {
        ...localesConfig,
        default_locale: localesConfig.default_locale || DEFAULT_LOCALES_CONFIG.default_locale,
        enabled_locales:
          Array.isArray(localesConfig.enabled_locales) && localesConfig.enabled_locales.length > 0
            ? localesConfig.enabled_locales
            : [localesConfig.default_locale || DEFAULT_LOCALES_CONFIG.default_locale],
        show_language_switcher: localesConfig.show_language_switcher !== false,
        fallback_to_default_locale: localesConfig.fallback_to_default_locale !== false,
      }
    : DEFAULT_LOCALES_CONFIG;

  useEffect(() => {
    const load = async () => {
      setLoading(true);
      const { docsService } = await import('@/lib/services/docsService');
      const res = await docsService.getHelpcenterConfig(workspaceId);
      let initial: ConfigState;
      if (res.data) {
        const d = res.data;
        setDomainVerification(d);
        const loaded: ConfigState = {
          subdomain: d.subdomain ?? '',
          custom_domain: d.custom_domain ?? '',
          public_url_mode: d.public_url_mode ?? (d.custom_domain ? 'custom_domain' : 'hosted_subdomain'),
          reverse_proxy_host: d.reverse_proxy_host ?? d.custom_domain ?? '',
          reverse_proxy_base_path: d.reverse_proxy_base_path ?? DEFAULT_REVERSE_PROXY_BASE_PATH,
          brand_name: d.brand_name ?? '',
          brand_logo_url: d.brand_logo_url ?? '',
          brand_logo_dark_url: d.brand_logo_dark_url ?? '',
          brand_color: d.brand_color ?? '#3b82f6',
          favicon_url: d.favicon_url ?? '',
          theme_mode: d.theme_mode ?? 'system',
          header_links: withIds(d.header_links ?? []),
          footer_show_copyright: d.footer_config?.show_copyright !== false,
          footer_copyright_text: d.footer_config?.copyright_text ?? '',
          footer_links: d.footer_config?.links ?? [],
          footer_social_links: d.footer_config?.social_links ?? [],
          homepage_hero_title: d.homepage_config?.hero_title ?? '',
          homepage_hero_subtitle: d.homepage_config?.hero_subtitle ?? '',
          homepage_featured_cards: d.homepage_config?.featured_cards ?? [],
          search_placeholder: d.search_placeholder ?? '',
          protected_terms: d.protected_terms ?? [],
          is_published: d.is_published ?? false,
          chat_widget_enabled: d.chat_widget_enabled !== false,
          ai_answers_enabled: d.ai_answers_enabled !== false,
          demo_mode: d.demo_mode ?? false,
          search_indexing_enabled: d.search_indexing_enabled ?? true,
          official_docs_url: d.official_docs_url ?? '',
          seo_title: d.seo_title ?? '',
          seo_description: d.seo_description ?? '',
          og_title: d.og_title ?? '',
          og_description: d.og_description ?? '',
          og_image_url: d.og_image_url ?? '',
          og_image_alt: d.og_image_alt ?? '',
          support_email: d.support_email ?? '',
        };
        // Auto-fill brand name from workspace name if not yet set, then derive defaults
        const effectiveBrand = loaded.brand_name || workspaceName;
        if (!loaded.brand_name && workspaceName) loaded.brand_name = workspaceName;
        const defaults = deriveDefaults(effectiveBrand, loaded);
        initial = { ...loaded, ...defaults };
      } else {
        // No config exists yet — pre-fill everything from workspace name
        const fresh = { ...DEFAULT_CONFIG, brand_name: workspaceName };
        initial = { ...fresh, ...deriveDefaults(workspaceName, fresh) };
      }
      // Load external_capable spaces for featured card pickers
      const spacesRes = await docsService.listSpaces(workspaceId);
      const extSpaces = spacesRes.data?.filter(s => s.type === 'external_capable') ?? [];
      setSpaces(extSpaces);

      // If existing cards reference a space, auto-select it and sync icons from collections
      const existingSlug = (res.data?.homepage_config?.featured_cards ?? []).find(
        (card) => card.link_type === 'collection' && card.space_slug,
      )?.space_slug;
      if (existingSlug) {
        const space = extSpaces.find(s => s.slug === existingSlug);
        if (space) {
          setHomepageSpaceSlug(existingSlug);
          const colRes = await docsService.listCollections(workspaceId, space.id);
          if (colRes.data) {
            setSpaceCollections(colRes.data);
            const existingCards = res.data?.homepage_config?.featured_cards ?? [];
            const synced = syncFeaturedCardsForCollections(
              existingCards,
              colRes.data,
              space.slug,
            );
            initial = { ...initial, homepage_featured_cards: synced };
          }
        }
      }

      // Only mark the form dirty for edits made after defaults and collection icons are synced.
      setConfig(initial);
      setSavedConfig(initial);
      setReverseProxyBasePathInput(initial.reverse_proxy_base_path);
      setLoading(false);
    };
    load();
  }, [workspaceId, workspaceName]);

  const handleSave = async (e: FormEvent) => {
    e.preventDefault();
    setSaving(true);
    const { docsService } = await import('@/lib/services/docsService');
    const res = await docsService.updateHelpcenterConfig(workspaceId, {
      subdomain: config.subdomain || undefined,
      custom_domain: config.custom_domain || undefined,
      public_url_mode: config.public_url_mode,
      reverse_proxy_host: config.reverse_proxy_host || undefined,
      reverse_proxy_base_path: normalizeReverseProxyBasePath(config.reverse_proxy_base_path || reverseProxyBasePathInput),
      brand_name: config.brand_name || undefined,
      brand_logo_url: config.brand_logo_url || undefined,
      brand_logo_dark_url: config.brand_logo_dark_url || undefined,
      brand_color: config.brand_color || undefined,
      favicon_url: config.favicon_url || undefined,
      theme_mode: config.theme_mode,
      header_links: config.header_links,
      footer_config: {
        show_copyright: config.footer_show_copyright,
        copyright_text: config.footer_copyright_text,
        links: config.footer_links,
        social_links: config.footer_social_links,
      },
      homepage_config: {
        hero_title: config.homepage_hero_title,
        hero_subtitle: config.homepage_hero_subtitle,
        featured_cards: config.homepage_featured_cards,
      },
      search_placeholder: config.search_placeholder || undefined,
      protected_terms: config.protected_terms.filter(Boolean),
      is_published: config.is_published,
      chat_widget_enabled: config.chat_widget_enabled,
      ai_answers_enabled: config.ai_answers_enabled,
      demo_mode: config.demo_mode,
      search_indexing_enabled: config.search_indexing_enabled,
      official_docs_url: config.official_docs_url,
      seo_title: config.seo_title || undefined,
      seo_description: config.seo_description || undefined,
      og_title: config.og_title,
      og_description: config.og_description,
      og_image_url: config.og_image_url,
      og_image_alt: config.og_image_alt,
      support_email: config.support_email || undefined,
    });
    // Sync icon changes back to collections
    for (const card of config.homepage_featured_cards) {
      if (card.link_type !== 'collection' || !card.link_value) continue;
      const col = findCollectionByCardLinkValue(spaceCollections, card.link_value);
      if (col && (col.icon ?? '') !== card.icon) {
        await docsService.updateCollection(workspaceId, col.id, { icon: card.icon });
      }
    }

    setSaving(false);
    if (res.error) {
      toast.error(res.error);
    } else {
      if (res.data) setDomainVerification(res.data);
      toast.success('Help center settings saved');
      setSavedConfig(config);
    }
  };

  // ── Header link helpers ──
  const addHeaderLink = () => {
    setConfig({
      ...config,
      header_links: [...config.header_links, { _id: nextLinkId(), label: '', url: '', external: true, style: 'text' as const, position: config.header_links.length }],
    });
  };

  const updateHeaderLink = (index: number, patch: Partial<HelpcenterHeaderLink>) => {
    const links = [...config.header_links];
    links[index] = { ...links[index], ...patch };
    setConfig({ ...config, header_links: links });
  };

  const removeHeaderLink = (index: number) => {
    const filtered = config.header_links.filter((_, i) => i !== index);
    setConfig({ ...config, header_links: filtered.map((l, i) => ({ ...l, position: i })) });
  };

  // ── Header link drag-and-drop ──
  const headerLinkIds = config.header_links.map(l => l._id);
  const dndSensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 5 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  );
  const handleHeaderDragEnd = useCallback((event: DragEndEvent) => {
    const { active, over } = event;
    if (!over || active.id === over.id) return;
    setConfig(prev => {
      const ids = prev.header_links.map(l => l._id);
      const oldIndex = ids.indexOf(active.id as string);
      const newIndex = ids.indexOf(over.id as string);
      const reordered = arrayMove(prev.header_links, oldIndex, newIndex);
      return { ...prev, header_links: reordered.map((l, i) => ({ ...l, position: i })) };
    });
  }, []);

  // ── Footer link helpers ──
  const addFooterLink = () => {
    setConfig({
      ...config,
      footer_links: [...config.footer_links, { label: '', url: '' }],
    });
  };

  const updateFooterLink = (index: number, patch: Partial<HelpcenterFooterLink>) => {
    const links = [...config.footer_links];
    links[index] = { ...links[index], ...patch };
    setConfig({ ...config, footer_links: links });
  };

  const removeFooterLink = (index: number) => {
    setConfig({ ...config, footer_links: config.footer_links.filter((_, i) => i !== index) });
  };

  const handleFooterDragEnd = useCallback((event: DragEndEvent) => {
    const { active, over } = event;
    if (!over || active.id === over.id) return;
    setConfig(prev => {
      const oldIndex = Number(active.id);
      const newIndex = Number(over.id);
      return { ...prev, footer_links: arrayMove(prev.footer_links, oldIndex, newIndex) };
    });
  }, []);

  // ── Social link helpers ──
  const addSocialLink = () => {
    setConfig({
      ...config,
      footer_social_links: [...config.footer_social_links, { platform: 'linkedin', url: '' }],
    });
  };

  const updateSocialLink = (index: number, patch: Partial<HelpcenterSocialLink>) => {
    const links = [...config.footer_social_links];
    links[index] = { ...links[index], ...patch };
    setConfig({ ...config, footer_social_links: links });
  };

  const removeSocialLink = (index: number) => {
    setConfig({ ...config, footer_social_links: config.footer_social_links.filter((_, i) => i !== index) });
  };

  const handleSocialDragEnd = useCallback((event: DragEndEvent) => {
    const { active, over } = event;
    if (!over || active.id === over.id) return;
    setConfig(prev => {
      const oldIndex = Number(active.id);
      const newIndex = Number(over.id);
      return { ...prev, footer_social_links: arrayMove(prev.footer_social_links, oldIndex, newIndex) };
    });
  }, []);

  // ── Featured card helpers (space-driven) ──
  const handleHomepageSpaceChange = async (slug: string) => {
    setHomepageSpaceSlug(slug);
    const space = spaces.find(s => s.slug === slug);
    if (!space) return;
    const { docsService } = await import('@/lib/services/docsService');
    const res = await docsService.listCollections(workspaceId, space.id);
    const cols = res.data ?? [];
    setSpaceCollections(cols);
    setConfig((prev) => {
      const existingCardsForSpace = prev.homepage_featured_cards.filter(
        (card) => card.link_type === 'collection' && card.space_slug === slug,
      );
      if (existingCardsForSpace.length > 0) {
        return {
          ...prev,
          homepage_featured_cards: syncFeaturedCardsForCollections(
            prev.homepage_featured_cards,
            cols,
            slug,
          ),
        };
      }

      const cards: HomepageFeaturedCard[] = cols.map(col => ({
        title: col.name,
        description: col.description ?? '',
        icon: col.icon ?? '',
        link_type: 'collection',
        link_value: col.slug,
        space_slug: slug,
      }));
      return { ...prev, homepage_featured_cards: cards };
    });
  };

  const toggleCollection = (colId: string) => {
    const col = spaceCollections.find(c => c.id === colId);
    if (!col) return;
    const exists = config.homepage_featured_cards.find(c => c.link_value === col.slug);
    if (exists) {
      setConfig(prev => ({
        ...prev,
        homepage_featured_cards: prev.homepage_featured_cards.filter(c => c.link_value !== col.slug),
      }));
    } else {
      // Insert the new card at the position matching the collection's
      // natural order in the space, not at the end. This way unchecking
      // and re-checking a collection puts it back where it was instead
      // of dumping it at the bottom of the featured list.
      const newCard: HomepageFeaturedCard = {
        title: col.name,
        description: col.description ?? '',
        icon: col.icon ?? '',
        link_type: 'collection',
        link_value: col.slug,
        space_slug: homepageSpaceSlug,
      };
      setConfig(prev => {
        const spaceCards = prev.homepage_featured_cards.filter(
          c => c.link_type === 'collection' && c.space_slug === homepageSpaceSlug,
        );
        const otherCards = prev.homepage_featured_cards.filter(
          c => !(c.link_type === 'collection' && c.space_slug === homepageSpaceSlug),
        );
        // Find where this collection sits relative to existing cards
        // based on the collections' natural order in the space.
        const collectionSlugs = spaceCollections.map(c => c.slug);
        const newIdx = collectionSlugs.indexOf(col.slug);
        let insertAt = spaceCards.length;
        for (let i = 0; i < spaceCards.length; i++) {
          const cardIdx = collectionSlugs.indexOf(spaceCards[i].link_value);
          if (cardIdx > newIdx) {
            insertAt = i;
            break;
          }
        }
        const updatedSpaceCards = [...spaceCards];
        updatedSpaceCards.splice(insertAt, 0, newCard);
        return {
          ...prev,
          homepage_featured_cards: [...otherCards, ...updatedSpaceCards],
        };
      });
    }
  };

  const updateCardByCollectionId = (colId: string, patch: Partial<HomepageFeaturedCard>) => {
    const col = spaceCollections.find(c => c.id === colId);
    if (!col) return;
    setConfig(prev => ({
      ...prev,
      homepage_featured_cards: prev.homepage_featured_cards.map(c =>
        c.link_value === col.slug ? { ...c, ...patch } : c
      ),
    }));
  };

  const handleFeaturedCardsDragEnd = useCallback((event: DragEndEvent) => {
    const { active, over } = event;
    if (!over || active.id === over.id || !homepageSpaceSlug) return;

    const orderedCollections = orderCollectionsForFeaturedCards(
      spaceCollections,
      config.homepage_featured_cards,
      homepageSpaceSlug,
    );
    const selectedIds = orderedCollections
      .filter((collection) =>
        !!findFeaturedCardForCollection(
          config.homepage_featured_cards,
          collection,
          homepageSpaceSlug,
        ),
      )
      .map((collection) => collection.id);
    const oldIndex = selectedIds.indexOf(active.id as string);
    const newIndex = selectedIds.indexOf(over.id as string);
    if (oldIndex === -1 || newIndex === -1) return;

    const reorderedIds = arrayMove(selectedIds, oldIndex, newIndex);
    setConfig((prev) => ({
      ...prev,
      homepage_featured_cards: reorderFeaturedCardsForSpace(
        prev.homepage_featured_cards,
        spaceCollections,
        homepageSpaceSlug,
        reorderedIds,
      ),
    }));
  }, [config.homepage_featured_cards, homepageSpaceSlug, spaceCollections]);

  // ── Asset upload helpers ──
  const ogImageInputRef = useRef<HTMLInputElement>(null);
  const [uploadingLogo, setUploadingLogo] = useState(false);
  const [uploadingLogoDark, setUploadingLogoDark] = useState(false);
  const [uploadingFavicon, setUploadingFavicon] = useState(false);
  const [uploadingOGImage, setUploadingOGImage] = useState(false);
  const [copiedGuideLabel, setCopiedGuideLabel] = useState('');

  const copyGuideText = useCallback(async (value: string, label: string) => {
    try {
      await navigator.clipboard.writeText(value);
      setCopiedGuideLabel(label);
      toast.success(`${label} copied`);
      window.setTimeout(() => setCopiedGuideLabel(''), 1800);
    } catch {
      toast.error('Could not copy to clipboard');
    }
  }, []);

  const handleAssetUpload = async (
    file: File | undefined,
    assetType: 'logo' | 'logo_dark' | 'favicon' | 'og_image',
    setUploading: (v: boolean) => void,
    field: 'brand_logo_url' | 'brand_logo_dark_url' | 'favicon_url' | 'og_image_url',
  ) => {
    if (!file) return;
    if (!file.type.startsWith('image/')) {
      toast.error('Please select an image file');
      return;
    }
    if (file.size > 2 * 1024 * 1024) {
      toast.error('Image must be under 2 MB');
      return;
    }
    setUploading(true);
    try {
      const { docsService } = await import('@/lib/services/docsService');
      const res = await docsService.uploadHelpcenterAsset(workspaceId, assetType, file);
      if (res.error || !res.data) {
        toast.error(res.error ?? 'Upload failed');
        return;
      }
      const url = res.data.url;
      setConfig(prev => ({ ...prev, [field]: url }));
      toast.success(`${assetType === 'favicon' ? 'Favicon' : assetType === 'og_image' ? 'Social image' : 'Logo'} uploaded`);
    } catch {
      toast.error('Upload failed');
    } finally {
      setUploading(false);
    }
  };

  if (loading) {
    return (
      <div className="space-y-6">
        <Skeleton className="h-16 w-full rounded-lg" />
        <Skeleton className="h-48 w-full rounded-lg" />
        <Skeleton className="h-32 w-full rounded-lg" />
      </div>
    );
  }

  // Featured cards — all collections (including sub-collections) are
  // eligible. The multi-select tree dropdown handles hierarchy display;
  // only selected/featured ones render as configurable rows below.
  const featuredCollections = orderCollectionsForFeaturedCards(
    spaceCollections,
    config.homepage_featured_cards,
    homepageSpaceSlug,
  ).filter((collection) =>
    !!findFeaturedCardForCollection(
      config.homepage_featured_cards,
      collection,
      homepageSpaceSlug,
    ),
  );
  const selectedFeaturedCollectionIds = featuredCollections.map((c) => c.id);
  const reverseProxyOrigin = buildReverseProxyOrigin(
    config.subdomain,
    config.brand_name,
    workspaceName,
  );
  const reverseProxyTenant = normalizeDomainForDisplay(reverseProxyOrigin)
    .replace(/\.helpin\.center$/, '');
  const reverseProxyPublicHost =
    normalizeDomainForDisplay(config.reverse_proxy_host || config.custom_domain) || 'yourdomain.com';
  const reverseProxyBasePath = normalizeReverseProxyBasePath(reverseProxyBasePathInput);
  const reverseProxyPublicUrl = `https://${reverseProxyPublicHost}${reverseProxyBasePath}`;
  const hostedPublicUrl = reverseProxyOrigin;
  const customDomainHost = normalizeDomainForDisplay(config.custom_domain);
  const customDomainPublicUrl = customDomainHost ? `https://${customDomainHost}` : '';
  const isReverseProxyMode = config.public_url_mode === 'reverse_proxy';
  const activePublicUrl =
    config.public_url_mode === 'reverse_proxy'
      ? reverseProxyPublicUrl
      : config.public_url_mode === 'custom_domain' && customDomainPublicUrl
        ? customDomainPublicUrl
        : hostedPublicUrl;
  const cloudflareWorkerSnippet = buildCloudflareWorkerSnippet(
    reverseProxyOrigin,
    reverseProxyTenant,
    reverseProxyPublicHost,
    reverseProxyBasePath,
  );
  const vercelRewriteSnippet = buildVercelRewriteSnippet(
    reverseProxyOrigin,
    reverseProxyTenant,
    reverseProxyBasePath,
  );
  const awsProxySnippet = buildAwsProxySnippet(
    reverseProxyOrigin,
    reverseProxyTenant,
    reverseProxyPublicHost,
    reverseProxyBasePath,
  );
  const disableReverseProxyMode = () => {
    setConfig({
      ...config,
      public_url_mode: customDomainPublicUrl ? 'custom_domain' : 'hosted_subdomain',
    });
  };
  const selectPublicUrlMode = (value: HelpcenterPublicUrlMode) => {
    setConfig({
      ...config,
      public_url_mode: value,
      reverse_proxy_host:
        value === 'reverse_proxy' && !config.reverse_proxy_host
          ? normalizeDomainForDisplay(config.custom_domain)
          : config.reverse_proxy_host,
    });
  };
  const publicUrlModes: Array<{ value: HelpcenterPublicUrlMode; label: string }> = [
    { value: 'hosted_subdomain', label: 'Hosted subdomain' },
    { value: 'custom_domain', label: 'Custom domain' },
    { value: 'reverse_proxy', label: 'Reverse proxy' },
  ];

  const assistance = [
    config.chat_widget_enabled && 'Live chat',
    config.ai_answers_enabled && 'AI search',
    assistant.enabled && 'Ask AI',
  ].filter(Boolean);
  const published = savedConfig?.is_published ?? false;
  const pendingPublish = published !== config.is_published;
  const themeName = config.theme_mode === 'system' ? 'System' : config.theme_mode === 'dark' ? 'Dark' : 'Light';

  return (
    <form onSubmit={handleSave} className="space-y-3">
      {/* ── Sticky Save Bar — only visible when there are unsaved changes ── */}
      <StickyFormFooter visible={savedConfig !== null && JSON.stringify(config) !== savedSnapshot}>
        <span className="text-xs text-muted-foreground mr-2">Unsaved changes</span>
        <Button type="submit" disabled={saving} size="sm">
          {saving ? 'Saving...' : 'Save Changes'}
        </Button>
      </StickyFormFooter>

      <div className="rounded-lg border border-border/70 bg-card px-4 py-1">
        <SettingsSwitch
          id="hc-publish" label="Publish help center"
          suffix={<span role="status" className="ml-1 inline-flex shrink-0 items-center gap-1.5 text-xs text-quiet-text-secondary">
            <span className={cn('size-1.5 rounded-full', published ? 'bg-quiet-positive' : 'bg-quiet-text-tertiary')} />
            {published ? 'Live' : 'Offline'}
          </span>}
          description={pendingPublish
            ? config.is_published ? 'Save changes to make the help center public.' : 'Save changes to take the help center offline.'
            : config.is_published ? 'Anyone can visit the public help center.' : 'Visitors cannot access the help center.'}
          checked={config.is_published}
          onCheckedChange={checked => setConfig({ ...config, is_published: checked })}
        />
      </div>
      <SettingsSection title="Branding" icon={PaintBoardIcon} defaultOpen bodyClassName="py-1"
        summary={<BrandingSummary color={config.brand_color}>{config.brand_name || workspaceName} · {themeName} theme</BrandingSummary>}>
        <SettingsRow label="Brand name" htmlFor="hc-brand-name">
          <QuietUnderlineInput id="hc-brand-name" value={config.brand_name} placeholder="Your company"
            onChange={event => setConfig({ ...config, brand_name: event.target.value })} />
        </SettingsRow>
        <SettingsRow label="Brand color" htmlFor="hc-brand-color">
          <BrandColorPicker label="Brand color" id="hc-brand-color" value={config.brand_color} onChange={brand_color => setConfig({ ...config, brand_color })} />
        </SettingsRow>
        <ThemeSetting value={config.theme_mode} onChange={value => setConfig({ ...config, theme_mode: value as HelpcenterThemeMode })}
          description={config.theme_mode === 'system' ? 'Visitors can switch themes.' : 'Visitors see only this theme.'} />
        <SettingsSubheading>Logos and browser icon</SettingsSubheading>
        <SettingsImage label="Light mode logo" description="200 × 50 px · SVG or PNG" background="light"
          url={config.brand_logo_url} accept="image/png,image/jpeg,image/webp,image/svg+xml" busy={uploadingLogo}
          onFile={file => handleAssetUpload(file, 'logo', setUploadingLogo, 'brand_logo_url')}
          onRemove={() => setConfig({ ...config, brand_logo_url: '' })} />
        <SettingsImage label="Dark mode logo" description="200 × 50 px · SVG or PNG" background="dark"
          url={config.brand_logo_dark_url} accept="image/png,image/jpeg,image/webp,image/svg+xml" busy={uploadingLogoDark}
          onFile={file => handleAssetUpload(file, 'logo_dark', setUploadingLogoDark, 'brand_logo_dark_url')}
          onRemove={() => setConfig({ ...config, brand_logo_dark_url: '' })} />
        <SettingsImage label="Favicon" description="Browser tab icon · 32 × 32 px"
          url={config.favicon_url} accept="image/png,image/jpeg,image/svg+xml,image/x-icon,image/vnd.microsoft.icon" busy={uploadingFavicon}
          onFile={file => handleAssetUpload(file, 'favicon', setUploadingFavicon, 'favicon_url')}
          onRemove={() => setConfig({ ...config, favicon_url: '' })} />
      </SettingsSection>

      <SettingsSection title="Domain & SEO" icon={GlobeIcon} optionId="helpcenter-domain"
        summary={activePublicUrl || 'Configure your public URL and search visibility'} bodyClassName="py-1">
        <SettingsRow label="Public URL mode" htmlFor="hc-public-url-mode"
          hint="Choose the URL visitors and search engines should use. Reverse proxy takes priority for canonical links and sitemaps.">
          <QuietSelect id="hc-public-url-mode" label="Public URL mode" variant="underline" options={publicUrlModes}
            value={config.public_url_mode} onChange={value => selectPublicUrlMode(value as HelpcenterPublicUrlMode)} />
        </SettingsRow>
        <SettingsRow label="Current public URL">
          <div className="flex items-center gap-2">
            <span className="min-w-0 wrap-anywhere font-mono text-xs text-quiet-text-primary">{activePublicUrl}</span>
            <button type="button" aria-label="Copy current public URL" onClick={() => copyGuideText(activePublicUrl, 'Current public URL')}
              className="inline-flex size-7 shrink-0 items-center justify-center rounded-md text-quiet-text-secondary hover:bg-quiet-hover focus-visible:outline-2 focus-visible:outline-ring">
              {copiedGuideLabel === 'Current public URL' ? <Tick01Icon className="size-3.5" /> : <Copy01Icon className="size-3.5" />}
            </button>
          </div>
        </SettingsRow>
        {isReverseProxyMode && (
          <div className="my-3 rounded-lg border border-primary/20 bg-muted/20 p-4 wrap-anywhere">
            <div className="flex flex-col gap-4 lg:flex-row lg:items-start lg:justify-between">
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-2">
                  <p className="text-sm font-medium">Reverse Proxy</p>
                  <Badge variant="outline" className="h-5 rounded-md px-1.5 text-[10px] font-medium">
                    Enabled
                  </Badge>
                </div>
                <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
                  Route <span className="font-mono text-foreground">{reverseProxyPublicUrl}</span> to <span className="font-mono text-foreground">{reverseProxyOrigin}</span>.
                </p>
              </div>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="w-full sm:w-auto"
                onClick={disableReverseProxyMode}
              >
                Disable Reverse Proxy
              </Button>
            </div>

            <div className="mt-4 grid grid-cols-1 gap-4 @min-[42rem]:grid-cols-3">
              <div className="space-y-2">
                <Label htmlFor="hc-reverse-proxy-host">Public host</Label>
                <QuietUnderlineInput
                  id="hc-reverse-proxy-host"
                  name="helpcenter-reverse-proxy-host"
                  inputMode="url"
                  value={config.reverse_proxy_host}
                  onChange={(e) => setConfig({ ...config, reverse_proxy_host: normalizeDomainForDisplay(e.target.value) })}
                  placeholder="yourdomain.com…"
                  autoComplete="off"
                  spellCheck={false}
                  className="font-mono"
                />
              </div>
              <div className="space-y-2">
                <Label htmlFor="hc-reverse-proxy-base-path">Public base path</Label>
                <QuietUnderlineInput
                  id="hc-reverse-proxy-base-path"
                  name="helpcenter-reverse-proxy-base-path"
                  value={reverseProxyBasePathInput}
                  onChange={(e) => {
                    setReverseProxyBasePathInput(e.target.value);
                    setConfig({ ...config, reverse_proxy_base_path: e.target.value });
                  }}
                  onBlur={() => {
                    setReverseProxyBasePathInput(reverseProxyBasePath);
                    setConfig({ ...config, reverse_proxy_base_path: reverseProxyBasePath });
                  }}
                  placeholder="/docs…"
                  autoComplete="off"
                  spellCheck={false}
                  className="font-mono"
                />
              </div>
              <div className="grid grid-cols-1 gap-2 @min-[32rem]:grid-cols-2 @min-[42rem]:grid-cols-1">
                <div className="rounded-md border bg-background px-3 py-2">
                  <p className="text-[11px] font-medium uppercase tracking-[0.12em] text-muted-foreground">Tenant header</p>
                  <p className="mt-1 wrap-anywhere font-mono text-xs text-foreground">X-Helpin-HC-Tenant: {reverseProxyTenant}</p>
                </div>
                <div className="rounded-md border bg-background px-3 py-2">
                  <p className="text-[11px] font-medium uppercase tracking-[0.12em] text-muted-foreground">Base path header</p>
                  <p className="mt-1 wrap-anywhere font-mono text-xs text-foreground">X-Helpin-HC-Basepath: {reverseProxyBasePath}</p>
                </div>
              </div>
            </div>

            <div className="mt-4 grid grid-cols-1 gap-4 @min-[42rem]:grid-cols-2">
              <div className="space-y-2">
                <div className="flex items-center justify-between gap-3">
                  <p className="text-sm font-medium">Cloudflare Worker</p>
                  <Button type="button" variant="outline" size="sm" onClick={() => copyGuideText(cloudflareWorkerSnippet, 'Cloudflare Worker')}>
                    {copiedGuideLabel === 'Cloudflare Worker' ? <Tick01Icon className="mr-1.5 h-3.5 w-3.5" aria-hidden="true" /> : <Copy01Icon className="mr-1.5 h-3.5 w-3.5" aria-hidden="true" />}
                    {copiedGuideLabel === 'Cloudflare Worker' ? 'Copied' : 'Copy'}
                  </Button>
                </div>
                <CodeSnippet code={cloudflareWorkerSnippet} onCopy={copyGuideText} />
              </div>

              <div className="space-y-2">
                <p className="text-sm font-medium">Other setups</p>
                <ReverseProxyGuideCard
                  title="AWS CloudFront"
                  description={`${reverseProxyBasePath}/* forwards to the Helpin origin with tenant and base-path headers.`}
                  badge="aws"
                  code={awsProxySnippet}
                  onCopy={copyGuideText}
                />
                <ReverseProxyGuideCard
                  title="Vercel"
                  description={`Rewrite ${reverseProxyBasePath} and ${reverseProxyBasePath}/:path* to the Helpin origin.`}
                  badge="▲"
                  code={vercelRewriteSnippet}
                  onCopy={copyGuideText}
                />
              </div>
            </div>
          </div>
        )}
        <SettingsRow label="Help center URL" htmlFor="hc-subdomain" description="Used when no custom domain is set.">
          <div className="flex items-center">
            <QuietUnderlineInput id="hc-subdomain" name="helpcenter-subdomain" value={config.subdomain}
              onChange={event => setConfig({ ...config, subdomain: event.target.value })} placeholder="yourcompany"
              autoComplete="off" spellCheck={false} aria-describedby="hc-subdomain-description" />
            <span className="shrink-0 pl-1 text-sm text-quiet-text-secondary">.helpin.center</span>
          </div>
        </SettingsRow>
        <SettingsRow label="Custom domain" htmlFor="hc-custom-domain">
          <QuietUnderlineInput id="hc-custom-domain" name="helpcenter-custom-domain" inputMode="url" value={config.custom_domain}
            onChange={event => setConfig({ ...config, custom_domain: event.target.value })}
            placeholder="help.yourcompany.com" autoComplete="off" spellCheck={false} />
        </SettingsRow>
        <div className="pb-2">
          <HelpcenterCustomDomainStatus
            verification={domainVerification}
            editedDomain={config.custom_domain}
            editable
            onCheck={async () => {
              const { docsService } = await import('@/lib/services/docsService');
              const checked = await docsService.verifyHelpcenterCustomDomain(workspaceId);
              if (checked.error || !checked.data) {
                toast.error(checked.error || 'Could not check DNS. Try again.');
                return null;
              }
              setDomainVerification(checked.data);
              return checked.data;
            }}
          />
        </div>
        <SettingsRow label="Support email" htmlFor="hc-support-email">
          <QuietUnderlineInput id="hc-support-email" type="email" value={config.support_email}
            onChange={event => setConfig({ ...config, support_email: event.target.value })} placeholder="support@yourcompany.com" />
        </SettingsRow>
        <SettingsSubheading>Search visibility</SettingsSubheading>
        <SettingsSwitch id="hc-demo-mode" label="Demo mode" checked={config.demo_mode} onCheckedChange={checked => setConfig({ ...config, demo_mode: checked })}
          description="Shows a demo disclosure and excludes this help center from search engines. Visitors can still access it." />
        <SettingsSwitch id="hc-indexing" label="Allow search engine indexing" disabled={config.demo_mode}
          className="border-t border-quiet-divider-strong" checked={!config.demo_mode && config.search_indexing_enabled}
          onCheckedChange={checked => setConfig({ ...config, search_indexing_enabled: checked })} />
        <SettingsRow label="Official documentation URL" htmlFor="hc-official-docs">
          <QuietUnderlineInput id="hc-official-docs" type="url" value={config.official_docs_url}
            onChange={event => setConfig({ ...config, official_docs_url: event.target.value })} placeholder="https://docs.example.com" />
        </SettingsRow>
        <SettingsRow label="Meta title" htmlFor="hc-seo-title">
          <QuietUnderlineInput id="hc-seo-title" value={config.seo_title} onChange={event => setConfig({ ...config, seo_title: event.target.value })}
            placeholder="Help Center - Your Company" />
          <p className="mt-1 text-right text-xs text-quiet-text-secondary tabular-nums">{config.seo_title.length}/60 characters</p>
        </SettingsRow>
        <SettingsRow label="Meta description" htmlFor="hc-seo-desc">
          <QuietUnderlineTextarea id="hc-seo-desc" value={config.seo_description} placeholder="Find answers, guides, and documentation..."
            onChange={event => setConfig({ ...config, seo_description: event.target.value })} />
          <p className="mt-1 text-right text-xs text-quiet-text-secondary tabular-nums">{config.seo_description.length}/160 characters</p>
        </SettingsRow>
        <SettingsSubheading>Social sharing</SettingsSubheading>
        <p className="mt-1 text-xs leading-relaxed text-quiet-text-secondary">Default Open Graph tags for the homepage and articles without their own overrides.</p>
        <SettingsRow label="Social title" htmlFor="hc-og-title">
          <QuietUnderlineInput id="hc-og-title" value={config.og_title} onChange={event => setConfig({ ...config, og_title: event.target.value })}
            placeholder="Falls back to meta title" />
        </SettingsRow>
        <SettingsRow label="Social description" htmlFor="hc-og-desc">
          <QuietUnderlineTextarea id="hc-og-desc" value={config.og_description} onChange={event => setConfig({ ...config, og_description: event.target.value })}
            placeholder="Falls back to meta description" />
        </SettingsRow>
        <SettingsRow label="Social image" description="1200 × 630 px · PNG, JPEG or WebP · Up to 2 MB">
          <div className="space-y-2">
            {config.og_image_url && (
              <img src={config.og_image_url} alt={config.og_image_alt || 'Social preview'}
                className="aspect-[1200/630] w-full max-w-md rounded-lg border object-cover" />
            )}
            <div className="flex flex-wrap gap-4">
              <button type="button" disabled={uploadingOGImage} onClick={() => ogImageInputRef.current?.click()}
                className="inline-flex items-center gap-2 py-1 text-sm font-medium hover:underline">
                <Image01Icon className="size-4" />
                {uploadingOGImage ? 'Uploading…' : config.og_image_url ? 'Replace image' : 'Upload image'}
              </button>
              {config.og_image_url && (
                <button type="button" disabled={uploadingOGImage} className="text-xs text-quiet-text-secondary hover:text-quiet-danger-action"
                  aria-label="Remove social image" onClick={() => setConfig({ ...config, og_image_url: '' })}>Remove</button>
              )}
            </div>
            <input ref={ogImageInputRef} type="file" accept="image/png,image/jpeg,image/webp" className="hidden" onChange={event => {
              void handleAssetUpload(event.target.files?.[0], 'og_image', setUploadingOGImage, 'og_image_url');
              event.target.value = '';
            }} />
          </div>
        </SettingsRow>
        <SettingsRow label="Image alt text" htmlFor="hc-og-image-alt">
          <QuietUnderlineInput id="hc-og-image-alt" value={config.og_image_alt} onChange={event => setConfig({ ...config, og_image_alt: event.target.value })}
            placeholder={`${config.brand_name || 'Help center'} preview image`} />
        </SettingsRow>
      </SettingsSection>

      <SettingsSection title="Homepage" icon={LayoutGridIcon} summary={<span className="block truncate">{config.homepage_hero_title || 'Search and introduction'}</span>}>
        <SettingsRow label="Headline" htmlFor="hc-hero-title">
          <QuietUnderlineInput id="hc-hero-title" value={config.homepage_hero_title} placeholder="How can we help?"
            onChange={event => setConfig({ ...config, homepage_hero_title: event.target.value })} />
        </SettingsRow>
        <SettingsRow label="Supporting text" htmlFor="hc-hero-subtitle">
          <QuietUnderlineTextarea id="hc-hero-subtitle" value={config.homepage_hero_subtitle} placeholder="Search our knowledge base or browse topics below"
            onChange={event => setConfig({ ...config, homepage_hero_subtitle: event.target.value })} />
        </SettingsRow>
        <SettingsRow label="Search placeholder" htmlFor="hc-search-placeholder">
          <QuietUnderlineInput id="hc-search-placeholder" value={config.search_placeholder} placeholder="Search articles…"
            onChange={event => setConfig({ ...config, search_placeholder: event.target.value })} />
        </SettingsRow>
        <div className="mt-2 border-t border-quiet-divider-strong py-4">
          <p className="mb-2 text-xs font-medium text-quiet-text-secondary">Homepage preview</p>
          <div className={cn('rounded-lg px-4 py-7 text-center wrap-anywhere',
            config.theme_mode === 'dark' ? 'bg-zinc-900 text-zinc-50' : config.theme_mode === 'light' ? 'bg-zinc-50 text-zinc-900' : 'bg-quiet-row-hover text-quiet-text-primary')}>
            <strong className="text-xl font-semibold">{config.homepage_hero_title || `${config.brand_name || workspaceName} documentation`}</strong>
            <p className="mt-1 text-xs opacity-80">{config.homepage_hero_subtitle || 'Search our knowledge base or browse topics below'}</p>
            <div className="mx-auto mt-4 flex max-w-sm items-center gap-2 rounded-lg border border-current/15 bg-current/5 px-3 py-2.5 text-left text-xs">
              <Search01Icon className="size-4 shrink-0" />
              <span className="flex-1 truncate">{config.search_placeholder || 'Search documentation...'}</span>
              <ArrowRight01Icon className="size-4 shrink-0" />
            </div>
          </div>
        </div>
        <Separator className="mb-4" />

          {/* Featured Cards */}
          <div className="space-y-3">
            <div>
              <Label className="text-sm">Featured Cards</Label>
              <p className="text-xs text-muted-foreground mt-0.5">
                Select a space to populate homepage cards from its collections.
              </p>
            </div>
            <div className="flex items-center gap-2">
              <Select value={homepageSpaceSlug} onValueChange={handleHomepageSpaceChange}>
                <SelectTrigger className="w-48">
                  <SelectValue placeholder="Select a space..." />
                </SelectTrigger>
                <SelectContent>
                  {spaces.map(s => (
                    <SelectItem key={s.id} value={s.slug}>
                      <span className="inline-flex items-center gap-1">
                        <StoredIcon name={s.icon} className="h-4 w-4 shrink-0" textClassName="" />
                        <span>{s.name}</span>
                      </span>
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>

              {spaceCollections.length > 0 ? (() => {
                const homepageSpace = spaces?.find((s) => s.slug === homepageSpaceSlug);
                return (
                  <CollectionTreeMultiSelect
                    collections={spaceCollections}
                    spaceId={homepageSpace?.id ?? ''}
                    selectedIds={selectedFeaturedCollectionIds}
                    onToggle={toggleCollection}
                  />
                );
              })() : homepageSpaceSlug && (
                <p className="text-xs text-muted-foreground">No collections in this space.</p>
              )}
            </div>

            {spaceCollections.length > 0 && featuredCollections.length > 0 && (
                <DndContext sensors={dndSensors} collisionDetection={closestCenter} onDragEnd={handleFeaturedCardsDragEnd}>
                  <SortableContext items={selectedFeaturedCollectionIds} strategy={verticalListSortingStrategy}>
                    <div className="space-y-1.5">
                      {featuredCollections.map(col => {
                        const card = findFeaturedCardForCollection(
                          config.homepage_featured_cards,
                          col,
                          homepageSpaceSlug,
                        );
                        if (!card) return null;
                        return (
                          <SortableFeaturedCollectionRow
                            key={col.id}
                            id={col.id}
                            collection={col}
                            card={card}
                            onToggle={() => toggleCollection(col.id)}
                            onDescriptionChange={(value) => updateCardByCollectionId(col.id, { description: value })}
                            onIconChange={(value) => updateCardByCollectionId(col.id, { icon: value })}
                          />
                        );
                      })}
                    </div>
                  </SortableContext>
                </DndContext>
            )}
          </div>
      </SettingsSection>

      <SettingsSection title="Chat and AI assistance" icon={Message01Icon} bodyClassName="divide-y divide-quiet-divider-strong py-1"
        summary={assistance.join(' · ') || (assistant.ready ? 'Off' : 'Chat widget, AI search and Ask AI')}>
        <SettingsSwitch id="hc-chat-widget-enabled" label="Show the chat widget" aria-label="Show chat widget on help center"
          description={<>Visitors can start a conversation on published help pages.
            {workspaceSlug && <Link to="/w/$slug/settings/chat-general" params={{ slug: workspaceSlug }}
              className="mt-1.5 flex w-fit items-center gap-1 font-medium text-quiet-positive hover:underline">
              Chat widget settings <ArrowRight01Icon className="size-3.5" />
            </Link>}
          </>}
          checked={config.chat_widget_enabled} onCheckedChange={checked => setConfig({ ...config, chat_widget_enabled: checked })} />
        <SettingsSwitch id="hc-ai-answers-enabled" label="AI answers in search" aria-label="AI answers in help center search"
          description="Visitors can request an answer with citations from published articles."
          hint="Limits apply to how often visitors can request an answer."
          checked={config.ai_answers_enabled} onCheckedChange={checked => setConfig({ ...config, ai_answers_enabled: checked })} />
        <SettingsSwitch id={`help-assistant-${workspaceId}`} label="Ask AI assistant" aria-label="Ask AI help assistant"
          description="Saves immediately for both the help center and customer portal. Visitors can ask follow-up questions and reach support."
          hint="Answers cite published articles. Signed-in customers can also get answers from articles available to them in the portal."
          checked={assistant.enabled} disabled={!assistant.ready || assistant.pending} onCheckedChange={assistant.onChange} />
      </SettingsSection>

      <SettingsSection title="Navigation" icon={Link01Icon} summary="Header links and footer configuration" bodyClassName="py-4">
          <div className="grid gap-6 lg:grid-cols-2">
            {/* Header Links */}
            <div className="space-y-3 rounded-lg border border-border/60 p-4">
              <div>
                <Label className="text-sm font-medium">Header Links</Label>
                <p className="text-xs text-muted-foreground mt-0.5">Navigation links in the top bar.</p>
              </div>
              {config.header_links.length === 0 && (
                <p className="text-xs text-muted-foreground py-3 text-center">No header links yet.</p>
              )}
              {config.header_links.length > 0 && (
                <DndContext sensors={dndSensors} collisionDetection={closestCenter} onDragEnd={handleHeaderDragEnd}>
                  <SortableContext items={headerLinkIds} strategy={verticalListSortingStrategy}>
                    {config.header_links.map((link, i) => (
                      <SortableHeaderLinkRow
                        key={headerLinkIds[i]}
                        id={headerLinkIds[i]}
                        link={link}
                        onUpdate={(patch) => updateHeaderLink(i, patch)}
                        onRemove={() => removeHeaderLink(i)}
                      />
                    ))}
                  </SortableContext>
                </DndContext>
              )}
              <div className="flex justify-center">
                <Button type="button" variant="outline" size="sm" className="h-8 text-xs" onClick={addHeaderLink}>
                  <PlusSignIcon className="mr-1 h-3.5 w-3.5" /> Add Link
                </Button>
              </div>
            </div>

            {/* Footer */}
            <div className="space-y-4 rounded-lg border border-border/60 p-4">
              <div>
                <Label className="text-sm font-medium">Footer</Label>
                <p className="text-xs text-muted-foreground mt-0.5">Footer text links, social links, and copyright.</p>
              </div>
              <div className="space-y-3 rounded-md border border-border/50 p-3">
                <SettingsSwitch id="hc-footer-show-copyright" label="Copyright" className="py-1"
                  description="Show copyright text in the public footer." checked={config.footer_show_copyright}
                  onCheckedChange={checked => setConfig({ ...config, footer_show_copyright: checked })} />
                <QuietUnderlineInput
                  id="hc-footer-copyright" aria-label="Copyright text"
                  value={config.footer_copyright_text}
                  onChange={(e) => setConfig({ ...config, footer_copyright_text: e.target.value })}
                  placeholder={`\u00A9 ${new Date().getFullYear()} Your Company. All rights reserved.`}
                  disabled={!config.footer_show_copyright}
                />
              </div>
              <div className="space-y-3">
                <Label className="text-sm">Footer Links</Label>
                <p className="text-xs text-muted-foreground">Links like Privacy, Terms, Status, or Contact.</p>
                {config.footer_links.length === 0 && (
                  <p className="text-xs text-muted-foreground py-2 text-center">No footer links yet.</p>
                )}
                {config.footer_links.length > 8 && (
                  <p className="text-xs text-muted-foreground">Many links may wrap onto multiple lines in the public footer.</p>
                )}
                {config.footer_links.length > 0 && (
                  <DndContext sensors={dndSensors} collisionDetection={closestCenter} onDragEnd={handleFooterDragEnd}>
                    <SortableContext items={config.footer_links.map((_, i) => i)} strategy={verticalListSortingStrategy}>
                      {config.footer_links.map((link, i) => (
                        <SortableFooterLinkRow
                          key={i}
                          id={i}
                          link={link}
                          onUpdate={(patch) => updateFooterLink(i, patch)}
                          onRemove={() => removeFooterLink(i)}
                        />
                      ))}
                    </SortableContext>
                  </DndContext>
                )}
                <div className="flex justify-center">
                  <Button type="button" variant="outline" size="sm" className="h-8 text-xs" onClick={addFooterLink}>
                    <PlusSignIcon className="mr-1 h-3.5 w-3.5" /> Add Link
                  </Button>
                </div>
              </div>
              <div className="space-y-3">
                <Label className="text-sm">Social Links</Label>
                <p className="text-xs text-muted-foreground">Social links render as compact icons before the Helpin attribution.</p>
                {config.footer_social_links.length === 0 && (
                  <p className="text-xs text-muted-foreground py-2 text-center">No social links yet.</p>
                )}
                {config.footer_social_links.length > 0 && (
                  <DndContext sensors={dndSensors} collisionDetection={closestCenter} onDragEnd={handleSocialDragEnd}>
                    <SortableContext items={config.footer_social_links.map((_, i) => i)} strategy={verticalListSortingStrategy}>
                      {config.footer_social_links.map((link, i) => (
                        <SortableSocialLinkRow
                          key={i}
                          id={i}
                          link={link}
                          onUpdate={(patch) => updateSocialLink(i, patch)}
                          onRemove={() => removeSocialLink(i)}
                        />
                      ))}
                    </SortableContext>
                  </DndContext>
                )}
                <div className="flex justify-center">
                  <Button type="button" variant="outline" size="sm" className="h-8 text-xs" onClick={addSocialLink}>
                    <PlusSignIcon className="mr-1 h-3.5 w-3.5" /> Add Social Link
                  </Button>
                </div>
              </div>
            </div>
          </div>
      </SettingsSection>

      <SettingsSection title="Languages and translation" icon={LanguageCircleIcon} className="overflow-visible" bodyClassName="py-4"
        summary={<span className="block truncate">{normalizedLocalesConfig.enabled_locales.map(getHelpcenterLocaleLabel).join(' · ')}</span>}>
            <div className="space-y-6">
              <HelpcenterLocalesCard
                key={`${normalizedLocalesConfig.default_locale}:${normalizedLocalesConfig.enabled_locales.join(',')}:${String(normalizedLocalesConfig.show_language_switcher)}:${String(normalizedLocalesConfig.fallback_to_default_locale)}`}
                config={normalizedLocalesConfig}
                isSaving={updateLocales.isPending}
                onSave={async (data) => {
                  try {
                    await updateLocales.mutateAsync(data)
                    toast.success('Locale settings saved')
                  } catch (err) {
                    toast.error(err instanceof Error ? err.message : 'Failed to save locale settings')
                  }
                }}
              />

              <Separator />

              <div>
                <h3 className="text-sm font-medium">Protected terms</h3>
                <p className="text-xs text-muted-foreground mt-1">
                  Terms that AI will not translate — product names, features, and technical language.
                </p>
                <div className="mt-3">
                  <div className="space-y-3">
                    <div className="flex flex-wrap gap-2">
                      {config.protected_terms.map((term, i) => (
                        <span key={i} className="inline-flex items-center gap-1 rounded-md border border-border/60 bg-muted/30 px-2 py-1 text-sm">
                          {term}
                          <button
                            type="button"
                            onClick={() => setConfig({ ...config, protected_terms: config.protected_terms.filter((_, j) => j !== i) })}
                            className="ml-0.5 text-muted-foreground hover:text-foreground transition-colors"
                          >
                            <Cancel01Icon className="h-3 w-3" />
                          </button>
                        </span>
                      ))}
                    </div>
                    <Input
                      placeholder="Type a term and press Enter..."
                      onKeyDown={(e) => {
                        if (e.key === 'Enter') {
                          e.preventDefault()
                          const val = (e.target as HTMLInputElement).value.trim()
                          if (val && !config.protected_terms.includes(val)) {
                            setConfig({ ...config, protected_terms: [...config.protected_terms, val] })
                            ;(e.target as HTMLInputElement).value = ''
                          }
                        }
                      }}
                    />
                  </div>
                </div>
              </div>

              <Separator />

              <HelpcenterTranslationsTable
                key={workspaceId}
                workspaceId={workspaceId}
                defaultLocale={normalizedLocalesConfig.default_locale}
                enabledLocales={normalizedLocalesConfig.enabled_locales}
              />
            </div>
      </SettingsSection>
    </form>
  );
}
