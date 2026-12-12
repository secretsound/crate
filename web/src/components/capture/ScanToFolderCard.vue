<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Badge from '@/components/ui/Badge.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { useScanToFolder } from '@/queries/capture'

/** What to type into a scan-to-folder printer, and whether each route is live. */
const { t } = useI18n()
const info = useScanToFolder()
const host = computed(() => window.location.hostname)
const ftpHost = computed(() => info.data.value?.ftp.publicHost || host.value)

interface Row {
  key: string
  title: string
  state: 'on' | 'off' | 'setup'
  stateLabel: string
  lines: { label: string; value: string }[]
  note?: string
}

const rows = computed<Row[]>(() => {
  const d = info.data.value
  if (!d) return []
  const out: Row[] = []
  out.push({
    key: 'smb',
    title: 'SMB / CIFS',
    state: d.consume.enabled ? 'setup' : 'off',
    stateLabel: d.consume.enabled ? t('capture.folder.sidecar') : t('capture.folder.noConsume'),
    lines: [
      { label: t('capture.folder.host'), value: host.value },
      { label: t('capture.folder.port'), value: String(d.smb.port) },
      { label: t('capture.folder.share'), value: d.smb.share },
      { label: t('capture.folder.user'), value: 'scanner' },
    ],
    note: t('capture.folder.smbNote', { file: d.smb.composeFile }),
  })
  out.push({
    key: 'ftp',
    title: 'FTP',
    state: d.ftp.enabled ? (d.ftp.listening ? 'on' : 'setup') : 'off',
    stateLabel: d.ftp.enabled ? (d.ftp.listening ? t('capture.folder.listening') : t('capture.folder.notListening')) : t('capture.folder.disabled'),
    lines: [
      { label: t('capture.folder.host'), value: ftpHost.value },
      { label: t('capture.folder.port'), value: String(d.ftp.port) },
      { label: t('capture.folder.user'), value: d.ftp.username || 'scanner' },
    ],
    note: d.ftp.enabled && !d.ftp.hasPassword ? t('capture.folder.noPassword') : t('capture.folder.ftpNote'),
  })
  out.push({
    key: 'webdav',
    title: 'WebDAV',
    state: d.webdav.scannerReady ? 'on' : 'setup',
    stateLabel: d.webdav.scannerReady ? t('capture.folder.ready') : t('capture.folder.noPassword'),
    lines: [
      { label: t('capture.folder.url'), value: `${window.location.origin}${d.webdav.path}` },
      { label: t('capture.folder.user'), value: d.webdav.username || 'scanner' },
    ],
    note: t('capture.folder.webdavNote'),
  })
  return out
})
</script>

<template>
  <section class="rounded-xl border border-border bg-card p-5 shadow-xs" aria-labelledby="scan-folder-h" data-testid="scan-to-folder">
    <h2 id="scan-folder-h" class="text-[15px] font-semibold tracking-tight">{{ t('capture.folder.title') }}</h2>
    <p class="mt-1 text-sm text-muted-foreground">{{ t('capture.folder.body') }}</p>
    <Skeleton v-if="info.isPending.value" class="mt-4 h-24 w-full" />
    <div v-else class="mt-4 grid gap-3">
      <article v-for="r in rows" :key="r.key" class="flex flex-col rounded-lg border border-border p-3" :data-testid="`folder-${r.key}`">
        <div class="flex flex-wrap items-center justify-between gap-x-2 gap-y-1">
          <h3 class="text-sm font-semibold whitespace-nowrap">{{ r.title }}</h3>
          <Badge :variant="r.state === 'on' ? 'success' : r.state === 'setup' ? 'warning' : 'neutral'">{{ r.stateLabel }}</Badge>
        </div>
        <dl class="mt-2 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs">
          <template v-for="l in r.lines" :key="l.label">
            <dt class="text-muted-foreground">{{ l.label }}</dt>
            <dd class="min-w-0 font-mono break-all select-all">{{ l.value }}</dd>
          </template>
        </dl>
        <p v-if="r.note" class="mt-2 text-xs text-muted-foreground">{{ r.note }}</p>
      </article>
    </div>
    <p v-if="info.data.value?.consume.enabled" class="mt-3 text-xs text-muted-foreground">
      {{ t('capture.folder.consume', { dir: info.data.value.consume.dir }) }}
      <template v-if="info.data.value.consume.subdirsAsFolders"> {{ t('capture.folder.subdirs') }}</template>
    </p>
    <p class="mt-1 text-xs text-muted-foreground">{{ t('capture.folder.credentials') }}</p>
  </section>
</template>
