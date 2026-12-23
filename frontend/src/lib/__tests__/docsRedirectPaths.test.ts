import { describe, expect, it } from 'vitest'

import { formatRedirectTargetPath, normalizeRedirectSourcePathForDisplay, redirectPageURL } from '@/lib/docsRedirectPaths'

describe('docsRedirectPaths', () => {
  it('uses the Help Center prefix once and falls back to path-only for unavailable links', () => {
    const base = 'https://docs.example.test/help'
    const path = '/articles/intro-aabbccdd'
    expect(redirectPageURL(base, path)).toBe(base + path)
    expect(redirectPageURL(base, base + path)).toBe(base + path)
    expect(redirectPageURL('', path)).toBeNull()
    expect(redirectPageURL(base, '//other.example.test')).toBeNull()
  })

  it('formats collectionless article targets without a double slash', () => {
    expect(formatRedirectTargetPath('', 'updated-article')).toBe('/updated-article')
  })

  it('normalizes malformed source paths for display', () => {
    expect(normalizeRedirectSourcePathForDisplay('//legacy-article')).toBe('/legacy-article')
  })

  it('collapses duplicate slashes anywhere in the source path', () => {
    expect(normalizeRedirectSourcePathForDisplay('//legacy//article')).toBe('/legacy/article')
  })
})
