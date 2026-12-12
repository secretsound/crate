<script setup lang="ts">
import { Check, Columns3 } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import type { Document, ID } from '@/api'
import EmptyState from '@/components/ui/EmptyState.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import ContextMenu from './ContextMenu.vue'
import DocumentThumb from './DocumentThumb.vue'
import StatusBadge from './StatusBadge.vue'
import type { Selection } from '@/composables/useSelection'
import { useDocumentMenu } from '@/composables/useDocumentMenu'
import { updateDocument } from '@/composables/useDocumentActions'
import { useDocLookups } from './useDocLookups'
import { useFields } from '@/queries'
import { useBulk } from '@/stores/bulk'
import { dragKind, readDrop, startDocumentDrag } from '@/lib/dnd'
import { formatDate } from '@/lib/format'
import { timelineDay } from '@/lib/timeline'
import {
  assignColumn,
  boardModel,
  canDrag,
  workflowDrop,
  type BoardColumn,
  type WorkflowColumn,
} from '@/lib/board'
import { cn } from '@/lib/utils'

const props = defineProps<{
  docs: Document[]
  selection: Selection
  loading?: boolean
  /** Folder the Filed column moves unfiled documents into, when the browse location has one. */
  fileFolderId?: string | null
}>()

const { t, locale } = useI18n()
const router = useRouter()
const bulk = useBulk()
const { actionsFor } = useDocumentMenu()
const look = useDocLookups()
const fieldQuery = useFields()

const model = computed(() =>
  boardModel(
    (fieldQuery.data.value ?? []).map((field) => ({
      id: field.id,
      key: field.key,
      name: field.name,
      type: field.type,
      options: field.options,
    })),
  ),
)

const byId = computed(() => new Map(props.docs.map((doc) => [doc.id, doc])))

const columns = computed(() =>
  model.value.columns.map((column) => {
    const docs = props.docs
      .filter((doc) => assignColumn(doc, model.value) === column.id)
      .sort((a, b) => (timelineDay(b) ?? '').localeCompare(timelineDay(a) ?? '') || a.title.localeCompare(b.title))
    return { column, docs }
  }),
)

const over = ref<string | null>(null)

function label(column: BoardColumn) {
  if (column.label) return column.label
  if (column.labelKey === 'board.inbox') return t('board.inbox')
  if (column.labelKey === 'board.review') return t('board.review')
  if (column.labelKey === 'board.filed') return t('board.filed')
  if (column.labelKey === 'board.unpaid') return t('board.unpaid')
  if (column.labelKey === 'board.paid') return t('board.paid')
  if (column.labelKey === 'common.no') return t('common.no')
  return t('common.yes')
}

function hint(column: BoardColumn) {
  if (column.hintKey === 'board.inboxHint') return t('board.inboxHint')
  if (column.hintKey === 'board.reviewHint') return t('board.reviewHint')
  if (column.hintKey === 'board.filedHint') return t('board.filedHint')
  return ''
}

function open(doc: Document, e: MouseEvent) {
  if (props.selection.click(doc.id, e)) return
  void router.push(`/documents/${doc.id}`)
}

function onDragStart(doc: Document, e: DragEvent) {
  if (!canDrag(doc, model.value)) {
    e.preventDefault()
    return
  }
  const ids = props.selection.isSelected(doc.id) ? props.selection.ids.value : [doc.id]
  startDocumentDrag(e, ids, doc.title)
}

function onDragOver(column: BoardColumn, e: DragEvent) {
  if (!column.droppable || dragKind(e) !== 'documents') return
  e.preventDefault()
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'move'
  over.value = column.id
}

function onDragLeave(column: BoardColumn, e: DragEvent) {
  const next = e.relatedTarget
  if (next instanceof Node && e.currentTarget instanceof Node && e.currentTarget.contains(next)) return
  if (over.value === column.id) over.value = null
}

async function move(column: BoardColumn, ids: ID[]) {
  if (!column.droppable) return
  const moving = ids.filter((id) => {
    const doc = byId.value.get(id)
    return !!doc && canDrag(doc, model.value) && assignColumn(doc, model.value) !== column.id
  })
  if (!moving.length) return
  if (model.value.kind === 'field') {
    const fieldId = model.value.fieldId
    await Promise.all(
      moving.map((id) => {
        const doc = byId.value.get(id)
        if (!doc) return undefined
        const fields = { ...(doc.fields ?? {}) }
        if (column.value === undefined) delete fields[fieldId]
        else fields[fieldId] = column.value
        return updateDocument(id, { fields })
      }),
    )
    return
  }
  const ask: ID[] = []
  await Promise.all(
    moving.map(async (id) => {
      const doc = byId.value.get(id)
      if (!doc) return
      const result = workflowDrop(column.id as WorkflowColumn, doc, props.fileFolderId ?? null)
      if (result.patch) await updateDocument(id, result.patch)
      if (result.askFolder) ask.push(id)
    }),
  )
  if (ask.length) bulk.open('move', ask)
}

async function onDrop(column: BoardColumn, e: DragEvent) {
  over.value = null
  const ids = readDrop(e).documents ?? []
  await move(column, ids)
}

function onMoveSelect(doc: Document, event: Event) {
  const id = (event.target as HTMLSelectElement).value
  const column = model.value.columns.find((item) => item.id === id)
  if (column) void move(column, [doc.id])
}

const menuIds = ref<ID[]>([])
const menuItems = computed(() =>
  menuIds.value.length ? actionsFor(menuIds.value, { onDone: () => props.selection.clear(), selection: props.selection }) : [],
)
function onContext(doc: Document) {
  props.selection.focusFor(doc.id)
  menuIds.value = props.selection.ids.value.length ? props.selection.ids.value : [doc.id]
}

const destinations = computed(() => model.value.columns.filter((column) => column.droppable))
</script>

<template>
  <div data-testid="view-board" class="flex h-full min-h-0 flex-col">
    <EmptyState v-if="!loading && !docs.length" :icon="Columns3" :title="t('board.empty')" :description="t('board.emptyBody')" />
    <div v-else-if="loading && !docs.length" class="flex gap-3 overflow-hidden px-4 py-2 md:px-6">
      <Skeleton v-for="i in 3" :key="i" class="h-64 min-w-72 flex-1 rounded-lg" />
    </div>
    <ContextMenu v-else :items="menuItems">
      <div class="flex h-full gap-3 overflow-x-auto px-4 pt-1 pb-24 snap-x snap-mandatory md:px-6">
        <section
          v-for="{ column, docs: cards } in columns"
          :key="column.id"
          :aria-label="label(column)"
          :class="
            cn(
              'flex w-[min(100%,20rem)] min-w-[18rem] shrink-0 snap-start flex-col rounded-xl border bg-muted/40',
              over === column.id ? 'border-primary bg-primary/5' : 'border-border',
            )
          "
          @dragover="onDragOver(column, $event)"
          @dragleave="onDragLeave(column, $event)"
          @drop.prevent="onDrop(column, $event)"
        >
          <header class="px-3 pt-3 pb-2">
            <div class="flex items-baseline justify-between gap-2">
              <h2 class="text-sm font-semibold">{{ label(column) }}</h2>
              <span class="text-xs text-muted-foreground tabular">{{ cards.length }}</span>
            </div>
            <p v-if="hint(column)" class="mt-0.5 text-xs text-muted-foreground">{{ hint(column) }}</p>
          </header>
          <div class="flex min-h-32 flex-1 flex-col gap-2 overflow-y-auto px-2 pb-3">
            <p v-if="!cards.length" class="px-1 py-6 text-center text-xs text-muted-foreground">
              {{ column.droppable ? t('board.drop') : t('board.columnEmpty') }}
            </p>
            <article
              v-for="doc in cards"
              :key="doc.id"
              :draggable="canDrag(doc, model)"
              :class="
                cn(
                  'group rounded-lg border bg-card p-2 shadow-xs',
                  selection.isSelected(doc.id) ? 'border-ring ring-2 ring-ring/30' : 'border-border',
                  canDrag(doc, model) && 'cursor-grab active:cursor-grabbing',
                )
              "
              @dragstart="onDragStart(doc, $event)"
              @contextmenu="onContext(doc)"
            >
              <div class="flex min-h-11 items-center gap-2">
                <button
                  type="button"
                  role="checkbox"
                  :aria-checked="selection.isSelected(doc.id)"
                  :aria-label="t('table.selectRow', { title: doc.title })"
                  :class="
                    cn(
                      'flex size-11 shrink-0 items-center justify-center rounded-md border sm:size-8',
                      selection.isSelected(doc.id)
                        ? 'border-primary bg-primary text-primary-foreground'
                        : 'border-transparent text-transparent hover:border-border hover:text-foreground',
                    )
                  "
                  @click.stop.prevent="selection.toggle(doc.id)"
                >
                  <Check class="size-3.5" stroke-width="3" />
                </button>
                <DocumentThumb :doc="doc" class="size-11 shrink-0 rounded-md" />
                <a
                  :href="router.resolve(`/documents/${doc.id}`).href"
                  class="min-w-0 flex-1 rounded-sm outline-none focus-visible:ring-2 focus-visible:ring-ring"
                  @click.prevent="open(doc, $event)"
                >
                  <span class="block truncate text-sm font-medium">{{ doc.title }}</span>
                  <span class="block truncate text-xs text-muted-foreground">
                    <span class="tabular">{{ formatDate(timelineDay(doc), locale) }}</span>
                    <template v-if="look.correspondent(doc)"> · {{ look.correspondent(doc) }}</template>
                  </span>
                </a>
                <StatusBadge v-if="doc.status !== 'ready'" :status="doc.status" />
              </div>
              <label v-if="canDrag(doc, model)" class="mt-1 block sm:mt-0 sm:opacity-0 sm:group-hover:opacity-100 sm:group-focus-within:opacity-100">
                <span class="sr-only">{{ t('board.move') }}</span>
                <select
                  class="h-11 w-full rounded-md border border-border bg-background px-2 text-xs sm:h-8"
                  :value="assignColumn(doc, model)"
                  @click.stop
                  @change="onMoveSelect(doc, $event)"
                >
                  <option v-for="dest in destinations" :key="dest.id" :value="dest.id">{{ label(dest) }}</option>
                </select>
              </label>
            </article>
          </div>
        </section>
      </div>
    </ContextMenu>
  </div>
</template>
