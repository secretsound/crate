<script setup lang="ts">
import { Maximize2, Minus, Plus, AlertCircle } from '@lucide/vue'
import { useElementSize, useDebounceFn } from '@vueuse/core'
import { computed, markRaw, nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { PDFDocumentLoadingTask, PDFDocumentProxy, RenderTask } from 'pdfjs-dist'
import Button from '@/components/ui/Button.vue'
import Spinner from '@/components/ui/Spinner.vue'
import Tip from '@/components/ui/Tip.vue'

const props = defineProps<{ src: string; /** Areas to blur per 1-based page, as fractions of the page. The file is not changed. */ masks?: Record<number, { x: number; y: number; w: number; h: number }[]> }>()
const emit = defineEmits<{ error: [] }>()
const { t } = useI18n()

const container = ref<HTMLElement>()
const { width } = useElementSize(container)
const pdf = shallowRef<PDFDocumentProxy | null>(null)
const pageSizes = ref<{ w: number; h: number }[]>([])
const status = ref<'loading' | 'ready' | 'error'>('loading')
const zoom = ref(1)
const currentPage = ref(1)
const canvases = new Map<number, HTMLCanvasElement>()
const tasks = new Map<number, RenderTask>()
const rendered = new Map<number, number>()
let observer: IntersectionObserver | null = null
const visible = new Set<number>()
let loadingTask: PDFDocumentLoadingTask | null = null

const PADDING = 24
const pageWidth = computed(() => Math.max(200, (width.value - PADDING * 2) * zoom.value))

async function load(src: string) {
  status.value = 'loading'
  void loadingTask?.destroy()
  loadingTask = null
  pdf.value = null
  pageSizes.value = []
  rendered.clear()
  try {
    const pdfjs = await import('pdfjs-dist')
    const worker = await import('pdfjs-dist/build/pdf.worker.min.mjs?url')
    pdfjs.GlobalWorkerOptions.workerSrc = worker.default
    loadingTask = pdfjs.getDocument({
      url: src,
      withCredentials: true,
      httpHeaders: { 'X-Requested-With': 'crate' },
    })
    const doc = await loadingTask.promise
    pdf.value = markRaw(doc)
    const sizes: { w: number; h: number }[] = []
    for (let i = 1; i <= doc.numPages; i++) {
      const page = await doc.getPage(i)
      const vp = page.getViewport({ scale: 1 })
      sizes.push({ w: vp.width, h: vp.height })
    }
    pageSizes.value = sizes
    status.value = 'ready'
    await nextTick()
    observe()
  } catch {
    status.value = 'error'
    emit('error')
  }
}

function observe() {
  observer?.disconnect()
  observer = new IntersectionObserver(
    (entries) => {
      for (const e of entries) {
        const n = Number((e.target as HTMLElement).dataset.page)
        if (e.isIntersecting) {
          visible.add(n)
          void renderPage(n)
        } else visible.delete(n)
      }
      if (visible.size) currentPage.value = Math.min(...visible)
    },
    { root: container.value, rootMargin: '400px 0px' },
  )
  canvases.forEach((c) => observer!.observe(c.parentElement!))
}

async function renderPage(n: number) {
  const doc = pdf.value
  const canvas = canvases.get(n)
  if (!doc || !canvas) return
  const targetWidth = Math.round(pageWidth.value)
  if (rendered.get(n) === targetWidth) return
  tasks.get(n)?.cancel()
  const page = await doc.getPage(n)
  const base = page.getViewport({ scale: 1 })
  const dpr = Math.min(window.devicePixelRatio || 1, 2)
  const viewport = page.getViewport({ scale: (targetWidth / base.width) * dpr })
  // render offscreen, then swap, to avoid flashing a blank canvas while zooming
  const off = document.createElement('canvas')
  off.width = Math.floor(viewport.width)
  off.height = Math.floor(viewport.height)
  const task = page.render({ canvas: off, viewport })
  tasks.set(n, task)
  try {
    await task.promise
    canvas.width = off.width
    canvas.height = off.height
    canvas.getContext('2d')?.drawImage(off, 0, 0)
    rendered.set(n, targetWidth)
  } catch {
    // cancelled
  } finally {
    if (tasks.get(n) === task) tasks.delete(n)
  }
}

const rerender = useDebounceFn(() => visible.forEach((n) => void renderPage(n)), 120)
watch(pageWidth, () => rerender())
watch(() => props.src, (src) => void load(src), { immediate: true })

function setCanvas(n: number, el: unknown) {
  if (el instanceof HTMLCanvasElement) canvases.set(n, el)
  else canvases.delete(n)
}

function zoomBy(delta: number) {
  zoom.value = Math.min(3, Math.max(0.5, Math.round((zoom.value + delta) * 10) / 10))
}

onBeforeUnmount(() => {
  observer?.disconnect()
  tasks.forEach((t) => t.cancel())
  void loadingTask?.destroy()
})
</script>

<template>
  <div class="relative flex h-full min-h-0 flex-col bg-muted/50">
    <div ref="container" class="min-h-0 flex-1 overflow-auto scrollbar-thin" :style="{ padding: `${PADDING}px` }">
      <div v-if="status === 'loading'" class="flex h-full flex-col items-center justify-center gap-3 text-sm text-muted-foreground">
        <Spinner class="size-5" /> {{ t('document.previewLoading') }}
      </div>
      <div v-else-if="status === 'error'" class="flex h-full flex-col items-center justify-center gap-2 text-sm text-muted-foreground">
        <AlertCircle class="size-5 text-destructive" /> {{ t('document.previewFailed') }}
      </div>
      <div v-else class="mx-auto flex flex-col items-center gap-4" :style="{ width: `${pageWidth}px` }">
        <div
          v-for="(size, i) in pageSizes"
          :key="i"
          :data-page="i + 1"
          class="relative w-full overflow-hidden rounded-sm bg-white shadow-md ring-1 ring-black/5"
          :style="{ aspectRatio: `${size.w} / ${size.h}` }"
        >
          <canvas :ref="(el) => setCanvas(i + 1, el)" class="block h-full w-full" :aria-label="t('document.pageOf', { page: i + 1, total: pageSizes.length })" role="img" />
          <div
            v-for="(b, j) in masks?.[i + 1] ?? []"
            :key="j"
            class="pointer-events-none absolute rounded-[2px] bg-neutral-500/60 backdrop-blur-md"
            data-testid="pii-mask"
            :style="{ left: `${b.x * 100}%`, top: `${b.y * 100}%`, width: `${b.w * 100}%`, height: `${b.h * 100}%` }"
          />
        </div>
      </div>
    </div>

    <div
      v-if="status === 'ready'"
      class="absolute bottom-4 left-1/2 flex -translate-x-1/2 items-center gap-0.5 rounded-lg border border-border bg-popover/95 p-1 shadow-md backdrop-blur"
    >
      <Tip :content="t('document.zoomOut')">
        <Button variant="ghost" size="icon-sm" :aria-label="t('document.zoomOut')" :disabled="zoom <= 0.5" @click="zoomBy(-0.2)"><Minus /></Button>
      </Tip>
      <span class="w-12 text-center text-xs font-medium tabular">{{ Math.round(zoom * 100) }}%</span>
      <Tip :content="t('document.zoomIn')">
        <Button variant="ghost" size="icon-sm" :aria-label="t('document.zoomIn')" :disabled="zoom >= 3" @click="zoomBy(0.2)"><Plus /></Button>
      </Tip>
      <div class="mx-1 h-4 w-px bg-border" />
      <Tip :content="t('document.fitWidth')">
        <Button variant="ghost" size="icon-sm" :aria-label="t('document.fitWidth')" @click="zoom = 1"><Maximize2 /></Button>
      </Tip>
      <div class="mx-1 h-4 w-px bg-border" />
      <span class="px-1.5 text-xs whitespace-nowrap text-muted-foreground tabular">{{ t('document.pageOf', { page: currentPage, total: pageSizes.length }) }}</span>
    </div>
  </div>
</template>
