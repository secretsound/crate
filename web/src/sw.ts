/// <reference lib="webworker" />
import { cleanupOutdatedCaches, createHandlerBoundToURL, precacheAndRoute } from 'workbox-precaching'
import { NavigationRoute, registerRoute } from 'workbox-routing'

declare const self: ServiceWorkerGlobalScope & { __WB_MANIFEST: Array<{ url: string; revision: string | null }> }

export const SHARE_CACHE = 'crate-share-target'

precacheAndRoute(self.__WB_MANIFEST)
cleanupOutdatedCaches()

// Path the app is served under (CRATE_BASE_PATH), with a trailing slash.
const BASE = new URL(self.registration.scope).pathname
const escaped = BASE.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

// SPA navigation fallback, but never for the API.
registerRoute(
  new NavigationRoute(createHandlerBoundToURL('index.html'), { denylist: [new RegExp(`^${escaped}(api/|healthz)`)] }),
)

// Web Share Target: the OS POSTs shared files to <base>/share. Stash them in a cache
// and redirect to the /share page, which uploads them.
self.addEventListener('fetch', (event) => {
  const url = new URL(event.request.url)
  if (event.request.method !== 'POST' || url.pathname !== `${BASE}share`) return
  event.respondWith(
    (async () => {
      const form = await event.request.formData()
      const files = form.getAll('files').filter((f): f is File => f instanceof File)
      const cache = await caches.open(SHARE_CACHE)
      for (const key of await cache.keys()) await cache.delete(key)
      await Promise.all(
        files.map((file, i) =>
          cache.put(
            `/__share/${i}`,
            new Response(file, {
              headers: {
                'Content-Type': file.type || 'application/octet-stream',
                'X-Filename': encodeURIComponent(file.name),
              },
            }),
          ),
        ),
      )
      return Response.redirect(`${BASE}share?count=${files.length}`, 303)
    })(),
  )
})

self.addEventListener('message', (event) => {
  if (event.data?.type === 'SKIP_WAITING') void self.skipWaiting()
})
