import assert from 'node:assert/strict';
import { readdirSync } from 'node:fs';
import { join, relative, sep } from 'node:path';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';

const publicFiles = new Set([
  '_headers',
  '_redirects',
  'brand/kit/helpin-brand-kit.zip',
  'brand/kit/helpin-palette.css',
  'brand/kit/helpin-palette.json',
  'fonts/inter/LICENSE',
  'install.sh',
  'llms.txt',
]);

function files(directory) {
  const root = fileURLToPath(new URL(directory, import.meta.url));
  return readdirSync(root, { recursive: true, withFileTypes: true })
    .filter(entry => !entry.isDirectory())
    .map(entry => ({
      path: relative(root, join(entry.parentPath, entry.name)).split(sep).join('/'),
      regular: entry.isFile(),
    }));
}

test('only published media and reviewed downloads ship as static assets', () => {
  const unexpected = [];
  for (const { path, regular } of files('../public/')) {
    const media = /\.(?:avif|ico|jpe?g|mp4|png|svg|webmanifest|webp|woff2)$/i.test(path);
    if (!regular || !(media || publicFiles.has(path))) unexpected.push(path);
  }
  assert.deepEqual(unexpected, [], 'Review new public files before publishing them');
});

test('product image working files stay out of the public repository', () => {
  const notes = files('../src/app/(site)/products/')
    .map(entry => entry.path)
    .filter(path => /\/assets\/.*\.(?:json|txt|md)$/i.test(path));
  assert.deepEqual(notes, []);
});
