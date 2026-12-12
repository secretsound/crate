<script setup lang="ts">
import { Pencil, Plus, RefreshCw, ScanLine, Trash2 } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import type { NetworkScanner, ScanProfile } from '@/api'
import PromptDialog from '@/components/common/PromptDialog.vue'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { notify, notifyError } from '@/lib/notify'
import { scannerHost } from '@/lib/scan'
import { queryClient } from '@/queries'
import { ck, useScanners } from '@/queries/capture'
import AddScannerDialog from './AddScannerDialog.vue'
import CapabilityChips from './CapabilityChips.vue'
import ProfileSummary from './ProfileSummary.vue'
import ScanDialog from './ScanDialog.vue'
import ScanProfileDialog from './ScanProfileDialog.vue'
import ScannerStatus from './ScannerStatus.vue'

/** The "Network scanners" section of the Sources page. */
const { t } = useI18n()
const scanners = useScanners()
const list = computed(() => scanners.data.value ?? [])

const addOpen = ref(false)
const profileOpen = ref(false)
const profileScanner = ref<NetworkScanner | null>(null)
const profileEdit = ref<ScanProfile | null>(null)
const scanOpen = ref(false)
const scanProfileId = ref<string | undefined>()
const renaming = ref<NetworkScanner | null>(null)
const renameOpen = ref(false)
const renameDialog = ref<InstanceType<typeof PromptDialog>>()
const refreshing = ref('')

function newProfile(s: NetworkScanner) {
  profileScanner.value = s
  profileEdit.value = null
  profileOpen.value = true
}
function editProfile(s: NetworkScanner, p: ScanProfile) {
  profileScanner.value = s
  profileEdit.value = p
  profileOpen.value = true
}
function scan(p?: ScanProfile) {
  scanProfileId.value = p?.id
  scanOpen.value = true
}
function onAdded(id: string) {
  const s = (queryClient.getQueryData(ck.scanners) as { items: NetworkScanner[] } | undefined)?.items.find((x) => x.id === id)
  notify(t('capture.scanners.added'))
  if (s) newProfile(s)
}

async function refresh(s: NetworkScanner) {
  refreshing.value = s.id
  try {
    await api.scanners.refresh(s.id)
    await queryClient.invalidateQueries({ queryKey: ck.scanners })
    notify(t('capture.scanners.refreshed'))
  } catch (err) {
    notifyError(t('capture.scanners.refreshFailed'), err)
  } finally {
    refreshing.value = ''
  }
}

async function removeScanner(s: NetworkScanner) {
  try {
    await api.scanners.remove(s.id)
    await queryClient.invalidateQueries({ queryKey: ck.scanners })
    notify(t('sources.deleted'))
  } catch (err) {
    notifyError(t('sources.failed'), err)
  }
}
async function removeProfile(p: ScanProfile) {
  try {
    await api.scanners.removeProfile(p.id)
    await queryClient.invalidateQueries({ queryKey: ck.scanners })
    notify(t('sources.deleted'))
  } catch (err) {
    notifyError(t('sources.failed'), err)
  }
}

function startRename(s: NetworkScanner) {
  renaming.value = s
  renameOpen.value = true
}
async function rename(name: string) {
  const s = renaming.value
  if (!s) return
  renameDialog.value?.setBusy(true)
  try {
    await api.scanners.rename(s.id, name)
    await queryClient.invalidateQueries({ queryKey: ck.scanners })
    renameOpen.value = false
  } catch (err) {
    notifyError(t('sources.failed'), err)
  } finally {
    renameDialog.value?.setBusy(false)
  }
}
</script>

<template>
  <section class="rounded-xl border border-border bg-card p-5 shadow-xs" aria-labelledby="net-scanners-h" data-testid="network-scanners">
    <div class="flex items-start justify-between gap-4">
      <div class="min-w-0">
        <h2 id="net-scanners-h" class="text-[15px] font-semibold tracking-tight">{{ t('capture.scanners.title') }}</h2>
        <p class="mt-1 text-sm text-muted-foreground">{{ t('capture.scanners.body') }}</p>
      </div>
      <div class="flex shrink-0 gap-2">
        <Button v-if="list.some((s) => s.profiles.length)" variant="outline" @click="scan()"><ScanLine /> {{ t('capture.scanners.scan') }}</Button>
        <Button @click="addOpen = true"><Plus /> {{ t('capture.scanners.add') }}</Button>
      </div>
    </div>

    <div v-if="scanners.isPending.value" class="mt-4"><Skeleton class="h-20 w-full" /></div>
    <p v-else-if="!list.length" class="mt-4 rounded-lg border border-dashed border-border-strong px-4 py-6 text-center text-sm text-muted-foreground">
      {{ t('capture.scanners.empty') }}
    </p>
    <ul v-else class="mt-4 flex flex-col gap-3">
      <li v-for="s in list" :key="s.id" class="rounded-lg border border-border" data-testid="scanner-row">
        <div class="flex flex-wrap items-start justify-between gap-3 p-3">
          <div class="min-w-0">
            <div class="flex items-center gap-2">
              <h3 class="truncate text-sm font-semibold">{{ s.name }}</h3>
              <ScannerStatus :id="s.id" />
              <Badge v-if="s.busy" variant="warning">{{ t('capture.scanners.busy') }}</Badge>
            </div>
            <p class="mt-0.5 truncate font-mono text-xs text-muted-foreground" :title="s.address">{{ scannerHost(s.address) }}</p>
            <p v-if="s.capabilities?.makeAndModel && s.capabilities.makeAndModel !== s.name" class="text-xs text-muted-foreground">
              {{ s.capabilities.makeAndModel }}
            </p>
            <CapabilityChips :caps="s.capabilities" class="mt-2" />
          </div>
          <div class="flex shrink-0 items-center gap-1">
            <Button size="sm" :disabled="!s.profiles.length" @click="scan(s.profiles[0])"><ScanLine /> {{ t('capture.scanners.scan') }}</Button>
            <Button variant="subtle" size="icon-sm" :aria-label="t('capture.scanners.refresh')" :loading="refreshing === s.id" @click="refresh(s)">
              <RefreshCw />
            </Button>
            <Button variant="subtle" size="icon-sm" :aria-label="t('common.rename')" @click="startRename(s)"><Pencil /></Button>
            <Button variant="destructive-ghost" size="icon-sm" :aria-label="t('common.delete')" @click="removeScanner(s)"><Trash2 /></Button>
          </div>
        </div>

        <div class="border-t border-border bg-surface/50 px-3 py-2.5">
          <div class="flex items-center justify-between gap-2">
            <h4 class="text-xs font-semibold tracking-wide text-muted-foreground uppercase">{{ t('capture.scanners.profiles') }}</h4>
            <Button variant="subtle" size="sm" @click="newProfile(s)"><Plus /> {{ t('capture.scanners.addProfile') }}</Button>
          </div>
          <p v-if="!s.profiles.length" class="py-2 text-sm text-muted-foreground">{{ t('capture.scanners.noProfiles') }}</p>
          <ul v-else class="mt-1 flex flex-col">
            <li v-for="p in s.profiles" :key="p.id" class="flex items-center justify-between gap-2 py-1.5" data-testid="profile-row">
              <div class="min-w-0">
                <p class="truncate text-sm font-medium">{{ p.name }}</p>
                <ProfileSummary :profile="p" class="text-xs text-muted-foreground" />
              </div>
              <div class="flex shrink-0 items-center gap-0.5">
                <Button variant="subtle" size="sm" @click="scan(p)">{{ t('capture.scanners.scan') }}</Button>
                <Button variant="subtle" size="icon-sm" :aria-label="t('common.edit')" @click="editProfile(s, p)"><Pencil /></Button>
                <Button variant="destructive-ghost" size="icon-sm" :aria-label="t('common.delete')" @click="removeProfile(p)"><Trash2 /></Button>
              </div>
            </li>
          </ul>
        </div>
      </li>
    </ul>
    <p class="mt-4 text-xs text-muted-foreground">{{ t('capture.scanners.sane') }}</p>

    <AddScannerDialog v-model:open="addOpen" @added="onAdded" />
    <ScanProfileDialog v-if="profileScanner" v-model:open="profileOpen" :scanner="profileScanner" :profile="profileEdit" />
    <ScanDialog v-model:open="scanOpen" :profile-id="scanProfileId" />
    <PromptDialog
      ref="renameDialog"
      v-model:open="renameOpen"
      :title="t('capture.scanners.renameTitle')"
      :label="t('capture.add.name')"
      :initial="renaming?.name"
      :confirm-label="t('common.save')"
      @submit="rename"
    />
  </section>
</template>
