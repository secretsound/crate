<script setup lang="ts">
import { Check, Copy } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import * as api from '@/api'
import type { SourceSettingsPatch } from '@/api'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Switch from '@/components/ui/Switch.vue'
import { notify, notifyError } from '@/lib/notify'
import { qk, queryClient } from '@/queries'
import NetworkScanners from '@/components/capture/NetworkScanners.vue'
import ScanToFolderCard from '@/components/capture/ScanToFolderCard.vue'

import SourceDefaultsCard from '@/components/access/SourceDefaultsCard.vue'
import { useMe } from '@/queries'
const { t } = useI18n()
const me = useMe()
const status = useQuery({ queryKey: qk.sourcesStatus, queryFn: () => api.sources.status() })

const username = ref('scanner')
const password = ref('')
const ftpEnabled = ref(false)
const ftpPort = ref('2121')
const ftpHost = ref('')
const barcodes = ref(true)
const copied = ref(false)
const busy = ref(false)

watch(
  status.data,
  (s) => {
    if (!s) return
    username.value = s.webdav.username || 'scanner'
    ftpEnabled.value = s.ftp.enabled
    ftpPort.value = String(s.ftp.port || 2121)
    ftpHost.value = s.ftp.publicHost || ''
    barcodes.value = s.barcodes.enabled
  },
  { immediate: true },
)

const address = computed(() => {
  const path = status.data.value?.webdav.path
  if (!path) return ''
  return `${window.location.origin}${path}`
})

async function copy() {
  if (!address.value) return
  await navigator.clipboard.writeText(address.value)
  copied.value = true
  notify(t('sources.copied'))
  setTimeout(() => (copied.value = false), 1500)
}

async function save(extra: SourceSettingsPatch = {}) {
  busy.value = true
  try {
    await api.sources.updateSettings({
      scannerUsername: username.value.trim() || 'scanner',
      scannerPassword: password.value || undefined,
      ftpEnabled: ftpEnabled.value,
      ftpPort: Number(ftpPort.value) || 2121,
      ftpPublicHost: ftpHost.value.trim(),
      barcodesEnabled: barcodes.value,
      ...extra,
    })
    password.value = ''
    notify(t('sources.saved'))
    await queryClient.invalidateQueries({ queryKey: qk.sourcesStatus })
  } catch (err) {
    notifyError(t('sources.failed'), err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="flex flex-col gap-6">
    <NetworkScanners />
    <ScanToFolderCard />
    <section class="rounded-xl border border-border bg-card p-5 shadow-xs">
      <h2 class="text-[15px] font-semibold tracking-tight">{{ t('sources.scanners.webdavTitle') }}</h2>
      <p class="mt-1 text-sm text-muted-foreground">{{ t('sources.scanners.webdavBody') }}</p>
      <div class="mt-4 flex flex-col gap-2 sm:flex-row">
        <Input :model-value="address" readonly class="font-mono text-xs" @focus="($event.target as HTMLInputElement).select()" />
        <Button variant="outline" class="shrink-0" @click="copy">
          <Check v-if="copied" />
          <Copy v-else />
          {{ t('sources.scanners.copy') }}
        </Button>
      </div>
    </section>

    <form class="rounded-xl border border-border bg-card p-5 shadow-xs" @submit.prevent="save()">
      <div class="grid gap-4 sm:grid-cols-2">
        <div class="flex flex-col gap-1.5">
          <Label for="scan-user">{{ t('sources.scanners.username') }}</Label>
          <Input id="scan-user" v-model="username" autocomplete="off" />
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="scan-pass">{{ t('sources.scanners.password') }}</Label>
          <Input id="scan-pass" v-model="password" type="password" autocomplete="new-password" />
        </div>
      </div>
      <p class="mt-2 text-xs text-muted-foreground">{{ t('sources.scanners.passwordHint') }}</p>
      <div class="mt-4 flex justify-end">
        <Button type="submit" :loading="busy">{{ t('sources.scanners.saveLogin') }}</Button>
      </div>
    </form>

    <section class="rounded-xl border border-border bg-card p-5 shadow-xs">
      <div class="flex items-start justify-between gap-4">
        <div>
          <h2 class="text-[15px] font-semibold tracking-tight">{{ t('sources.scanners.ftpTitle') }}</h2>
          <p class="mt-1 text-sm text-muted-foreground">{{ t('sources.scanners.ftpBody') }}</p>
        </div>
        <Switch v-model="ftpEnabled" :aria-label="t('sources.scanners.ftpTitle')" @update:model-value="save({ ftpEnabled: $event })" />
      </div>
      <p class="mt-3 text-sm text-warning">{{ t('sources.scanners.ftpWarning') }}</p>
      <div v-if="ftpEnabled" class="mt-4 grid gap-4 sm:grid-cols-2">
        <div class="flex flex-col gap-1.5">
          <Label for="ftp-port">{{ t('sources.scanners.ftpPort') }}</Label>
          <Input id="ftp-port" v-model="ftpPort" inputmode="numeric" @change="save()" />
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="ftp-host">{{ t('sources.scanners.ftpHost') }}</Label>
          <Input id="ftp-host" v-model="ftpHost" :placeholder="t('sources.scanners.ftpHostHint')" @change="save()" />
        </div>
      </div>
      <p v-if="status.data.value?.ftp.listening" class="mt-3 text-xs text-muted-foreground">:{{ status.data.value.ftp.port }}</p>
    </section>

    <section class="rounded-xl border border-border bg-card p-5 shadow-xs">
      <div class="flex items-start justify-between gap-4">
        <div>
          <h2 class="text-[15px] font-semibold tracking-tight">{{ t('sources.scanners.barcodes') }}</h2>
          <p class="mt-1 text-sm text-muted-foreground">{{ t('sources.scanners.barcodesHint') }}</p>
          <p v-if="status.data.value && !status.data.value.barcodes.rasterAvailable" class="mt-2 text-sm text-warning">
            {{ t('sources.scanners.rasterMissing') }}
          </p>
        </div>
        <Switch v-model="barcodes" :aria-label="t('sources.scanners.barcodes')" @update:model-value="save({ barcodesEnabled: $event })" />
      </div>
    </section>

    <SourceDefaultsCard v-if="me.data.value?.role === 'admin'" />

    <p class="rounded-xl border border-dashed border-border-strong px-4 py-3 text-sm text-muted-foreground">{{ t('sources.scanners.smb') }}</p>
  </div>
</template>
