<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { CoverSheet } from '@/api'
import { useDocumentTypeOptions, useFolderOptions } from '@/composables/usePickerOptions'
import { useEntities, useTags } from '@/queries'
import { qrMatrix } from '@/lib/qr'

/** A cover sheet as printed: a big QR code and what the scan after it will get. */
const props = defineProps<{ sheet: CoverSheet; print?: boolean }>()
const { t } = useI18n()
const folders = useFolderOptions()
const kinds = useDocumentTypeOptions()
const tags = useTags()
const entities = useEntities()

const qr = computed(() => qrMatrix(props.sheet.payload, 'Q'))
const rows = computed(() => {
  const s = props.sheet
  const out: { label: string; value: string }[] = []
  const folder = folders.value.find((f) => f.id === s.folderId)?.label
  const kind = kinds.value.find((k) => k.id === s.documentTypeId)?.label
  const tagNames = (tags.data.value ?? []).filter((x) => s.tagIds.includes(x.id)).map((x) => x.name)
  const entityNames = (entities.data.value ?? []).filter((e) => s.entityIds.includes(e.id)).map((e) => e.name)
  out.push({ label: t('terms.folder'), value: folder ?? t('capture.destination.inbox') })
  if (kind) out.push({ label: t('terms.kind'), value: kind })
  if (tagNames.length) out.push({ label: t('terms.tags'), value: tagNames.join(', ') })
  if (entityNames.length) out.push({ label: t('document.entities'), value: entityNames.join(', ') })
  if (s.location) out.push({ label: t('capture.location.label'), value: s.location })
  return out
})
</script>

<template>
  <article
    :class="print ? 'flex flex-col items-center gap-6 bg-white p-[20mm] text-black' : 'flex flex-col items-center gap-4 rounded-xl border border-border bg-white p-6 text-black'"
    data-testid="cover-sheet"
  >
    <h2 :class="print ? 'text-3xl font-semibold' : 'text-lg font-semibold'">{{ sheet.name }}</h2>
    <svg
      :viewBox="`-3 -3 ${qr.size + 6} ${qr.size + 6}`"
      :class="print ? 'size-[90mm]' : 'size-48'"
      shape-rendering="crispEdges"
      role="img"
      :aria-label="t('capture.cover.qrLabel')"
    >
      <rect x="-3" y="-3" :width="qr.size + 6" :height="qr.size + 6" fill="#fff" />
      <path :d="qr.path" fill="#000" />
    </svg>
    <dl :class="print ? 'grid grid-cols-[auto_1fr] gap-x-6 gap-y-2 text-lg' : 'grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-sm'">
      <template v-for="r in rows" :key="r.label">
        <dt class="text-neutral-500">{{ r.label }}</dt>
        <dd class="font-medium">{{ r.value }}</dd>
      </template>
    </dl>
    <p :class="print ? 'max-w-md text-center text-base text-neutral-600' : 'max-w-xs text-center text-xs text-neutral-600'">
      {{ t('capture.cover.instruction') }}
    </p>
    <p class="font-mono text-[10px] text-neutral-400 select-all">{{ sheet.payload }}</p>
  </article>
</template>
