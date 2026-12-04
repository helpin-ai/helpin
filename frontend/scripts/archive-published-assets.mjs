// Run on both sides of a Netlify publish. Read the actual published deploy,
// including after a manual rollback or a locked staging deploy.
import { createHash } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import { getStore } from '@netlify/blobs';
import { assetType, reconcile, storeName } from '../netlify/asset-archive.mjs';

const siteID = process.env.NETLIFY_SITE_ID;
const token = process.env.NETLIFY_AUTH_TOKEN;
if (!siteID || !token) throw new Error('Netlify site and token are required');
const store = getStore({ name: storeName, siteID, token, consistency: 'strong' });
const apiBase = 'https://api.netlify.com/api/v1/sites/' + siteID;
async function api(path) {
  const response = await fetch(apiBase + path, {
    headers: { authorization: 'Bearer ' + token }, signal: AbortSignal.timeout(30_000),
  });
  if (!response.ok) throw new Error('Reading Netlify release metadata failed: HTTP ' + response.status);
  return response;
}
async function publishedSite() {
  return (await api('')).json();
}
async function* publishedFiles() {
  let path = '/files';
  while (path) {
    const response = await api(path);
    yield* await response.json();
    const next = response.headers.get('link')?.match(/<([^>]+)>;\s*rel="next"/)?.[1];
    if (next && !next.startsWith(apiBase + '/files?')) throw new Error('Unexpected Netlify pagination URL');
    path = next ? next.slice(apiBase.length) : '';
  }
}
const digest = bytes => createHash('sha1').update(bytes).digest('hex');
const site = await publishedSite();
if (!site.published_deploy) {
  console.log('No frontend deployment to archive yet.');
  process.exit(0);
}
const deploy = site.published_deploy;
const origin = new URL(deploy.deploy_ssl_url);
if (origin.protocol !== 'https:' || !origin.hostname.endsWith('.netlify.app')) throw new Error('Invalid deploy permalink');
const live = new Map();
for await (const file of publishedFiles()) {
  const name = file.path.replace(/^\/assets\//, '');
  if (!file.path.startsWith('/assets/') || !assetType(name)) continue;
  if (!/^[0-9a-f]{40}$/.test(file.sha)) throw new Error('Invalid digest for ' + name);
  live.set(name, file.sha);
}
if (!live.size) throw new Error('Published deploy contains no recognized frontend assets');
const previous = await store.get('catalog', { type: 'json' }) ?? {};
const known = new Set(Object.values(previous).map(file => file.sha));
const uploads = Array.from(live).filter(([, sha]) => !known.has(sha));
async function archive([name, sha]) {
  const local = await readFile(new URL('../dist/assets/' + name, import.meta.url)).catch(error => {
    if (error.code !== 'ENOENT') throw error;
  });
  let bytes = local;
  if (!bytes || digest(bytes) !== sha) {
    const response = await fetch(new URL('/assets/' + name, origin), { signal: AbortSignal.timeout(60_000) });
    if (!response.ok) throw new Error('Cannot archive ' + name);
    bytes = new Uint8Array(await response.arrayBuffer());
    if (digest(bytes) !== sha) throw new Error('Deployment digest mismatch for ' + name);
  }
  await store.set('files/' + sha, bytes);
}
for (let i = 0; i < uploads.length; i += 12) await Promise.all(uploads.slice(i, i + 12).map(archive));
if ((await publishedSite()).published_deploy?.id !== deploy.id) throw new Error('Published deploy changed during archive. Retry the job.');

const next = reconcile(previous, live, Date.now());
await store.setJSON('catalog', next);
// Catalog publication precedes deletion. Listing also finds interrupted uploads
// and retries any cleanup that failed during a previous publish.
const keep = new Set(Object.values(next).map(file => 'files/' + file.sha));
const { blobs } = await store.list({ prefix: 'files/' });
const obsolete = blobs.filter(blob => !keep.has(blob.key));
for (let i = 0; i < obsolete.length; i += 12) {
  await Promise.all(obsolete.slice(i, i + 12).map(blob => store.delete(blob.key)));
}
console.log('Archived ' + live.size + ' published frontend files; retained ' + Object.keys(next).length + ' filenames.');

// Exercise the actual production-domain rewrite after switching releases.
// The CLI can succeed even when a missing JS URL returns the SPA's HTML.
if (process.argv.includes('--verify')) {
  const retired = Object.entries(next).find(([name, entry]) => name.endsWith('.js') && entry.until !== null);
  if (retired) {
    const [name, entry] = retired;
    const url = new URL('/assets/' + name, site.ssl_url);
    let ok = false;
    for (let attempt = 0; attempt < 6; attempt++) {
      const response = await fetch(url, { signal: AbortSignal.timeout(20_000), cache: 'no-store' });
      if (response.ok && response.headers.get('content-type')?.includes('javascript')
        && digest(new Uint8Array(await response.arrayBuffer())) === entry.sha) {
        ok = true;
        break;
      }
      await new Promise(resolve => setTimeout(resolve, 3_000));
    }
    if (!ok) throw new Error('Public URL did not serve the expected retired frontend asset: ' + name);
  }
}
