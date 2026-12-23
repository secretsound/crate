<script setup lang="ts">
import { Check, ChevronLeft, ChevronRight, Inbox, Trash2 } from '@lucide/vue'
import { usePreferredReducedMotion, onKeyStroke } from '@vueuse/core'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import SuggestionChips from '@/components/ai/SuggestionChips.vue'
import DocumentThumb from '@/components/documents/DocumentThumb.vue'
import Button from '@/components/ui/Button.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Spinner from '@/components/ui/Spinner.vue'
import { trashDocuments, updateDocument } from '@/composables/useDocumentActions'
import { formatRelative } from '@/lib/format'
import { notify } from '@/lib/notify'
import { gestureAxis, reviewDonePatch, reviewSwipe, stepIndex, SWIPE_THRESHOLD, swipeOffset } from '@/lib/review-queue'
import { isTypingTarget } from '@/lib/utils'
import { useDocumentList } from '@/queries'

const { t, locale } = useI18n()
const reduced = usePreferredReducedMotion()
const list = useDocumentList(() => ({ needsReview: true, sort: '-createdAt' }))
const docs = computed(() => list.data.value?.pages.flatMap((p) => p.items) ?? [])
const total = computed(() => list.data.value?.pages[0]?.total ?? docs.value.length)
const index = ref(0)
const current = computed(() => docs.value[index.value])
const acting = ref(false)
const dragX = ref(0)
const dragging = ref(false)

watch(docs, (items) => {
  if (index.value >= items.length) index.value = Math.max(0, items.length - 1)
})

const position = computed(() =>
  docs.value.length ? t('inbox.position', { current: index.value + 1, total: total.value }) : '',
)
const cardStyle = computed(() => ({
  transform: `translateX(${dragX.value}px)`,
  transition: dragging.value || reduced.value === 'reduce' ? 'none' : 'transform 180ms ease-out',
}))
const doneOpacity = computed(() => Math.min(1, Math.max(0, dragX.value / SWIPE_THRESHOLD)))
const trashOpacity = computed(() => Math.min(1, Math.max(0, -dragX.value / SWIPE_THRESHOLD)))

let originX = 0
let originY = 0
let pointerId = -1
let axis: 'x' | 'y' | 'undecided' = 'undecided'
let tracking = false

function go(delta: number) {
  index.value = stepIndex(index.value, docs.value.length, delta)
  dragX.value = 0
}

async function markDone() {
  const doc = current.value
  if (!doc || acting.value) return
  acting.value = true
  try {
    await updateDocument(doc.id, reviewDonePatch())
    notify(t('inbox.reviewed'))
  } finally {
    acting.value = false
    dragX.value = 0
  }
}

function trash() {
  const doc = current.value
  if (!doc || acting.value) return
  dragX.value = 0
  void trashDocuments([doc.id])
}

function onPointerDown(e: PointerEvent) {
  if (e.button !== 0 || acting.value) return
  const target = e.target
  if (target instanceof Element && target.closest('button, a, input, textarea, select')) return
  originX = e.clientX
  originY = e.clientY
  pointerId = e.pointerId
  axis = 'undecided'
  tracking = true
}

function onPointerMove(e: PointerEvent) {
  if (!tracking || e.pointerId !== pointerId) return
  const dx = e.clientX - originX
  const dy = e.clientY - originY
  if (axis === 'undecided') {
    const next = gestureAxis(dx, dy)
    if (next === 'undecided') return
    axis = next
    if (axis === 'y') {
      tracking = false
      dragX.value = 0
      dragging.value = false
      return
    }
    dragging.value = true
    if (e.currentTarget instanceof HTMLElement) e.currentTarget.setPointerCapture(e.pointerId)
  }
  if (axis !== 'x') return
  dragX.value = swipeOffset(dx)
}

function onPointerUp(e: PointerEvent) {
  if (!tracking || e.pointerId !== pointerId) return
  tracking = false
  dragging.value = false
  const action = reviewSwipe(dragX.value)
  if (action === 'done') void markDone()
  else if (action === 'trash') trash()
  else dragX.value = 0
}

function onPointerCancel(e: PointerEvent) {
  if (e.pointerId !== pointerId) return
  tracking = false
  dragging.value = false
  dragX.value = 0
}

onKeyStroke(['j', 'J', 'k', 'K', 'e', 'E'], (e) => {
  if (isTypingTarget(e.target) || e.metaKey || e.ctrlKey || e.altKey) return
  const key = e.key.toLowerCase()
  if (key === 'j') go(1)
  else if (key === 'k') go(-1)
  else if (key === 'e') void markDone()
  else return
  e.preventDefault()
})
</script>

<template>
  <div data-testid="inbox" class="flex h-full min-h-0 flex-col overflow-hidden">
    <header class="flex shrink-0 items-center justify-between gap-3 px-4 py-3">
      <div class="min-w-0">
        <h1 class="truncate text-[15px] font-semibold tracking-tight">{{ t('inbox.title') }}</h1>
        <p class="truncate text-xs text-muted-foreground">
          {{ docs.length ? t('inbox.reviewLeft', { count: docs.length }, docs.length) : t('inbox.emptyBody') }}
        </p>
      </div>
      <div v-if="current" class="flex shrink-0 items-center gap-1">
        <Button variant="ghost" size="icon-lg" :aria-label="t('inbox.previous')" :disabled="index === 0" @click="go(-1)">
          <ChevronLeft />
        </Button>
        <span class="min-w-14 text-center text-xs text-muted-foreground tabular">{{ position }}</span>
        <Button
          variant="ghost"
          size="icon-lg"
          :aria-label="t('inbox.next')"
          :disabled="index >= docs.length - 1"
          @click="go(1)"
        >
          <ChevronRight />
        </Button>
      </div>
    </header>

    <EmptyState
      v-if="!list.isPending.value && !docs.length"
      :icon="Inbox"
      :title="t('inbox.emptyTitle')"
      :description="t('inbox.emptyBody')"
      class="m-auto"
    />
    <template v-else-if="current">
      <div class="relative mx-4 min-h-0 flex-1">
        <div
          class="pointer-events-none absolute inset-0 flex items-center justify-between rounded-xl px-5 text-sm font-semibold"
          :class="dragX > 0 ? 'bg-success-soft text-success' : dragX < 0 ? 'bg-destructive-soft text-destructive' : ''"
          aria-hidden="true"
        >
          <span :style="{ opacity: doneOpacity }">{{ t('inbox.markReviewed') }}</span>
          <span :style="{ opacity: trashOpacity }">{{ t('inbox.trash') }}</span>
        </div>
        <article
          data-testid="inbox-review"
          class="absolute inset-0 flex touch-pan-y flex-col overflow-hidden rounded-xl border border-border bg-card shadow-sm select-none"
          :style="cardStyle"
          @pointerdown="onPointerDown"
          @pointermove="onPointerMove"
          @pointerup="onPointerUp"
          @pointercancel="onPointerCancel"
        >
          <div class="shrink-0 px-4 pt-4 pb-2">
            <h2 class="line-clamp-2 text-lg font-semibold tracking-tight">{{ current.title || current.originalFilename }}</h2>
            <p class="mt-1 text-xs text-muted-foreground">
              {{ formatRelative(current.createdAt, locale) }}
              <template v-if="current.pageCount && current.pageCount > 1">
                · {{ t('inbox.pageCount', { count: current.pageCount }, current.pageCount) }}
              </template>
            </p>
          </div>
          <div class="min-h-0 flex-1 px-3 pb-3">
            <DocumentThumb :doc="current" fit="contain" class="h-full rounded-lg bg-muted" />
          </div>
          <div
            v-if="!current.excludeFromAi"
            class="hidden max-h-40 shrink-0 overflow-y-auto overscroll-contain border-t border-border has-[*]:block"
          >
            <div class="px-4 py-3">
              <SuggestionChips :document-id="current.id" />
            </div>
          </div>
        </article>
      </div>

      <div class="grid shrink-0 grid-cols-3 gap-2 px-4 pt-3 pb-2">
        <Button variant="destructive" class="h-14" data-testid="inbox-trash" :disabled="acting" @click="trash">
          <Trash2 /> {{ t('inbox.trash') }}
        </Button>
        <Button
          variant="outline"
          class="h-14"
          data-testid="inbox-next"
          :disabled="acting || index >= docs.length - 1"
          @click="go(1)"
        >
          {{ t('inbox.skip') }}
        </Button>
        <Button class="h-14" data-testid="inbox-done" :disabled="acting" @click="markDone">
          <Check /> {{ t('inbox.markReviewed') }}
        </Button>
      </div>
      <p class="px-4 pb-3 text-center text-[11px] text-muted-foreground">{{ t('inbox.swipeHint') }}</p>
    </template>
    <div v-else class="flex flex-1 items-center justify-center"><Spinner /></div>
  </div>
</template>
