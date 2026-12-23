export function formatRedirectTargetPath(targetCollectionSlug: string, targetArticleSlug?: string) {
  const collection = targetCollectionSlug.trim().replace(/^\/+|\/+$/g, '')
  const article = (targetArticleSlug ?? '').trim().replace(/^\/+|\/+$/g, '')

  if (collection && article) return `/${collection}/${article}`
  if (collection) return `/c/${collection}`
  if (article) return `/${article}`
  return '/'
}

export function normalizeRedirectSourcePathForDisplay(path: string) {
  const segments = path
    .trim()
    .split('/')
    .map((segment) => segment.trim())
    .filter((segment) => segment.length > 0)

  if (segments.length === 0) return '/'
  return `/${segments.join('/')}`
}

/** Links and copy actions must resolve the same public path, including any base prefix. */
export function redirectPageURL(base: string, path: string) {
  const local = base && path.startsWith(base + '/') ? path.slice(base.length) : path
  if (!/^https:\/\/[^/]/i.test(base) || !/^\/[^/\\]/.test(local) || /[\\?#\s]/.test(local) || /\/\.{1,2}(\/|$)/.test(local)) return null
  return base + local
}
