/// <reference types="vitest" />
import path from "path"
import { defineConfig, loadEnv, type Plugin } from 'vite'
import { TanStackRouterVite } from '@tanstack/router-plugin/vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { injectShareMetadata, loadPreviewHead } from './netlify/edge-functions/share-meta'

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), '')
  const editionPath = env.VITE_EDITION === 'ee' ? './src/ee/edition' : './src/edition/community'
  const hmrHost = env.VITE_HMR_HOST?.trim()
  const hmrClientPort = Number(env.VITE_HMR_CLIENT_PORT) || undefined

  return {
  plugins: [
    {
      name: 'helpin-link-preview-metadata',
      apply: 'serve',
      async transformIndexHtml(html, context) {
        if (!context.originalUrl || context.originalUrl === '/index.html') return html
        const apiBase = env.VITE_API_URL?.startsWith('http') ? env.VITE_API_URL : 'http://localhost:8080/api'
        try {
          const url = new URL(context.originalUrl, 'http://localhost')
          const head = await loadPreviewHead(url.pathname, url.search.slice(1), apiBase)
          return head ? injectShareMetadata({ html, head }) : html
        } catch {
          return html
        }
      },
    } satisfies Plugin,
    TanStackRouterVite({
      autoCodeSplitting: true,
      ...(env.VITE_EDITION === 'ee' ? {} : {
        routeFileIgnorePattern: '(^|/)(billing|billing-preview|impersonate)\\.tsx$',
        generatedRouteTree: './.tanstack/routeTree.community.gen.js',
        disableTypes: true,
      }),
    }),
    react({
      babel: {
        plugins: ['babel-plugin-react-compiler'],
      },
    }),
    tailwindcss(),
    mode === 'development' && env.VITE_REACT_SCAN === 'true' && {
      name: 'react-scan',
      transformIndexHtml(html: string) {
        return html.replace(
          '<head>',
          '<head><script src="https://unpkg.com/react-scan/dist/auto.global.js" crossorigin="anonymous"></script>',
        );
      },
    },
  ].filter(Boolean),
  server: {
    proxy: {
      '/api/link-previews/image': {
        target: env.VITE_API_URL?.startsWith('http') ? new URL(env.VITE_API_URL).origin : 'http://localhost:8080',
        changeOrigin: true,
      },
    },
    headers: {
      'Cache-Control': 'no-store',
    },
    // Extra dev hostnames (comma-separated), e.g. a tunnel or LAN name; localhost is always allowed.
    allowedHosts: (env.VITE_ALLOWED_HOSTS ?? "").split(",").map((h) => h.trim()).filter(Boolean),
    ...(hmrHost ? {
      hmr: { host: hmrHost, protocol: "wss", clientPort: hmrClientPort ?? 443 },
    } : {}),
  },
  resolve: {
    dedupe: ['react', 'react-dom', '@tanstack/react-query', 'zustand'],
    alias: {
      "@edition": path.resolve(__dirname, editionPath),
      // Keep the shared route type catalog stable; the Community runtime tree
      // is generated separately and never registers commercial routes.
      ...(env.VITE_EDITION === 'ee' ? {} : {
        './routeTree.gen': path.resolve(__dirname, './.tanstack/routeTree.community.gen.js'),
      }),
      "@": path.resolve(__dirname, "./src"),
      // The published package declares lib/index.js as its main entry but only
      // ships the ESM build. Resolve that shipped entry explicitly for Vite.
      "@helpin-ai/react": path.resolve(__dirname, "./node_modules/@helpin-ai/react/lib/index.es.js"),
      "@helpin-ai/shared": path.resolve(__dirname, "../packages/shared/src/index.ts"),
      "@helpin-ai/support-core": path.resolve(__dirname, "../packages/support-core/src/index.ts"),
      "@helpin-ai/widget-core/styles": path.resolve(__dirname, "../packages/widget-core/src/styles/widget.css"),
      "@helpin-ai/widget-core": path.resolve(__dirname, "../packages/widget-core/dist/index.js"),
    },
  },
  // Vitest config — colocated with vite to inherit aliases + plugins.
  // Per-file `// @vitest-environment jsdom` directives keep working.
  test: {
    exclude: [
      '**/node_modules/**',
      '**/dist/**',
      '**/e2e/**',
      '**/.idea/**',
      '**/.git/**',
      '**/.cache/**',
      ...(env.VITE_EDITION === 'ee' ? [] : ['**/src/ee/**']),
    ],
  },
}})
