import path from 'path'
import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

const host = process.env.TAURI_DEV_HOST
const frontendSrc = path.resolve(__dirname, '../../frontend/src')
const desktopSrc = path.resolve(__dirname, './src')

// public/brand copies frontend/public/brand: shared components such as HelpinLogo
// load it by absolute path. Update both together.
export default defineConfig({
  clearScreen: false,
  plugins: [react(), tailwindcss()],
  resolve: {
    dedupe: ['react', 'react-dom', '@tanstack/react-query', 'zustand'],
    alias: [
      { find: '@/hooks/useDesktopNotifications', replacement: path.resolve(__dirname, './src/shims/useDesktopNotifications.ts') },
      { find: '@/components/agents/AISettingsLink', replacement: path.resolve(__dirname, './src/shims/AISettingsLink.tsx') },
      { find: '@edition', replacement: path.resolve(frontendSrc, process.env.VITE_EDITION === 'ee' ? 'ee/edition' : 'edition/community') },
      {
        find: '@desktop',
        replacement: desktopSrc,
      },
      {
        find: '@',
        replacement: frontendSrc,
      },
      {
        find: '@helpin-ai/support-core',
        replacement: path.resolve(__dirname, '../../packages/support-core/src/index.ts'),
      },
      {
        find: '@helpin-ai/shared',
        replacement: path.resolve(__dirname, '../../packages/shared/src/index.ts'),
      },
      {
        find: '@helpin-ai/widget-core/styles',
        replacement: path.resolve(__dirname, '../../packages/widget-core/src/styles/widget.css'),
      },
      {
        find: '@helpin-ai/widget-core',
        replacement: path.resolve(__dirname, '../../packages/widget-core/src/index.ts'),
      },
    ],
  },
  server: {
    port: 5175,
    strictPort: true,
    host: host || false,
    hmr: host
      ? {
          protocol: 'ws',
          host,
          port: 1421,
        }
      : undefined,
    watch: {
      ignored: ['**/src-tauri/**'],
    },
  },
  envPrefix: ['VITE_', 'TAURI_ENV_*'],
  build: {
    target: process.env.TAURI_ENV_PLATFORM === 'windows' ? 'chrome105' : 'safari16',
    minify: !process.env.TAURI_ENV_DEBUG ? 'esbuild' : false,
    sourcemap: !!process.env.TAURI_ENV_DEBUG,
  },
})
