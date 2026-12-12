<script setup lang="ts">
import { CheckCircle2, FileText, ScanLine, TriangleAlert } from '@lucide/vue'
import { useQuery } from '@tanstack/vue-query'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import * as api from '@/api'
import type { ScanJob, ScanProfile } from '@/api'
import Button from '@/components/ui/Button.vue'
import Dialog from '@/components/ui/Dialog.vue'
import Spinner from '@/components/ui/Spinner.vue'
import { isScanActive } from '@/lib/scan'
import { notifyError } from '@/lib/notify'
import { qk, queryClient } from '@/queries'
import { useScanners } from '@/queries/capture'
import ProfileSummary from './ProfileSummary.vue'
import NativeSelect from './NativeSelect.vue'

/**
 * Starts a saved scan profile on a network scanner, follows the job and
 * links to the documents it filed. Opened from the top bar, the phone Scan
 * sheet and the Sources page.
 */
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ profileId?: string }>()

const { t } = useI18n()
const router = useRouter()
const scanners = useScanners(open)

const scannerId = ref('')
const profileId = ref('')
const jobId = ref('')
const starting = ref(false)

const list = computed(() => scanners.data.value ?? [])
const scanner = computed(() => list.value.find((s) => s.id === scannerId.value))
const profiles = computed<ScanProfile[]>(() => scanner.value?.profiles ?? [])
const scannerOptions = computed(() => list.value.map((s) => ({ value: s.id, label: s.name })))

watch(
  [open, list, () => props.profileId],
  () => {
    if (!open.value || jobId.value) return
    const wanted = props.profileId
    if (wanted) {
      const owner = list.value.find((s) => s.profiles.some((p) => p.id === wanted))
      if (owner) {
        scannerId.value = owner.id
        profileId.value = wanted
        return
      }
    }
    if (!list.value.some((s) => s.id === scannerId.value)) scannerId.value = list.value[0]?.id ?? ''
    if (!profiles.value.some((p) => p.id === profileId.value)) profileId.value = profiles.value[0]?.id ?? ''
  },
  { immediate: true },
)
watch(scannerId, () => {
  if (!profiles.value.some((p) => p.id === profileId.value)) profileId.value = profiles.value[0]?.id ?? ''
})

const job = useQuery({
  queryKey: computed(() => ['scans', jobId.value] as const),
  queryFn: () => api.scanners.job(jobId.value),
  enabled: () => !!jobId.value,
  refetchInterval: (q) => (isScanActive((q.state.data as ScanJob | undefined)?.state) ? 1000 : false),
  gcTime: 0,
})
const current = computed(() => job.data.value)
const active = computed(() => isScanActive(current.value?.state))

// Refresh the library once a job has finished filing documents.
watch(
  () => current.value?.state,
  (state, prev) => {
    if (state === 'done' && prev !== 'done') {
      void queryClient.invalidateQueries({ queryKey: qk.documents })
      void queryClient.invalidateQueries({ queryKey: qk.stats })
      void queryClient.invalidateQueries({ queryKey: ['scanners'] })
    }
  },
)

async function start() {
  if (!profileId.value) return
  starting.value = true
  try {
    const started = await api.scanners.start(profileId.value)
    jobId.value = started.id
    queryClient.setQueryData(['scans', started.id], started)
  } catch (err) {
    notifyError(t('capture.scan.startFailed'), err)
  } finally {
    starting.value = false
  }
}

async function cancel() {
  if (!jobId.value) return
  try {
    queryClient.setQueryData(['scans', jobId.value], await api.scanners.cancel(jobId.value))
  } catch (err) {
    notifyError(t('capture.scan.cancelFailed'), err)
  }
}

async function carryOn() {
  if (!jobId.value) return
  try {
    queryClient.setQueryData(['scans', jobId.value], await api.scanners.continue(jobId.value))
  } catch (err) {
    notifyError(t('capture.scan.continueFailed'), err)
  }
}

function reset() {
  jobId.value = ''
}

function openDocument(id: string) {
  open.value = false
  void router.push({ name: 'document', params: { id } })
}

function openChange(v: boolean) {
  open.value = v
  if (!v && !active.value) reset()
}

const stateText = computed(() => {
  const s = current.value?.state
  if (!s) return ''
  return t(`capture.scan.state.${s}`)
})
</script>

<template>
  <Dialog :open="open" :title="t('capture.scan.title')" :description="t('capture.scan.body')" size="md" @update:open="openChange">
    <div v-if="scanners.isPending.value" class="flex justify-center py-8"><Spinner class="size-5" /></div>

    <div v-else-if="!list.length" class="py-4 text-sm text-muted-foreground" data-testid="scan-none">
      <p>{{ t('capture.scan.noScanners') }}</p>
      <RouterLink to="/sources?tab=scanners" class="mt-2 inline-block font-medium text-primary-text hover:underline" @click="open = false">
        {{ t('capture.scan.addScanner') }}
      </RouterLink>
    </div>

    <!-- choose -->
    <div v-else-if="!jobId" class="flex flex-col gap-4">
      <div v-if="list.length > 1" class="flex flex-col gap-1.5">
        <label for="scan-scanner" class="text-[13px] font-medium">{{ t('capture.scan.scanner') }}</label>
        <NativeSelect id="scan-scanner" v-model="scannerId" :options="scannerOptions" />
      </div>
      <p v-if="!profiles.length" class="text-sm text-muted-foreground" data-testid="scan-no-profiles">{{ t('capture.scan.noProfiles') }}</p>
      <fieldset v-else class="flex flex-col gap-2">
        <legend class="mb-1 text-[13px] font-medium">{{ t('capture.scan.profile') }}</legend>
        <label
          v-for="p in profiles"
          :key="p.id"
          class="flex cursor-pointer items-start gap-3 rounded-lg border border-border bg-background p-3 transition-colors has-checked:border-primary has-checked:bg-primary-soft has-focus-visible:ring-2 has-focus-visible:ring-ring"
        >
          <input v-model="profileId" type="radio" name="scan-profile" :value="p.id" class="mt-1 accent-[var(--color-primary)]" />
          <span class="min-w-0">
            <span class="block text-sm font-medium">{{ p.name }}</span>
            <ProfileSummary :profile="p" class="text-xs text-muted-foreground" />
          </span>
        </label>
      </fieldset>
      <p v-if="scanner?.busy" class="text-sm text-warning">{{ t('capture.scan.busy') }}</p>
    </div>

    <!-- progress / result -->
    <div v-else class="flex flex-col items-center gap-3 py-4 text-center" aria-live="polite" data-testid="scan-progress">
      <template v-if="active">
        <Spinner class="size-6" />
        <p class="text-sm font-medium">{{ stateText }}</p>
        <p v-if="current?.pages" class="text-xs text-muted-foreground tabular-nums">{{ t('capture.scan.pages', { count: current.pages }) }}</p>
        <p v-if="current?.state === 'flip'" class="max-w-xs text-sm text-muted-foreground">{{ current.message || t('capture.scan.flipHelp') }}</p>
      </template>
      <template v-else-if="current?.state === 'done'">
        <CheckCircle2 class="size-7 text-success" />
        <p class="text-sm font-medium">{{ t('capture.scan.done', { count: current.documentIds.length }) }}</p>
        <p class="text-xs text-muted-foreground tabular-nums">{{ t('capture.scan.pages', { count: current.pages }) }}</p>
        <ul class="flex w-full flex-col gap-1.5">
          <li v-for="(id, i) in current.documentIds.slice(0, 5)" :key="id">
            <Button variant="outline" size="sm" class="w-full justify-start" @click="openDocument(id)">
              <FileText /> {{ t('capture.scan.openDocument', { n: i + 1 }) }}
            </Button>
          </li>
        </ul>
      </template>
      <template v-else-if="current?.state === 'canceled'">
        <p class="text-sm font-medium">{{ t('capture.scan.state.canceled') }}</p>
      </template>
      <template v-else-if="current?.state === 'failed'">
        <TriangleAlert class="size-7 text-destructive" />
        <p class="text-sm font-medium">{{ t('capture.scan.state.failed') }}</p>
        <p class="max-w-sm text-sm text-muted-foreground">{{ current.error || current.message }}</p>
      </template>
      <Spinner v-else class="size-5" />
    </div>

    <template #footer>
      <template v-if="!jobId">
        <Button variant="ghost" @click="open = false">{{ t('common.cancel') }}</Button>
        <Button :disabled="!profileId || scanner?.busy" :loading="starting" @click="start"><ScanLine /> {{ t('capture.scan.start') }}</Button>
      </template>
      <template v-else-if="active">
        <Button variant="outline" @click="cancel">{{ t('capture.scan.cancel') }}</Button>
        <Button v-if="current?.state === 'flip'" @click="carryOn">{{ t('capture.scan.continue') }}</Button>
      </template>
      <template v-else>
        <Button variant="ghost" @click="open = false">{{ t('common.close') }}</Button>
        <Button variant="outline" @click="reset"><ScanLine /> {{ t('capture.scan.again') }}</Button>
      </template>
    </template>
  </Dialog>
</template>
