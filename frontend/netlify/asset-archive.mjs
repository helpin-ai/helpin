// Only immutable, top-level Vite build outputs belong in the site-wide archive.
const types = {
  js: 'application/javascript', css: 'text/css', woff2: 'font/woff2', woff: 'font/woff',
  ttf: 'font/ttf', wasm: 'application/wasm', png: 'image/png', svg: 'image/svg+xml',
  webp: 'image/webp', jpg: 'image/jpeg', gif: 'image/gif', avif: 'image/avif',
};
export const storeName = 'frontend-release-assets-v1';
export const retention = 14 * 24 * 60 * 60_000;

export function assetType(name) {
  const match = /^[\w.-]+-[\w-]{8}\.([a-z0-9]+)$/.exec(name);
  return match && Object.hasOwn(types, match[1]) ? types[match[1]] : null;
}

// A null deadline pins the currently published files. Reusing an asset in a
// rollback pins it again; its next retirement starts a fresh window.
export function reconcile(previous, live, now) {
  const files = {};
  for (const [name, entry] of Object.entries(previous)) {
    const until = entry.until ?? now + retention;
    if (until > now) files[name] = { sha: entry.sha, until };
  }
  for (const [name, sha] of live) files[name] = { sha, until: null };
  return files;
}

export async function serveRetainedAsset(request, store, now = Date.now()) {
  const missing = () => new Response(null, { status: 404, headers: { 'cache-control': 'no-store' } });
  if (!['GET', 'HEAD'].includes(request.method)) return missing();
  const url = new URL(request.url);
  const name = url.searchParams.get('asset') ?? url.pathname.replace(/^\/assets\//, '');
  const type = assetType(name);
  if (!type) return missing();
  const catalog = await store.get('catalog', { type: 'json' });
  const entry = catalog?.[name];
  if (!entry || (entry.until !== null && now >= entry.until)) return missing();
  const stream = await store.get('files/' + entry.sha, { type: 'stream' });
  if (!stream) return missing();
  if (request.method === 'HEAD') await stream.cancel();
  return new Response(request.method === 'HEAD' ? null : stream, {
    headers: {
      'content-type': type,
      'cache-control': 'public, max-age=3600, immutable',
      'x-content-type-options': 'nosniff',
    },
  });
}
