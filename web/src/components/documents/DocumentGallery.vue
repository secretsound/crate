<script setup lang="ts">
import { useVirtualizer } from '@tanstack/vue-virtual'
import { useElementSize } from '@vueuse/core'
import { Check } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import type { Document, ID } from '@/api'
import Skeleton from '@/components/ui/Skeleton.vue'
import Spinner from '@/components/ui/Spinner.vue'
import DocumentThumb from './DocumentThumb.vue'
import ContextMenu from './ContextMenu.vue'
import type { Selection } from '@/composables/useSelection'
import { useDocumentMenu } from '@/composables/useDocumentMenu'
import { startDocumentDrag } from '@/lib/dnd'
import { formatDate } from '@/lib/format'
import { cn } from '@/lib/utils'

const props = defineProps<{
  docs: Document[]
  selection: Selection
  loading?: boolean
  hasMore?: boolean
  loadingMore?: boolean
}>()
const emit = defineEmits<{ loadMore: [] }>()
const { t, locale } = useI18n()
const router = useRouter()
const { actionsFor } = useDocumentMenu()

const GAP = 12
const MIN = 150
const scrollEl = ref<HTMLElement>()
const inner = ref<HTMLElement>()
const { width } = useElementSize(inner)

const cols = computed(() => Math.max(2, Math.floor((width.value + GAP) / (MIN + GAP))))
const tileW = computed(() => (width.value - GAP * (cols.value - 1)) / cols.value)
const rowH = computed(() => Math.round(tileW.value * (4 / 3)) + GAP)
const rowCount = computed(() => Math.ceil(props.docs.length / cols.value))

const virtualizer = useVirtualizer(
  computed(() => ({
    count: rowCount.value,
    getScrollElement: () => scrollEl.value ?? null,
    estimateSize: () => rowH.value || 220,
    overscan: 4,
  })),
)
watch(rowH, () => virtualizer.value.measure())
const rows = computed(() => virtualizer.value.getVirtualItems())

watch(rows, (r) => {
  const last = r[r.length - 1]
  if (last && last.index >= rowCount.value - 3 && props.hasMore && !props.loadingMore) emit('loadMore')
})

function rowDocs(index: number) {
  return props.docs.slice(index * cols.value, index * cols.value + cols.value)
}

function onClick(doc: Document, e: MouseEvent) {
  if (props.selection.click(doc.id, e)) return
  void router.push(`/documents/${doc.id}`)
}

const menuIds = ref<ID[]>([])
const menuItems = computed(() => (menuIds.value.length ? actionsFor(menuIds.value, { onDone: () => props.selection.clear(), selection: props.selection }) : []))
function onContext(doc: Document) {
  props.selection.focusFor(doc.id)
  menuIds.value = props.selection.ids.value.length ? props.selection.ids.value : [doc.id]
}
function onDragStart(doc: Document, e: DragEvent) {
  startDocumentDrag(e, props.selection.isSelected(doc.id) ? props.selection.ids.value : [doc.id], doc.title)
}
</script>

<template>
  <ContextMenu :items="menuItems">
    <div ref="scrollEl" class="h-full overflow-y-auto px-4 pt-1 pb-24 scrollbar-thin md:px-6">
      <div ref="inner" class="w-full">
        <div v-if="loading" class="grid gap-3" :style="{ gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` }">
          <Skeleton v-for="i in cols * 3" :key="i" class="aspect-[3/4] rounded-lg" />
        </div>
        <div v-else class="relative" :style="{ height: `${virtualizer.getTotalSize()}px` }">
          <div
            v-for="row in rows"
            :key="row.index"
            class="absolute inset-x-0 grid"
            :style="{
              transform: `translateY(${row.start}px)`,
              gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))`,
              gap: `${GAP}px`,
            }"
          >
            <a
              v-for="doc in rowDocs(row.index)"
              :key="doc.id"
              :href="router.resolve(`/documents/${doc.id}`).href"
              draggable="true"
              :aria-label="doc.title"
              :class="
                cn(
                  'group relative block aspect-[3/4] overflow-hidden rounded-lg border bg-card outline-none transition-[border-color,box-shadow] duration-150 focus-visible:ring-2 focus-visible:ring-ring',
                  selection.isSelected(doc.id) ? 'border-ring ring-2 ring-ring/40' : 'border-border hover:shadow-md',
                )
              "
              @click.prevent="onClick(doc, $event)"
              @contextmenu="onContext(doc)"
              @dragstart="onDragStart(doc, $event)"
            >
              <DocumentThumb :doc="doc" class="h-full w-full" />
              <div
                class="absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/70 via-black/30 to-transparent px-2.5 pt-8 pb-2 text-white opacity-0 transition-opacity duration-150 group-hover:opacity-100 group-focus-visible:opacity-100 pointer-coarse:opacity-100"
              >
                <div class="truncate text-xs font-medium">{{ doc.title }}</div>
                <div class="text-[11px] text-white/80 tabular">{{ formatDate(doc.documentDate ?? doc.createdAt, locale) }}</div>
              </div>
              <button
                type="button"
                role="checkbox"
                :aria-checked="selection.isSelected(doc.id)"
                :aria-label="t('table.selectRow', { title: doc.title })"
                :class="
                  cn(
                    'absolute top-2 left-2 flex size-6 items-center justify-center rounded-full border-2 shadow-sm transition-opacity duration-150',
                    selection.isSelected(doc.id)
                      ? 'border-primary bg-primary text-primary-foreground'
                      : 'border-white bg-black/20 text-transparent opacity-0 group-hover:opacity-100 focus-visible:opacity-100',
                    selection.count.value > 0 && 'opacity-100',
                  )
                "
                @click.stop.prevent="selection.toggle(doc.id)"
              >
                <Check class="size-3.5" stroke-width="3" />
              </button>
            </a>
          </div>
        </div>
        <div v-if="loadingMore" class="flex items-center justify-center gap-2 py-4 text-xs text-muted-foreground">
          <Spinner /> {{ t('browse.loadingMore') }}
        </div>
      </div>
    </div>
  </ContextMenu>
</template>
