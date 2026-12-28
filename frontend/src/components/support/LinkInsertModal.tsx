import { useEffect, useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import {
  Dialog,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { FormDialogBody, FormDialogContent, FormFieldGroup } from '@/components/design-system/overlay-layout';
import { FormPrimaryAction, FormSecondaryAction } from '@/components/design-system/form-actions';
import { Label } from '@/components/ui/label';
import { ScrollArea } from '@/components/ui/scroll-area';
import { BookOpen01Icon, Loading01Icon } from '@/lib/icons';
import { QuietSearchInput, QuietTextAction, QuietUnderlineInput } from '@/components/design-system/quiet';
import { unwrap } from '@/lib/queryUtils';
import { docsService } from '@/lib/services/docsService';
import { queryKeys } from '@/lib/queryKeys';
import type { DocsDocument, DocsHelpcenterConfig } from '@/lib/docsTypes';
import { cn } from '@/lib/utils';
import { normalizeSupportLinkInput } from './supportComposerExtensions';

type ArticleLink = Pick<DocsDocument, 'id' | 'title' | 'live_slug' | 'hc_slug'>;

interface LinkInsertModalProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  workspaceId: string;
  initialLabel?: string;
  initialUrl?: string;
  onInsert: (label: string, url: string) => void;
  onRemove?: () => void;
}

type TabValue = 'external' | 'kb';

function buildArticleUrl(config: DocsHelpcenterConfig | null | undefined, slug: string): string {
  if (!slug) return '';
  const host = config?.custom_domain?.trim() || (config?.subdomain ? `${config.subdomain}.helpin.center` : '');
  if (!host) return `/${slug.replace(/^\/+/, '')}`;
  const cleanSlug = slug.replace(/^\/+/, '');
  return `https://${host}/${cleanSlug}`;
}

export function LinkInsertModal({
  open,
  onOpenChange,
  workspaceId,
  initialLabel = '',
  initialUrl = '',
  onInsert,
  onRemove,
}: LinkInsertModalProps) {
  const [tab, setTab] = useState<TabValue>('external');
  const [label, setLabel] = useState(initialLabel);
  const [url, setUrl] = useState(initialUrl);
  const [search, setSearch] = useState('');
  const [selectedArticleId, setSelectedArticleId] = useState<string | null>(null);

  useEffect(() => {
    if (open) {
      setLabel(initialLabel);
      setUrl(initialUrl);
      setSearch('');
      setSelectedArticleId(null);
      setTab('external');
    }
  }, [open, initialLabel, initialUrl]);

  const { data: helpcenterConfig } = useQuery({
    queryKey: queryKeys.docs.helpcenterConfig(workspaceId),
    queryFn: async () => unwrap(await docsService.getHelpcenterConfig(workspaceId)),
    enabled: open && !!workspaceId,
    staleTime: 5 * 60_000,
  });

  const trimmedSearch = search.trim();
  const { data: searchResults, isLoading: isSearching } = useQuery({
    queryKey: [...queryKeys.docs.search(workspaceId, trimmedSearch), { status: 'published' }],
    queryFn: async () => unwrap(await docsService.search(workspaceId, trimmedSearch, { status: 'published', limit: 25 })),
    enabled: open && tab === 'kb' && !!workspaceId && trimmedSearch.length > 0,
  });

  const { data: publishedDocs, isLoading: isLoadingDocs } = useQuery({
    queryKey: [...queryKeys.docs.documents(workspaceId), { status: 'published' }],
    queryFn: async () => unwrap(await docsService.listDocuments(workspaceId, { status: 'published' })),
    enabled: open && tab === 'kb' && !!workspaceId && trimmedSearch.length === 0,
    staleTime: 60_000,
  });

  const articles: ArticleLink[] = useMemo(() => {
    if (trimmedSearch && searchResults) return searchResults;
    return publishedDocs ?? [];
  }, [trimmedSearch, searchResults, publishedDocs]);

  const selectedArticle = articles.find((a) => a.id === selectedArticleId) ?? null;

  function handleSelectArticle(article: ArticleLink) {
    setSelectedArticleId(article.id);
    setLabel(article.title);
    const slug = article.live_slug || article.hc_slug || '';
    setUrl(buildArticleUrl(helpcenterConfig, slug));
  }

  function handleInsert() {
    const trimmedLabel = label.trim();
    const trimmedUrl = url.trim();
    if (!trimmedLabel || !trimmedUrl) return;
    onInsert(trimmedLabel, normalizeSupportLinkInput(trimmedUrl));
    onOpenChange(false);
  }

  const externalCanInsert = label.trim().length > 0 && url.trim().length > 0;
  const kbCanInsert = !!selectedArticle && url.trim().length > 0;
  const isLoadingArticles = isLoadingDocs || isSearching;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <FormDialogContent aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>{initialUrl ? 'Edit link' : 'Insert link'}</DialogTitle>
        </DialogHeader>

        <FormDialogBody>
          <Tabs className="min-w-0 gap-0" value={tab} onValueChange={(v) => setTab(v as TabValue)}>
            <TabsList variant="quiet" className="w-full gap-5 rounded-none border-b border-quiet-divider-strong max-[416px]:gap-3">
              <TabsTrigger className="min-w-0 shrink! text-[12.5px]! leading-[18px] whitespace-normal focus-visible:underline" value="external">External URL</TabsTrigger>
              <TabsTrigger className="min-w-0 shrink! text-[12.5px]! leading-[18px] whitespace-normal focus-visible:underline" value="kb">Knowledge Base Article</TabsTrigger>
            </TabsList>

            <TabsContent value="external" className="min-w-0 space-y-[var(--overlay-gap)] pt-[var(--overlay-gap)]">
              <FormFieldGroup>
                <Label htmlFor="link-label">Link label</Label>
                <QuietUnderlineInput
                  id="link-label"
                  value={label}
                  onChange={(e) => setLabel(e.target.value)}
                  placeholder="What people see"
                  autoFocus
                />
              </FormFieldGroup>
              <FormFieldGroup>
                <Label htmlFor="link-url">Link URL</Label>
                <QuietUnderlineInput
                  id="link-url"
                  value={url}
                  onChange={(e) => setUrl(e.target.value)}
                  placeholder="Enter the link URL..."
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && externalCanInsert) {
                      e.preventDefault();
                      handleInsert();
                    }
                  }}
                />
              </FormFieldGroup>
            </TabsContent>

            <TabsContent value="kb" className="min-w-0 space-y-3 pt-[var(--overlay-gap)]">
              <QuietSearchInput
                aria-label="Search published articles"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Search published articles..."
              />

              <ScrollArea className="h-[clamp(8rem,32dvh,16rem)] rounded-md border border-quiet-divider-strong">
                {isLoadingArticles ? (
                  <div className="flex h-32 items-center justify-center text-muted-foreground">
                    <Loading01Icon className="h-4 w-4 animate-spin" />
                  </div>
                ) : articles.length === 0 ? (
                  <div className="flex h-32 flex-col items-center justify-center gap-2 text-center text-sm text-muted-foreground">
                    <BookOpen01Icon className="h-5 w-5 opacity-50" />
                    <p>{trimmedSearch ? 'No articles match this search.' : 'No published articles yet.'}</p>
                  </div>
                ) : (
                  <ul className="divide-y">
                    {articles.map((article) => {
                      const isSelected = selectedArticleId === article.id;
                      const slug = article.live_slug || article.hc_slug || '';
                      return (
                        <li key={article.id}>
                          <button
                            type="button"
                            aria-pressed={isSelected}
                            onClick={() => handleSelectArticle(article)}
                            className={cn(
                              'flex w-full min-w-0 flex-col items-start gap-0.5 px-3 py-2 text-left transition-colors hover:bg-quiet-hover',
                              isSelected && 'bg-quiet-hover shadow-[inset_2px_0_var(--quiet-text-primary)]',
                            )}
                          >
                            <span className="max-w-full text-sm font-medium wrap-anywhere">{article.title || 'Untitled'}</span>
                            {slug && (
                              <span className="max-w-full truncate text-xs text-quiet-text-tertiary">/{slug.replace(/^\/+/, '')}</span>
                            )}
                          </button>
                        </li>
                      );
                    })}
                  </ul>
                )}
              </ScrollArea>

              {selectedArticle && (
                <FormFieldGroup>
                  <Label htmlFor="kb-label">Link label</Label>
                  <QuietUnderlineInput
                    id="kb-label"
                    value={label}
                    onChange={(e) => setLabel(e.target.value)}
                  />
                </FormFieldGroup>
              )}
            </TabsContent>
          </Tabs>
        </FormDialogBody>
        <DialogFooter>
          {onRemove && initialUrl && (
            <QuietTextAction
              type="button"
              data-form-action=""
              className="relative mr-auto h-8 text-quiet-danger-action hover:text-quiet-danger-hover hover:underline"
              onClick={() => {
                onRemove();
                onOpenChange(false);
              }}
            >
              Remove link
            </QuietTextAction>
          )}
          <FormSecondaryAction onClick={() => onOpenChange(false)}>Cancel</FormSecondaryAction>
          <FormPrimaryAction
            onClick={handleInsert}
            disabled={tab === 'external' ? !externalCanInsert : !kbCanInsert}
            pendingLabel="Saving…"
          >
            {initialUrl ? 'Update link' : 'Insert link'}
          </FormPrimaryAction>
        </DialogFooter>
      </FormDialogContent>
    </Dialog>
  );
}
