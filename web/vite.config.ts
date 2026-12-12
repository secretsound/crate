/// <reference types="vitest/config" />
import { fileURLToPath, URL } from 'node:url'
import { defineConfig, loadEnv, type PluginOption } from 'vite'
import vue from '@vitejs/plugin-vue'
import tailwindcss from '@tailwindcss/vite'
import { VitePWA } from 'vite-plugin-pwa'
import { crateMock } from './mock/plugin'

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), '')
  const mock = env.VITE_MOCK === '1' || env.VITE_MOCK === 'true'
  const isTest = !!process.env.VITEST
  const isStorybook = process.argv.some((a) => /histoire/.test(a))

  const plugins: PluginOption[] = [vue(), tailwindcss()]
  if (mock) plugins.push(crateMock({ needsSetup: env.VITE_MOCK_SETUP === '1' }))
  if (!isTest && !isStorybook) {
    plugins.push(
      VitePWA({
        strategies: 'injectManifest',
        srcDir: 'src',
        filename: 'sw.ts',
        registerType: 'prompt',
        injectRegister: false,
        includeAssets: ['favicon.svg', 'apple-touch-icon.png'],
        injectManifest: {
          globPatterns: ['**/*.{js,css,html,svg,png,woff2}'],
          maximumFileSizeToCacheInBytes: 4 * 1024 * 1024,
        },
        manifest: {
          name: 'Crate',
          short_name: 'Crate',
          description: 'Your self-hosted document archive',
          theme_color: '#4f46e5',
          background_color: '#09090b',
          display: 'standalone',
          start_url: '/',
          scope: '/',
          icons: [
            { src: '/pwa-192.png', sizes: '192x192', type: 'image/png' },
            { src: '/pwa-512.png', sizes: '512x512', type: 'image/png' },
            { src: '/pwa-maskable-512.png', sizes: '512x512', type: 'image/png', purpose: 'maskable' },
          ],
          share_target: {
            action: '/share',
            method: 'POST',
            enctype: 'multipart/form-data',
            params: {
              title: 'title',
              text: 'text',
              files: [
                {
                  name: 'files',
                  accept: ['application/pdf', 'image/*', 'text/plain', '.pdf', '.jpg', '.jpeg', '.png', '.heic', '.tif', '.tiff'],
                },
              ],
            },
          },
        },
        devOptions: { enabled: false },
      }),
    )
  }

  return {
    plugins,
    resolve: {
      alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) },
    },
    define: {
      __VUE_I18N_FULL_INSTALL__: true,
      __VUE_I18N_LEGACY_API__: false,
      __INTLIFY_PROD_DEVTOOLS__: false,
      __CRATE_MOCK__: JSON.stringify(mock),
    },
    server: {
      port: 5173,
      proxy: mock
        ? undefined
        : {
            '/api': {
              target: 'http://localhost:8080',
              changeOrigin: true,
              // keep SSE streams unbuffered
              configure: (proxy) => {
                proxy.on('proxyRes', (proxyRes) => {
                  if (proxyRes.headers['content-type']?.includes('text/event-stream')) {
                    proxyRes.headers['cache-control'] = 'no-cache'
                    proxyRes.headers['x-accel-buffering'] = 'no'
                  }
                })
              },
            },
          },
    },
    build: {
      outDir: 'dist',
      emptyOutDir: true,
      chunkSizeWarningLimit: 1500,
    },
    test: {
      environment: 'jsdom',
      include: ['src/**/*.test.ts', 'mock/**/*.test.ts'],
      setupFiles: ['src/test/setup.ts'],
    },
  }
})
