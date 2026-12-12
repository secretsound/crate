/// <reference types="vitest/config" />
import { writeFileSync } from 'node:fs'
import { fileURLToPath, URL } from 'node:url'
import { defineConfig, loadEnv, type PluginOption, type UserConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import tailwindcss from '@tailwindcss/vite'
import { VitePWA } from 'vite-plugin-pwa'

export default defineConfig(async ({ command, mode }): Promise<UserConfig> => {
  const env = loadEnv(mode, process.cwd(), '')
  const mock = env.VITE_MOCK === '1' || env.VITE_MOCK === 'true'
  if (mock && command === 'build') throw new Error('VITE_MOCK is for the dev server only; unset it to build')
  const isTest = !!process.env.VITEST
  const isStorybook = process.argv.some((a) => /histoire/.test(a))

  const plugins: PluginOption[] = [
    vue(),
    tailwindcss(),
    {
      // web/embed.go embeds dist/, which must exist (with .gitkeep) in git.
      name: 'crate:keep-dist',
      apply: 'build',
      closeBundle() {
        if (!isStorybook) writeFileSync(fileURLToPath(new URL('./dist/.gitkeep', import.meta.url)), '')
      },
    },
  ]
  if (mock) {
    // Loaded lazily so the mock API never touches production builds.
    const { crateMock } = await import('./mock/plugin')
    plugins.push(crateMock({ needsSetup: env.VITE_MOCK_SETUP === '1' }))
  }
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
          // Relative to the manifest, so the app works under CRATE_BASE_PATH.
          start_url: './',
          scope: './',
          icons: [
            { src: 'pwa-192.png', sizes: '192x192', type: 'image/png' },
            { src: 'pwa-512.png', sizes: '512x512', type: 'image/png' },
            { src: 'pwa-maskable-512.png', sizes: '512x512', type: 'image/png', purpose: 'maskable' },
          ],
          share_target: {
            action: './share',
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
    // Relative asset URLs; the server injects <base href> for CRATE_BASE_PATH.
    base: './',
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
              target: env.VITE_API_TARGET || env.VITE_API_PROXY || 'http://localhost:8080',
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
