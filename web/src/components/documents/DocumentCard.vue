<script setup lang="ts">
import { Check } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Document } from '@/api'
import DocumentThumb from './DocumentThumb.vue'
import TagPill from './TagPill.vue'
import EntityChips from './EntityChips.vue'
import { docEntityIds } from '@/lib/entities'
import StatusBadge from './StatusBadge.vue'
import PaperBadge from '@/components/capture/PaperBadge.vue'
import { formatDate } from '@/lib/format'
import { cn } from '@/lib/utils'
import type { CardLookups } from './types'

const props = defineProps<{
  doc: Document
  selected?: boolean
  selectionMode?: boolean
  lookups?: CardLookups
  compact?: boolean
}>()
const emit = defineEmits<{ toggle: [e: MouseEvent] }>()
const { t, locale } = useI18n()

const date = computed(() => formatDate(props.doc.documentDate ?? props.doc.createdAt, locale.value))
const visibleTags = computed(() => props.lookups?.tags?.slice(0, 2) ?? [])
const extraTags = computed(() => Math.max(0, (props.lookups?.tags?.length ?? 0) - 2))
const entityIds = computed(() => docEntityIds(props.doc))
</script>

<template>
  <div
    :class="
      cn(
        'group relative flex flex-col overflow-hidden rounded-lg border bg-card transition-[border-color,box-shadow] duration-150',
        selected ? 'border-ring ring-2 ring-ring/30' : 'border-border hover:border-border-strong hover:shadow-md',
        doc.supersededBy && 'opacity-60',
      )
    "
  >
    <div class="relative aspect-[3/4] border-b border-border">
      <DocumentThumb :doc="doc" class="h-full w-full" show-type />
      <button
        type="button"
        role="checkbox"
        :aria-checked="!!selected"
        :aria-label="t('table.selectRow', { title: doc.title })"
        :class="
          cn(
            'absolute top-2 left-2 flex size-6 items-center justify-center rounded-md border shadow-sm transition-opacity duration-150',
            selected
              ? 'border-primary bg-primary text-primary-foreground opacity-100'
              : 'border-border-strong bg-background/90 text-transparent opacity-0 group-hover:opacity-100 focus-visible:opacity-100',
            selectionMode && 'opacity-100',
          )
        "
        @click.stop.prevent="emit('toggle', $event)"
      >
        <Check class="size-3.5" stroke-width="3" />
      </button>
      <div v-if="doc.status !== 'ready'" class="absolute top-2 right-2 rounded-md bg-background shadow-xs"><StatusBadge :status="doc.status" /></div>
    </div>
    <div :class="cn('flex min-w-0 flex-col gap-1', compact ? 'p-2' : 'p-2.5')">
      <div class="truncate text-[13px] font-medium leading-snug" :title="doc.title">{{ doc.title || doc.originalFilename }}</div>
      <div v-if="doc.supersededBy" class="text-[11px] text-muted-foreground">{{ t('document.superseded') }}</div>
      <div class="flex min-w-0 items-center gap-1 text-xs text-muted-foreground">
        <span v-if="lookups?.correspondentName" class="truncate">{{ lookups.correspondentName }}</span>
        <span v-if="lookups?.correspondentName" aria-hidden="true">·</span>
        <span class="shrink-0 tabular">{{ date }}</span>
      </div>
      <div v-if="!compact && visibleTags.length" class="flex min-w-0 items-center gap-1 pt-0.5">
        <TagPill v-for="tag in visibleTags" :key="tag.id" :name="tag.name" :color="tag.color" class="min-w-0" />
        <span v-if="extraTags" class="text-[11px] text-muted-foreground">+{{ extraTags }}</span>
      </div>
      <PaperBadge v-if="!compact && doc.paper && doc.paper !== 'unknown'" :status="doc.paper" class="self-start" />
      <EntityChips v-if="!compact && entityIds.length" :ids="entityIds" :max="2" class="flex-nowrap overflow-hidden" />
    </div>
  </div>
</template>
