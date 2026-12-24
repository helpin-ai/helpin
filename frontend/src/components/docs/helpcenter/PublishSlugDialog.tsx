import { FormField } from '@/components/design-system/overlay-layout'
import { QuietUnderlineInput } from '@/components/design-system/quiet'
import { Globe02Icon, LockKeyIcon } from '@/lib/icons'
import { sanitizeDocsSlugInput, suggestDocsSlug } from '@/lib/docsSlugs'
import { buildHelpcenterArticleUrl } from '@/lib/helpcenterArticleUrl'
import type { DocsHelpcenterConfig } from '@/lib/docsTypes'
import { DocsFormDialog } from '../DocsFormDialog'

interface PublishSlugDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  articleTitle: string
  locale: string
  translationLabel?: string
  config?: DocsHelpcenterConfig
  publicId?: string
  customersOnly: boolean
  slug: string
  onSlugChange: (slug: string) => void
  onConfirm: (slug: string) => void
  isPublishing: boolean
}

export function PublishSlugDialog({
  open, onOpenChange, articleTitle, locale, translationLabel, config, publicId,
  customersOnly, slug, onSlugChange, onConfirm, isPublishing,
}: PublishSlugDialogProps) {
  // Leave the typed value editable. The server strips outer and repeated hyphens.
  const normalized = suggestDocsSlug(slug, '')
  const address = open && !customersOnly && normalized
    ? buildHelpcenterArticleUrl(config, normalized, publicId, locale)
    : null
  const AudienceIcon = customersOnly ? LockKeyIcon : Globe02Icon

  return (
    <DocsFormDialog
      size="wide"
      open={open}
      onOpenChange={onOpenChange}
      title={translationLabel ? `Publish ${translationLabel} translation` : 'Publish article'}
      description={articleTitle}
      action={translationLabel ? 'Publish translation' : 'Publish article'}
      pending={isPublishing}
      pendingLabel="Publishing…"
      disabled={!normalized}
      error={!normalized ? 'Enter a slug with a letter or number.' : undefined}
      onSubmit={() => onConfirm(normalized)}
    >
      <FormField id="publish-slug" label="URL slug">
        <QuietUnderlineInput
          id="publish-slug"
          value={slug}
          autoFocus
          autoCapitalize="none"
          spellCheck={false}
          aria-invalid={!normalized}
          aria-describedby={!normalized ? 'docs-form-error' : undefined}
          onChange={(event) => onSlugChange(sanitizeDocsSlugInput(event.target.value))}
          placeholder="article-slug"
        />
      </FormField>
      <div aria-live="polite" className="grid min-w-0 grid-cols-1 gap-[5px]">
        <div data-slot="label" className="flex items-center gap-2">
          <AudienceIcon className="size-4 shrink-0 text-quiet-text-secondary" />
          {customersOnly ? 'Customer portal' : 'Public help center'}
        </div>
        {customersOnly ? (
          <p className="text-xs leading-[18px] text-quiet-text-secondary">Only signed-in customers can read this article.</p>
        ) : address ? (
          <span className="cursor-text text-[12.5px] leading-[19px] tracking-[-0.01em] text-pretty wrap-anywhere text-quiet-text-secondary select-all">
            {address}
          </span>
        ) : normalized && (
          <p className="text-xs leading-[18px] text-quiet-text-secondary">The full URL will be available after publishing.</p>
        )}
      </div>
    </DocsFormDialog>
  )
}
