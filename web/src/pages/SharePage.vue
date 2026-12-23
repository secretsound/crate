<script setup lang="ts">
import { FileText, Share2, Upload } from '@lucide/vue'
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import Button from '@/components/ui/Button.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import PageHeader from '@/components/common/PageHeader.vue'
import { useUploads } from '@/stores/uploads'
import { formatBytes } from '@/lib/format'

/** Landing page for the PWA share target: the service worker stashes shared files in a cache. */
const SHARE_CACHE = 'crate-share-target'

const { t, locale } = useI18n()
const router = useRouter()
const uploads = useUploads()
const files = ref<File[]>([])
const loaded = ref(false)
const sending = ref(false)
const saved = ref(false)
const savedCount = ref(0)

onMounted(async () => {
  // The next screen is a separate file. Load it while this page is open so
  // "back to the inbox" still works if the network drops before the tap.
  void import('@/pages/InboxPage.vue')
  try {
    if ('caches' in window) {
      const cache = await caches.open(SHARE_CACHE)
      for (const req of await cache.keys()) {
        const res = await cache.match(req)
        if (!res) continue
        const blob = await res.blob()
        const name = decodeURIComponent(res.headers.get('X-Filename') ?? 'shared-file')
        files.value.push(new File([blob], name, { type: blob.type }))
      }
    }
  } finally {
    loaded.value = true
  }
})

async function uploadAll() {
  if (sending.value || !files.value.length) return
  sending.value = true
  try {
    const result = await uploads.upload(files.value, null)
    // Keep the shared files if they were neither sent nor stored.
    if (result === 'error') return
    if ('caches' in window) await caches.delete(SHARE_CACHE)
    savedCount.value = files.value.length
    files.value = []
    saved.value = true
    try {
      await router.replace('/inbox')
    } catch {
      // The inbox screen isn't on this device yet. The file is already queued.
    }
  } finally {
    sending.value = false
  }
}
</script>

<template>
  <div class="mx-auto w-full max-w-xl px-4 py-6 md:py-10">
    <PageHeader :title="t('share.title')" :subtitle="files.length ? t('share.body') : undefined" />
    <EmptyState
      v-if="loaded && saved && !files.length"
      :icon="Upload"
      :title="t('share.queued')"
      :description="t('share.queuedBody', savedCount)"
      class="rounded-xl border border-dashed border-border-strong"
    />
    <EmptyState v-else-if="loaded && !files.length" :icon="Share2" :title="t('share.empty')" :description="t('share.emptyBody')" class="rounded-xl border border-dashed border-border-strong" />
    <template v-else-if="files.length">
      <ul class="mb-4 overflow-hidden rounded-xl border border-border bg-card">
        <li v-for="f in files" :key="f.name" class="flex h-12 items-center gap-3 border-b border-border px-4 text-sm last:border-0">
          <FileText class="size-4 text-muted-foreground" />
          <span class="min-w-0 flex-1 truncate">{{ f.name }}</span>
          <span class="text-xs text-muted-foreground tabular">{{ formatBytes(f.size, locale) }}</span>
        </li>
      </ul>
      <Button size="lg" class="w-full" data-testid="share-upload" :loading="sending" @click="uploadAll"><Upload /> {{ t('share.upload', { count: files.length }, files.length) }}</Button>
    </template>
  </div>
</template>
