import type { KnipConfig } from 'knip';

const enterprise = process.env.VITE_EDITION === 'ee';
const edition = enterprise ? 'src/ee/edition' : 'src/edition/community';

export default {
  workspaces: {
    '.': { entry: ['scripts/**/*.{js,mjs,cjs,ts}'], project: ['scripts/**/*.{js,mjs,cjs,ts}'] },
    frontend: {
      entry: [
        'src/main.tsx', 'src/portal/main.tsx', ...(enterprise ? ['src/ee/admin/main.tsx'] : []), 'src/routes/**/*.{ts,tsx}',
        // Netlify loads these functions directly, and the release workflows invoke the archive script.
        'netlify/functions/*.mjs', 'scripts/archive-published-assets.mjs',
      ],
      project: ['src/**/*.{ts,tsx}', ...(!enterprise ? ['!src/ee/**'] : [])],
      paths: {
        '@/*': ['./src/*'],
        '@edition': [`./${edition}`],
        '@edition/*': [`./${edition}/*`],
        '@helpin-ai/widget-core': ['../packages/widget-core/src/index.ts'],
      },
    },
    'apps/support-desktop': {
      entry: ['src/main.tsx'],
      project: ['src/**/*.{ts,tsx}'],
      paths: { '@edition': [`../../frontend/${edition}`], '@edition/*': [`../../frontend/${edition}/*`] },
    },
    'apps/support-mobile': { entry: ['src/main.tsx'], project: ['src/**/*.{ts,tsx}'] },
    'apps/email-notice': {},
    'help-center': { entry: ['src/client.tsx', 'src/routes/**/*.{ts,tsx}'], project: ['src/**/*.{ts,tsx}'] },
    website: {
      // Standalone maintenance scripts/tests and the palette shipped in the public brand kit.
      entry: ['scripts/*.mjs', 'tests/*.test.mjs', 'public/brand/kit/helpin-palette.css'],
    },
    'packages/sdk-js': {
      entry: ['src/index.ts', 'src/loader.ts', 'playwright*.config.ts', 'test/e2e/**/*.ts'],
      project: ['src/**/*.ts'],
      // These configs only declare testDir; static entry globs avoid executing Playwright.
      playwright: false,
      includeEntryExports: false,
    },
    'packages/*': {
      // Published package entrypoints are public API, even without local consumers.
      entry: ['src/index.ts', 'src/main.tsx'],
      project: ['src/**/*.{ts,tsx,vue}'],
      includeEntryExports: false,
    },
  },
} satisfies KnipConfig;
