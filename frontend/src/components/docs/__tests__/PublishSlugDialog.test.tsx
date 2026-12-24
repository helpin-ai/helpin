// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { DocsHelpcenterConfig } from '@/lib/docsTypes'
import { PublishSlugDialog } from '../helpcenter/PublishSlugDialog'
import { click, fill, setupDocsForm, submit } from './docsFormTestUtils'

describe('PublishSlugDialog', () => {
  const render = setupDocsForm()
  const props = {
    open: true, onOpenChange: vi.fn(), articleTitle: 'Getting started', locale: 'en',
    config: { subdomain: 'example', public_url_mode: 'hosted_subdomain', enabled_locales: ['en'] } as DocsHelpcenterConfig,
    slug: 'start', onSlugChange: vi.fn(), onConfirm: vi.fn(), isPublishing: false, customersOnly: false,
  }
  beforeEach(() => { vi.stubEnv('VITE_HELPCENTER_URL', 'https://helpcenter.helpin.ai') })
  afterEach(() => { vi.unstubAllEnvs() })

  it('previews the normalized public address and submits that same slug', async () => {
    await render(<PublishSlugDialog {...props} publicId="a1b2c3" slug="-getting--started-" />)
    expect(document.body.textContent).toContain('https://example.helpin.center/articles/getting-started-a1b2c3')
    await click(submit())
    expect(props.onConfirm).toHaveBeenCalledWith('getting-started')
  })

  it('preserves the localized title and route for a translation', async () => {
    const config = { ...props.config, enabled_locales: ['en', 'fr'], public_url_mode: 'reverse_proxy' as const,
      reverse_proxy_host: 'docs.example.com', reverse_proxy_base_path: '/help/' }
    await render(<PublishSlugDialog {...props} config={config} locale="fr" translationLabel="French"
      articleTitle="Bienvenue" slug="bienvenue" publicId="a1b2c3" />)
    expect(document.body.textContent).toContain('Publish French translation')
    expect(document.body.textContent).toContain('Bienvenue')
    expect(document.body.textContent).toContain('https://docs.example.com/help/fr/articles/bienvenue-a1b2c3')
  })

  it('never fabricates a public URL for a new article or shows one to portal-only readers', async () => {
    await render(<PublishSlugDialog {...props} />)
    expect(document.body.textContent).toContain('The full URL will be available after publishing')
    expect(document.body.textContent).not.toContain('https://')
    await render(<PublishSlugDialog {...props} customersOnly publicId="a1b2c3" />)
    expect(document.body.textContent).toContain('Only signed-in customers')
    expect(document.body.textContent).not.toContain('https://')
    expect(document.body.textContent).not.toContain('Public help center')
  })

  it('blocks empty and hyphen-only slugs and prevents a second submission while publishing', async () => {
    for (const slug of ['', '---']) {
      await render(<PublishSlugDialog {...props} slug={slug} />)
      expect(submit().disabled).toBe(true)
      expect(document.querySelector('[role="alert"]')?.textContent).toContain('letter or number')
    }
    await render(<PublishSlugDialog {...props} />)
    fill('#publish-slug', 'Hello World')
    expect(props.onSlugChange).toHaveBeenCalledWith('hello-world')
    await render(<PublishSlugDialog {...props} isPublishing />)
    await click(submit())
    expect(props.onConfirm).not.toHaveBeenCalled()
  })
})
