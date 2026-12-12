<script setup lang="ts">
import { Printer, Wand2 } from '@lucide/vue'
import { computed, onBeforeUnmount, onMounted, ref, watchEffect } from 'vue'
import { useI18n } from 'vue-i18n'
import LabelSheet from '@/components/capture/LabelSheet.vue'
import NativeSelect from '@/components/capture/NativeSelect.vue'
import PageHeader from '@/components/common/PageHeader.vue'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Switch from '@/components/ui/Switch.vue'
import { BASE_PATH } from '@/lib/base'
import { asnPayload, formatAsnRange, layoutLabels, parseAsnRange, sheetPreset, SHEET_PRESETS } from '@/lib/labels'
import { useNextAsn } from '@/queries/capture'

const { t } = useI18n()
const next = useNextAsn()

const sheetId = ref<string>('avery5160')
const range = ref('1-30')
const skip = ref(0)
const fullUrl = ref(true)
const guides = ref(true)

const preset = computed(() => sheetPreset(sheetId.value))
const parsed = computed(() => parseAsnRange(range.value))
const layout = computed(() => layoutLabels(preset.value, parsed.value.asns, Number(skip.value) || 0))
const perPage = computed(() => preset.value.columns * preset.value.rows)
const errorText = computed(() => {
  const e = parsed.value.error
  return e ? t(`capture.labels.errors.${e}`) : ''
})
const sheetOptions = computed(() =>
  SHEET_PRESETS.map((p) => ({
    value: p.id,
    label: `${p.name} · ${p.columns}×${p.rows} · ${p.paper === 'a4' ? 'A4' : 'Letter'}`,
  })),
)
const previewPages = computed(() => layout.value.pages.slice(0, 2))

function payload(asn: number) {
  return asnPayload(asn, fullUrl.value ? window.location.origin : '', BASE_PATH)
}

function useNext() {
  const n = next.data.value?.asn
  if (!n) return
  const count = Math.max(1, perPage.value - (Number(skip.value) || 0))
  range.value = formatAsnRange(Array.from({ length: count }, (_, i) => n + i))
}

function print() {
  window.print()
}

// The sheet must print on exactly its paper: the page size is set per preset
// and the rest of the app is hidden while this page is open (see the style block).
let pageStyle: HTMLStyleElement | null = null
onMounted(() => {
  document.body.classList.add('printing-labels')
  pageStyle = document.createElement('style')
  pageStyle.dataset.labels = ''
  document.head.append(pageStyle)
})
onBeforeUnmount(() => {
  document.body.classList.remove('printing-labels')
  pageStyle?.remove()
})
watchEffect(() => {
  if (!pageStyle) return
  const p = preset.value
  pageStyle.textContent = `@media print { @page { size: ${p.pageWidth}mm ${p.pageHeight}mm; margin: 0; } }`
})
</script>

<template>
  <div class="mx-auto w-full max-w-5xl px-4 py-6 md:px-8 md:py-8">
    <PageHeader :title="t('capture.labels.title')" :subtitle="t('capture.labels.subtitle')">
      <Button :disabled="!layout.pages.length" data-testid="print-labels" @click="print"><Printer /> {{ t('capture.labels.print') }}</Button>
    </PageHeader>

    <div class="grid gap-6 lg:grid-cols-[20rem_1fr]">
      <form class="flex flex-col gap-4 self-start rounded-xl border border-border bg-card p-5 shadow-xs" @submit.prevent>
        <div class="flex flex-col gap-1.5">
          <Label for="lbl-sheet">{{ t('capture.labels.sheet') }}</Label>
          <NativeSelect id="lbl-sheet" v-model="sheetId" :options="sheetOptions" />
          <p class="text-xs text-muted-foreground">
            {{ t('capture.labels.sheetInfo', { w: preset.labelWidth.toFixed(1), h: preset.labelHeight.toFixed(1), n: perPage }) }}
          </p>
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="lbl-range">{{ t('capture.labels.range') }}</Label>
          <Input id="lbl-range" v-model="range" :invalid="!!errorText" inputmode="numeric" class="font-mono text-xs" />
          <p v-if="errorText" class="text-xs text-destructive" role="alert">{{ errorText }}</p>
          <p v-else class="text-xs text-muted-foreground">{{ t('capture.labels.rangeHint') }}</p>
          <Button type="button" variant="subtle" size="sm" class="self-start" :disabled="!next.data.value" @click="useNext">
            <Wand2 /> {{ t('capture.labels.useNext', { n: next.data.value?.asn ?? '…' }) }}
          </Button>
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="lbl-skip">{{ t('capture.labels.skip') }}</Label>
          <Input id="lbl-skip" v-model.number="skip" type="number" min="0" :max="perPage - 1" />
          <p class="text-xs text-muted-foreground">{{ t('capture.labels.skipHint') }}</p>
        </div>
        <div class="flex items-start justify-between gap-3">
          <div>
            <Label for="lbl-url">{{ t('capture.labels.fullUrl') }}</Label>
            <p class="mt-1 text-xs text-muted-foreground">{{ t('capture.labels.fullUrlHint') }}</p>
          </div>
          <Switch id="lbl-url" v-model="fullUrl" />
        </div>
        <div class="flex items-center justify-between gap-3">
          <Label for="lbl-guides">{{ t('capture.labels.guides') }}</Label>
          <Switch id="lbl-guides" v-model="guides" />
        </div>
        <p class="rounded-lg bg-muted px-3 py-2 text-xs text-muted-foreground">{{ t('capture.labels.printTip') }}</p>
      </form>

      <section aria-labelledby="lbl-preview-h" class="min-w-0">
        <div class="mb-3 flex items-baseline justify-between gap-3">
          <h2 id="lbl-preview-h" class="text-sm font-semibold">{{ t('capture.labels.preview') }}</h2>
          <p v-if="parsed.asns.length" class="text-xs text-muted-foreground tabular-nums" data-testid="label-count">
            {{ t('capture.labels.count', { labels: parsed.asns.length, pages: layout.pages.length }) }}
          </p>
        </div>
        <p v-if="!layout.pages.length" class="rounded-xl border border-dashed border-border-strong px-4 py-12 text-center text-sm text-muted-foreground">
          {{ t('capture.labels.nothing') }}
        </p>
        <div v-else class="grid gap-4 sm:grid-cols-2">
          <div v-for="p in previewPages" :key="p.index" class="overflow-hidden rounded-lg border border-border shadow-xs">
            <LabelSheet :page="p" :preset="preset" :payload="payload" fluid :guides="guides" />
          </div>
        </div>
        <p v-if="layout.pages.length > previewPages.length" class="mt-2 text-xs text-muted-foreground">
          {{ t('capture.labels.moreSheets', { n: layout.pages.length - previewPages.length }) }}
        </p>
      </section>
    </div>

    <Teleport to="body">
      <div class="label-print-root" aria-hidden="true">
        <div v-for="p in layout.pages" :key="p.index" class="label-print-page" :style="{ height: `${preset.pageHeight - 0.5}mm` }">
          <LabelSheet :page="p" :preset="preset" :payload="payload" />
        </div>
      </div>
    </Teleport>
  </div>
</template>

<style>
.label-print-root {
  display: none;
}
@media print {
  body.printing-labels {
    background: #fff !important;
  }
  body.printing-labels > *:not(.label-print-root):not(style) {
    display: none !important;
  }
  body.printing-labels .label-print-root {
    display: block;
  }
  .label-print-page {
    overflow: hidden;
    break-inside: avoid;
    break-after: page;
  }
  .label-print-page:last-child {
    break-after: auto;
  }
}
</style>
