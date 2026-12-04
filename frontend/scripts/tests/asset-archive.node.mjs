import assert from 'node:assert/strict';
import test from 'node:test';
import { assetType, reconcile, retention, serveRetainedAsset } from '../../netlify/asset-archive.mjs';

test('forward publishes and rollbacks serve the bytes required by each open tab', async () => {
  const a = 'DocsEditor-aaaa0001.js';
  const b = 'DocsEditor-bbbb0002.js';
  const shared = 'theme-00000001.css';
  const buildA = new Map([[a, 'one'], [shared, 'css']]);
  const buildB = new Map([[b, 'two'], [shared, 'css']]);
  let catalog = reconcile({}, buildA, 0);
  // A was live for a month before B replaced it.
  const deploy = 30 * 86400_000;
  catalog = reconcile(catalog, buildB, deploy);
  const store = { get: async key => key === 'catalog' ? catalog : new Response(key).body };
  const load = (name, time) => serveRetainedAsset(new Request('https://app.example/assets/' + name), store, time);
  assert.equal(await (await load(a, deploy + retention - 1)).text(), 'files/one');
  assert.equal((await load(a, deploy + retention)).status, 404);
  catalog = reconcile(catalog, buildA, deploy + 100);
  assert.equal(await (await load(b, deploy + 101)).text(), 'files/two');
  assert.equal(catalog[a].until, null);
  catalog = reconcile(catalog, buildB, deploy + 200);
  assert.equal(catalog[a].until, deploy + 200 + retention);
  assert.equal(catalog[shared].until, null);
  const file = await load(a, deploy + 201);
  assert.equal(file.headers.get('content-type'), 'application/javascript');
  assert.equal(await file.text(), 'files/one');
  assert.ok(!(a in reconcile(catalog, buildB, deploy + 200 + retention)));
});
test('archive accepts only fingerprinted public assets', () => {
  for (const name of ['../foo-12345678.js', 'index.html', 'foo.js', 'foo-12345678.js.map', 'helpin-icons/a-12345678.svg']) {
    assert.equal(assetType(name), null);
  }
  assert.equal(assetType('inter-latin-wght-normal-Rj_-a_02.woff2'), 'font/woff2');
});
