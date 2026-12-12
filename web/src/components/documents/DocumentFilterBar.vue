<script setup lang="ts">
import { PopoverRoot, PopoverTrigger } from 'reka-ui'
import { Archive, Boxes, CalendarRange, ChevronDown, Folder, ListFilter, CircleDot, MapPin, Shapes, Tag, Users, X } from '@lucide/vue'
import { computed, ref, type Component } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Document } from '@/api'
import Button from '@/components/ui/Button.vue'
import Dialog from '@/components/ui/Dialog.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import PopoverContent from '@/components/ui/PopoverContent.vue'
import PickerPopover from '@/components/common/PickerPopover.vue'
import EntityPicker from '@/components/common/EntityPicker.vue'
import FacetList from './FacetList.vue'
import TagPill from './TagPill.vue'
import type { Facet, PickerOption } from './types'
import { useCorrespondentOptions, useDocumentTypeOptions, useFolderOptions, useTagOptions } from '@/composables/usePickerOptions'
import { useEntityParam, useQueryParam } from '@/composables/useQueryState'
import { useIsMobile } from '@/composables/useBreakpoints'
import { useEntities } from '@/queries'
import { useLocations } from '@/queries/capture'
import { docEntityIds, entityOptions } from '@/lib/entities'
import { cn } from '@/lib/utils'

export interface ActiveFilter {
  key: string
  label: string
  color?: string
  clear: () => void
}

const props = defineProps<{
  /** Active filters, shown as removable chips. */
  chips: ActiveFilter[]
  /** Offer a folder filter (not inside a folder). */
  showFolder?: boolean
  /** Loaded documents, used for facet counts in the mobile sheet. */
  docs?: Document[]
}>()
const emit = defineEmits<{ clearAll: [] }>()

const { t } = useI18n()
const isMobile = useIsMobile()

const tag = useQueryParam('tag')
const from = useQueryParam('from')
const kind = useQueryParam('kind')
const folder = useQueryParam('folder')
const entity = useEntityParam()
const status = useQueryParam('status')
const review = useQueryParam('needsReview')
const after = useQueryParam('after')
const before = useQueryParam('before')
const place = useQueryParam('location')
const paper = useQueryParam('paper')
const locations = useLocations()
const placeOptions = computed<PickerOption[]>(() => (locations.data.value ?? []).map((l) => ({ id: l.name, label: l.name })))
const paperOptions = computed<PickerOption[]>(() => [
  { id: 'shred_ok', label: t('capture.paper.shred_ok') },
  { id: 'keep_original', label: t('capture.paper.keep_original') },
  { id: 'unknown', label: t('capture.paper.unknown') },
])

const tagOptions = useTagOptions()
const fromOptions = useCorrespondentOptions()
const kindOptions = useDocumentTypeOptions()
const folderOptions = useFolderOptions()
const entities = useEntities()
const entityPickerOptions = computed<PickerOption[]>(() => entityOptions(entities.data.value ?? []))
const entityLabel = computed(() => {
  const names = entity.value.map((id) => entityPickerOptions.value.find((o) => o.id === id)?.label ?? '…')
  return names.length > 2 ? t('filters.entityCount', { count: names.length }) : names.join(', ')
})
const statusOptions = computed<PickerOption[]>(() => [
  { id: 'review', label: t('filters.needsReview') },
  { id: 'pending', label: t('status.pending') },
  { id: 'processing', label: t('status.processing') },
  { id: 'ready', label: t('status.ready') },
  { id: 'failed', label: t('status.failed') },
])
const statusValue = computed<string | null>({
  get: () => (review.value === 'true' || review.value === '1' ? 'review' : (status.value ?? null)),
  set: (v) => {
    review.value = v === 'review' ? 'true' : undefined
    status.value = v && v !== 'review' ? v : undefined
  },
})

interface Dimension {
  key: string
  label: string
  icon: Component
  options: PickerOption[]
  model: { value: string | null | undefined }
}

const dimensions = computed<Dimension[]>(() => {
  const out: Dimension[] = [
    { key: 'tag', label: t('filters.tag'), icon: Tag, options: tagOptions.value, model: tag },
    { key: 'from', label: t('filters.from'), icon: Users, options: fromOptions.value, model: from },
    { key: 'kind', label: t('filters.kind'), icon: Shapes, options: kindOptions.value, model: kind },
  ]
  if (props.showFolder) out.push({ key: 'folder', label: t('filters.folder'), icon: Folder, options: folderOptions.value, model: folder })
  out.push({ key: 'status', label: t('filters.status'), icon: CircleDot, options: statusOptions.value, model: statusValue })
  out.push({ key: 'location', label: t('capture.location.label'), icon: MapPin, options: placeOptions.value, model: place })
  out.push({ key: 'paper', label: t('capture.paper.label'), icon: Archive, options: paperOptions.value, model: paper })
  return out
})

function selectedLabel(d: Dimension) {
  const id = d.model.value
  return id ? d.options.find((o) => o.id === id)?.label : undefined
}

function setDimension(d: Dimension, v: string | null | string[]) {
  d.model.value = typeof v === 'string' && v ? v : undefined
}

const dateLabel = computed(() => {
  if (after.value && before.value) return t('filters.between', { from: after.value, to: before.value })
  if (after.value) return t('filters.after', { date: after.value })
  if (before.value) return t('filters.before', { date: before.value })
  return undefined
})
const datePattern = /^\d{4}-\d{2}-\d{2}$/
function setDate(which: 'after' | 'before', value: string) {
  const target = which === 'after' ? after : before
  target.value = datePattern.test(value) ? value : undefined
}

const pillClass = (active: boolean) =>
  cn(
    'h-7 w-auto min-h-7 shrink-0 gap-1.5 rounded-md border px-2 text-xs font-medium pointer-coarse:min-h-9',
    active
      ? 'border-transparent bg-primary-soft text-primary-text hover:bg-primary-soft-strong'
      : 'border-dashed border-border text-muted-foreground hover:text-foreground',
  )

// --- mobile sheet: facet lists with counts from the loaded documents ---
const sheetOpen = ref(false)
function countBy(keys: (string | null | undefined)[]) {
  const m = new Map<string, number>()
  for (const k of keys) if (k) m.set(k, (m.get(k) ?? 0) + 1)
  return m
}
function facetsFor(d: Dimension): Facet[] {
  const docs = props.docs ?? []
  const counts =
    d.key === 'tag'
      ? countBy(docs.flatMap((doc) => doc.tagIds))
      : d.key === 'from'
        ? countBy(docs.map((doc) => doc.correspondentId))
        : d.key === 'kind'
          ? countBy(docs.map((doc) => doc.documentTypeId))
          : d.key === 'folder'
            ? countBy(docs.map((doc) => doc.folderId))
            : d.key === 'location'
              ? countBy(docs.map((doc) => doc.location))
              : d.key === 'paper'
                ? countBy(docs.map((doc) => doc.paper))
                : countBy(docs.flatMap((doc): string[] => (doc.needsReview ? ['review', doc.status] : [doc.status])))
  return d.options
    .map((o) => ({ value: o.id, label: o.label, color: o.color, count: counts.get(o.id) ?? 0, active: d.model.value === o.id }))
    .filter((f) => f.active || f.count > 0)
    .sort((a, b) => Number(b.active) - Number(a.active) || b.count - a.count)
}
const entityFacets = computed<Facet[]>(() => {
  const counts = countBy((props.docs ?? []).flatMap((doc) => docEntityIds(doc)))
  return entityPickerOptions.value
    .map((o) => ({ value: o.id, label: o.label, color: o.color, count: counts.get(o.id) ?? 0, active: entity.value.includes(o.id) }))
    .filter((f) => f.active || f.count > 0)
    .sort((a, b) => Number(b.active) - Number(a.active) || b.count - a.count)
})
function toggleEntity(id: string) {
  entity.value = entity.value.includes(id) ? entity.value.filter((x) => x !== id) : [...entity.value, id]
}
function toggleFacet(d: Dimension, value: string) {
  d.model.value = d.model.value === value ? undefined : value
}
</script>

<template>
  <div class="flex flex-col gap-2" data-testid="filter-bar">
    <div v-if="!isMobile" class="flex flex-wrap items-center gap-1.5" role="toolbar" :aria-label="t('filters.title')">
      <ListFilter class="mr-0.5 size-3.5 text-subtle-foreground" aria-hidden="true" />
      <PickerPopover
        v-for="d in dimensions"
        :key="d.key"
        :model-value="d.model.value ?? null"
        :options="d.options"
        :label="d.label"
        allow-clear
        :clear-label="t('filters.anyValue')"
        hide-chevron
        :trigger-class="pillClass(!!d.model.value)"
        @update:model-value="setDimension(d, $event ?? null)"
      >
        <component :is="d.icon" class="size-3.5 shrink-0" />
        <span>{{ d.label }}</span>
        <template v-if="selectedLabel(d)">
          <span class="text-primary-text/60">:</span>
          <span class="max-w-32 truncate">{{ selectedLabel(d) }}</span>
        </template>
        <ChevronDown v-else class="size-3 opacity-60" />
      </PickerPopover>

      <EntityPicker
        :model-value="entity"
        :label="t('filters.entity')"
        no-create
        hide-chevron
        :trigger-class="pillClass(entity.length > 0)"
        @change="entity = $event"
      >
        <Boxes class="size-3.5 shrink-0" />
        <span>{{ t('filters.entity') }}</span>
        <template v-if="entity.length">
          <span class="text-primary-text/60">:</span>
          <span class="max-w-40 truncate">{{ entityLabel }}</span>
        </template>
        <ChevronDown v-else class="size-3 opacity-60" />
      </EntityPicker>

      <PopoverRoot>
        <PopoverTrigger :class="cn('inline-flex items-center outline-none focus-visible:ring-2 focus-visible:ring-ring', pillClass(!!dateLabel))" data-testid="filter-date">
          <CalendarRange class="size-3.5 shrink-0" />
          <span>{{ dateLabel ?? t('filters.date') }}</span>
          <ChevronDown v-if="!dateLabel" class="size-3 opacity-60" />
        </PopoverTrigger>
        <PopoverContent class="w-64 p-3">
          <div class="grid gap-3">
            <div class="grid gap-1.5">
              <Label for="filter-after">{{ t('filters.dateFrom') }}</Label>
              <Input id="filter-after" type="date" :model-value="after ?? ''" :max="before" @update:model-value="setDate('after', String($event))" />
            </div>
            <div class="grid gap-1.5">
              <Label for="filter-before">{{ t('filters.dateTo') }}</Label>
              <Input id="filter-before" type="date" :model-value="before ?? ''" :min="after" @update:model-value="setDate('before', String($event))" />
            </div>
            <p class="text-xs text-muted-foreground">{{ t('filters.dateHint') }}</p>
            <Button v-if="dateLabel" variant="ghost" size="sm" class="justify-self-start" @click="(after = undefined), (before = undefined)">
              {{ t('common.clear') }}
            </Button>
          </div>
        </PopoverContent>
      </PopoverRoot>
    </div>

    <div v-else>
      <Button variant="outline" size="sm" data-testid="filter-sheet" @click="sheetOpen = true">
        <ListFilter /> {{ t('filters.title') }}
        <span v-if="chips.length" class="rounded-full bg-primary px-1.5 text-[11px] leading-4 font-semibold text-primary-foreground tabular">{{ chips.length }}</span>
      </Button>
    </div>

    <div v-if="chips.length" class="flex flex-wrap items-center gap-1.5" :aria-label="t('search.activeFilters')">
      <template v-for="f in chips" :key="f.key">
        <TagPill v-if="f.key === 'tag'" :name="f.label" :color="f.color" removable size="md" @remove="f.clear()" />
        <span v-else class="inline-flex h-6 items-center gap-1 rounded-md bg-muted px-2 text-xs font-medium">
          {{ f.label }}
          <button type="button" class="text-muted-foreground hover:text-foreground" :aria-label="t('common.clear')" @click="f.clear()">
            <X class="size-3" />
          </button>
        </span>
      </template>
      <Button variant="link" size="sm" class="ml-1 text-xs" data-testid="filters-clear-all" @click="emit('clearAll')">{{ t('filters.clearAll') }}</Button>
    </div>

    <Dialog v-if="isMobile" v-model:open="sheetOpen" :title="t('filters.title')">
      <div class="flex flex-col gap-5 pb-4">
        <FacetList v-for="d in dimensions" :key="d.key" :title="d.label" :facets="facetsFor(d)" @toggle="toggleFacet(d, $event)" />
        <FacetList :title="t('filters.entity')" :facets="entityFacets" @toggle="toggleEntity($event)" />
        <section>
          <h3 class="mb-1 px-2 text-xs font-medium text-muted-foreground">{{ t('filters.date') }}</h3>
          <div class="grid grid-cols-2 gap-2 px-2">
            <Input type="date" :aria-label="t('filters.dateFrom')" :model-value="after ?? ''" @update:model-value="setDate('after', String($event))" />
            <Input type="date" :aria-label="t('filters.dateTo')" :model-value="before ?? ''" @update:model-value="setDate('before', String($event))" />
          </div>
        </section>
        <div class="flex justify-between px-2">
          <Button variant="ghost" :disabled="!chips.length" @click="emit('clearAll')">{{ t('filters.clearAll') }}</Button>
          <Button @click="sheetOpen = false">{{ t('common.done') }}</Button>
        </div>
      </div>
    </Dialog>
  </div>
</template>
