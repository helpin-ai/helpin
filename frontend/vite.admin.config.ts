import path from 'path'
import { defineConfig, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

// The admin console (EE) served on its own host, such as admin.helpin.ai.
// That host also routes /api to the API, so requests stay same-origin and the
// admin cookies never leave it.
const contentSecurityPolicy = [
  "default-src 'self'",
  "script-src 'self'",
  "style-src 'self' 'unsafe-inline'",
  "img-src 'self' data: https:",
  "font-src 'self' data:",
  "connect-src 'self'",
  "object-src 'none'",
  "base-uri 'self'",
  "form-action 'self'",
].join('; ')

// Vite's dev server injects inline scripts, so the CSP is added to the
// production build only. The host should also send it as a header, with
// frame-ancestors 'none', which a meta tag cannot carry.
const adminCsp: Plugin = {
  name: 'helpin-admin-csp',
  apply: 'build',
  transformIndexHtml: (html) =>
    html.replace('<meta charset="UTF-8" />', `<meta charset="UTF-8" />\n    <meta http-equiv="Content-Security-Policy" content="${contentSecurityPolicy}" />`),
}

// The dev server's SPA fallback would serve the main app's index.html.
const adminHtmlInDev: Plugin = {
  name: 'helpin-admin-dev-html',
  apply: 'serve',
  configureServer(server) {
    server.middlewares.use((req, _res, next) => {
      if (req.method === 'GET' && req.headers.accept?.includes('text/html')) req.url = '/admin.html'
      next()
    })
  },
}

export default defineConfig({
  publicDir: false,
  plugins: [react({ babel: { plugins: ['babel-plugin-react-compiler'] } }), tailwindcss(), adminCsp, adminHtmlInDev],
  resolve: {
    dedupe: ['react', 'react-dom', '@tanstack/react-query'],
    alias: {
      '@edition': path.resolve(__dirname, './src/ee/edition'),
      '@': path.resolve(__dirname, './src'),
      '@helpin-ai/shared': path.resolve(__dirname, '../packages/shared/src/index.ts'),
      '@helpin-ai/support-core': path.resolve(__dirname, '../packages/support-core/src/index.ts'),
    },
  },
  server: {
    port: 5179,
    strictPort: true,
    // No changeOrigin: the API checks that admin requests arrive on the admin
    // host, so the Host header must stay localhost:5179 (ADMIN_BASE_URL).
    proxy: { '/api': { target: 'http://localhost:8080' } },
  },
  build: {
    outDir: 'dist-admin',
    emptyOutDir: true,
    rollupOptions: { input: path.resolve(__dirname, 'admin.html') },
  },
})
