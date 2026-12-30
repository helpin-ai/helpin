import { existsSync, writeFileSync } from 'node:fs';
import { retiredPaths as paths } from '../functions/_middleware.js';

// Limit function invocations to the docs proxy and exact retired URLs.
const output = new URL('../out/', import.meta.url);
for (const path of paths) {
  if (existsSync(new URL(path.slice(1), output))) {
    throw new Error(`The website build reused a retired URL: ${path}`);
  }
}
const routes = { version: 1, include: ['/docs', '/docs/*', ...paths], exclude: [] };
writeFileSync(new URL('_routes.json', output), JSON.stringify(routes, null, 2) + '\n');
