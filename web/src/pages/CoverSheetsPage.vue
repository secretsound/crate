<script setup lang="ts">
import { Plus, Printer, Trash2 } from '@lucide/vue'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import type { CoverSheet } from '@/api'
import CoverSheetView from '@/components/capture/CoverSheetView.vue'
import DestinationFields, { type Destination } from '@/components/capture/DestinationFields.vue'
import NativeSelect from '@/components/capture/NativeSelect.vue'
import PageHeader from '@/components/common/PageHeader.vue'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import Switch from '@/components/ui/Switch.vue'
import { notify, notifyError } from '@/lib/notify'
import { queryClient } from '@/queries'
import { ck, useCoverSheets } from '@/queries/capture'

const { t } = useI18n()
const sheets = useCoverSheets()
const list = computed(() => sheets.data.value ?? [])

const name = ref('')
const dest = ref<Destination>({ folderId: null, documentTypeId: null, tagIds: [], entityIds: [], location: '' })
const oneTime = ref(false)
const expires = ref(0)
const busy = ref(false)
const selectedId = ref('')
const selected = computed<CoverSheet | undefined>(() => list.value.find((s) => s.id === selectedId.value) ?? list.value[0])

const expiryOptions = computed(() => [
  { value: 0, label: t('capture.cover.never') },
  { value: 1, label: t('capture.cover.days', { n: 1 }) },
  { value: 7, label: t('capture.cover.days', { n: 7 }) },
  { value: 30, label: t('capture.cover.days', { n: 30 }) },
  { value: 90, label: t('capture.cover.days', { n: 90 }) },
])

async function create() {
  if (!name.value.trim()) return
  busy.value = true
  try {
    const made = await api.coverSheets.create({
      name: name.value.trim(),
      folderId: dest.value.folderId,
      documentTypeId: dest.value.documentTypeId,
      tagIds: dest.value.tagIds,
      entityIds: dest.value.entityIds,
      location: dest.value.location?.trim() ?? '',
      oneTime: oneTime.value,
      expiresInDays: expires.value || undefined,
    })
    await queryClient.invalidateQueries({ queryKey: ck.coverSheets })
    selectedId.value = made.id
    name.value = ''
    notify(t('capture.cover.created'))
  } catch (err) {
    notifyError(t('capture.cover.createFailed'), err)
  } finally {
    busy.value = false
  }
}

async function remove(s: CoverSheet) {
  try {
    await api.coverSheets.remove(s.id)
    await queryClient.invalidateQueries({ queryKey: ck.coverSheets })
  } catch (err) {
    notifyError(t('sources.failed'), err)
  }
}

function statusVariant(s: CoverSheet) {
  return s.status === 'active' ? 'success' : s.status === 'used' ? 'neutral' : 'warning'
}

function print() {
  window.print()
}

// A4 with no margin only while this page is open; the style is removed on leave.
let pageStyle: HTMLStyleElement | null = null
onMounted(() => {
  document.body.classList.add('printing-cover')
  pageStyle = document.createElement('style')
  pageStyle.textContent = '@media print { @page { size: A4; margin: 0; } }'
  document.head.append(pageStyle)
})
onBeforeUnmount(() => {
  document.body.classList.remove('printing-cover')
  pageStyle?.remove()
})
</script>

<template>
  <div class="mx-auto w-full max-w-5xl px-4 py-6 md:px-8 md:py-8">
    <PageHeader :title="t('capture.cover.title')" :subtitle="t('capture.cover.subtitle')">
      <Button :disabled="!selected" data-testid="print-cover" @click="print"><Printer /> {{ t('capture.cover.print') }}</Button>
    </PageHeader>

    <div class="grid gap-6 lg:grid-cols-[1fr_20rem]">
      <div class="flex min-w-0 flex-col gap-6">
        <form class="flex flex-col gap-4 rounded-xl border border-border bg-card p-5 shadow-xs" @submit.prevent="create">
          <div class="flex flex-col gap-1.5">
            <Label for="cover-name">{{ t('capture.cover.name') }}</Label>
            <Input id="cover-name" v-model="name" required maxlength="80" :placeholder="t('capture.cover.namePlaceholder')" />
          </div>
          <DestinationFields v-model="dest" with-location id-prefix="cover" />
          <div class="grid gap-4 sm:grid-cols-2">
            <div class="flex items-start justify-between gap-3 rounded-lg border border-border p-3">
              <div>
                <Label for="cover-once">{{ t('capture.cover.oneTime') }}</Label>
                <p class="mt-1 text-xs text-muted-foreground">{{ t('capture.cover.oneTimeHint') }}</p>
              </div>
              <Switch id="cover-once" v-model="oneTime" />
            </div>
            <div class="flex flex-col gap-1.5">
              <Label for="cover-exp">{{ t('capture.cover.expires') }}</Label>
              <NativeSelect id="cover-exp" v-model="expires" :options="expiryOptions" />
            </div>
          </div>
          <div class="flex justify-end">
            <Button type="submit" :loading="busy" :disabled="!name.trim()"><Plus /> {{ t('capture.cover.create') }}</Button>
          </div>
        </form>

        <section aria-labelledby="cover-list-h">
          <h2 id="cover-list-h" class="mb-2 text-sm font-semibold">{{ t('capture.cover.existing') }}</h2>
          <Skeleton v-if="sheets.isPending.value" class="h-16 w-full" />
          <p v-else-if="!list.length" class="rounded-xl border border-dashed border-border-strong px-4 py-8 text-center text-sm text-muted-foreground">
            {{ t('capture.cover.empty') }}
          </p>
          <ul v-else class="divide-y divide-border rounded-xl border border-border bg-card">
            <li v-for="s in list" :key="s.id" class="flex items-center justify-between gap-3 px-4 py-2.5" data-testid="cover-row">
              <button
                type="button"
                class="min-w-0 flex-1 rounded text-left focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                :aria-pressed="selected?.id === s.id"
                @click="selectedId = s.id"
              >
                <p class="truncate text-sm font-medium" :class="selected?.id === s.id && 'text-primary-text'">{{ s.name }}</p>
                <p class="text-xs text-muted-foreground tabular-nums">
                  {{ s.oneTime ? t('capture.cover.once') : t('capture.cover.reusable') }} · {{ t('capture.cover.uses', { n: s.useCount }) }}
                  <template v-if="s.expiresAt"> · {{ t('capture.cover.expiresOn', { date: new Date(s.expiresAt).toLocaleDateString() }) }}</template>
                </p>
              </button>
              <Badge :variant="statusVariant(s)">{{ t(`capture.cover.status.${s.status}`) }}</Badge>
              <Button variant="destructive-ghost" size="icon-sm" :aria-label="t('common.delete')" @click="remove(s)"><Trash2 /></Button>
            </li>
          </ul>
        </section>
      </div>

      <aside class="self-start" :aria-label="t('capture.cover.preview')">
        <CoverSheetView v-if="selected" :sheet="selected" />
        <p v-else class="rounded-xl border border-dashed border-border-strong px-4 py-12 text-center text-sm text-muted-foreground">
          {{ t('capture.cover.noPreview') }}
        </p>
        <p class="mt-3 text-xs text-muted-foreground">{{ t('capture.cover.hint') }}</p>
      </aside>
    </div>

    <Teleport to="body">
      <div v-if="selected" class="cover-print-root" aria-hidden="true"><CoverSheetView :sheet="selected" print /></div>
    </Teleport>
  </div>
</template>

<style>
.cover-print-root {
  display: none;
}
@media print {
  body.printing-cover > *:not(.cover-print-root):not(style) {
    display: none !important;
  }
  body.printing-cover .cover-print-root {
    display: block;
  }
}
</style>
