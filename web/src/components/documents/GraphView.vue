<script setup lang="ts">
import { Waypoints } from '@lucide/vue'
import { usePreferredReducedMotion } from '@vueuse/core'
import { UndirectedGraph } from 'graphology'
import Sigma from 'sigma'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import type { Document, ID } from '@/api'
import { GRAPH_LIMIT } from '@/api/graph'
import EmptyState from '@/components/ui/EmptyState.vue'
import SegmentedControl from '@/components/ui/SegmentedControl.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import type { Selection } from '@/composables/useSelection'
import { useQueryParam } from '@/composables/useQueryState'
import { usePreferences } from '@/stores/preferences'
import { useSimilarDocuments, useSimilarityGraph } from '@/queries/graph'
import { TAG_COLORS } from '@/lib/palette'
import {
  assembleGraph,
  layoutClusters,
  parseGraphMode,
  parseScore,
  starGraph,
  type GraphSource,
  type SimNode,
} from '@/lib/graph-view'
const props = defineProps<{
  docs: Document[]
  selection: Selection
  folderId?: string
  /** When set, explore mode only draws these documents (the filtered result). */
  restrictIds?: string[] | null
  loadingDocs?: boolean
}>()

const { t } = useI18n()
const router = useRouter()
const prefs = usePreferences()
const reduced = usePreferredReducedMotion()
const modeParam = useQueryParam('mode')
const scoreParam = useQueryParam('score')
const focusParam = useQueryParam('focus')

const mode = computed({
  get: () => parseGraphMode(modeParam.value),
  set: (value: 'neighborhood' | 'explore') => {
    modeParam.value = value === 'explore' ? undefined : value
  },
})
const score = computed(() => parseScore(scoreParam.value))
const percent = computed(() => Math.round(score.value * 100))

const focusId = computed(() => {
  if (mode.value !== 'neighborhood') return undefined
  return props.selection.ids.value[0] ?? focusParam.value ?? props.docs[0]?.id
})

const graphParams = computed(() =>
  mode.value === 'neighborhood'
    ? { documentId: focusId.value, limit: GRAPH_LIMIT }
    : { folderId: props.folderId, limit: GRAPH_LIMIT },
)
const graph = useSimilarityGraph(graphParams, () => mode.value === 'explore' || !!focusId.value)
const similar = useSimilarDocuments(focusId, () => mode.value === 'neighborhood' && !!focusId.value)

const webglOk = ref(typeof document !== 'undefined' && supportsWebGL2())
const host = ref<HTMLElement>()
let renderer: Sigma | null = null
let observer: ResizeObserver | null = null

const focusNode = computed<SimNode | undefined>(() => {
  const id = focusId.value
  if (!id) return undefined
  const doc = props.docs.find((item) => item.id === id)
  if (doc) return { id: doc.id, title: doc.title, folderId: doc.folderId }
  const fromGraph = graph.data.value?.nodes.find((item) => item.id === id)
  if (fromGraph) return fromGraph
  const fromSimilar = similar.data.value?.items.find((item) => item.id === id)
  if (fromSimilar) return { id: fromSimilar.id, title: fromSimilar.title, folderId: fromSimilar.folderId }
  return { id, title: id, folderId: null }
})

const source = computed<GraphSource | null>(() => {
  const data = graph.data.value
  if (data && data.nodes.length) {
    return {
      nodes: data.nodes,
      edges: data.edges,
      truncated: data.truncated || data.nodes.length >= GRAPH_LIMIT,
    }
  }
  const focus = focusNode.value
  const items = similar.data.value?.items
  if (mode.value === 'neighborhood' && focus && items?.length) {
    return starGraph(
      focus,
      items.map((item) => ({
        node: { id: item.id, title: item.title, folderId: item.folderId },
        score: item.score,
      })),
    )
  }
  return data ?? null
})

const assembled = computed(() =>
  assembleGraph({
    mode: mode.value,
    focusId: focusId.value,
    minScore: score.value,
    source: source.value,
    restrictTo: mode.value === 'explore' && props.restrictIds ? new Set(props.restrictIds) : null,
  }),
)
const laidOut = computed(() =>
  layoutClusters(
    assembled.value.nodes,
    assembled.value.edges,
    TAG_COLORS.map((color) => color.hex),
    focusId.value,
  ),
)

const reasonById = computed(() => {
  const map = new Map<string, { score: number; reason: string }>()
  for (const item of similar.data.value?.items ?? []) map.set(item.id, { score: item.score, reason: item.reason })
  return map
})

const fallback = computed(() => {
  if (mode.value === 'neighborhood' && reasonById.value.size) {
    return [...reasonById.value.entries()]
      .filter(([, item]) => item.score >= score.value)
      .map(([id, item]) => ({ id, title: titleOf(id), score: item.score, reason: item.reason }))
      .sort((a, b) => b.score - a.score || a.title.localeCompare(b.title))
  }
  const best = new Map<string, number>()
  for (const edge of assembled.value.edges) {
    best.set(edge.source, Math.max(best.get(edge.source) ?? 0, edge.score))
    best.set(edge.target, Math.max(best.get(edge.target) ?? 0, edge.score))
  }
  return assembled.value.nodes
    .map((node) => ({
      id: node.id,
      title: node.title,
      score: best.get(node.id) ?? reasonById.value.get(node.id)?.score ?? null,
      reason: reasonById.value.get(node.id)?.reason ?? '',
    }))
    .sort((a, b) => (b.score ?? -1) - (a.score ?? -1) || a.title.localeCompare(b.title))
})

const showList = computed(() => !webglOk.value && fallback.value.length > 0)
const pending = computed(() => graph.isPending.value && !source.value && !props.loadingDocs)
const unavailable = computed(
  () => !pending.value && graph.isError.value && !source.value?.nodes.length && fallback.value.length === 0,
)
const empty = computed(() => !pending.value && !unavailable.value && !laidOut.value.length && !showList.value)

const modeOptions = computed(() => [
  { value: 'neighborhood' as const, label: t('graph.neighborhood') },
  { value: 'explore' as const, label: t('graph.explore') },
])

function titleOf(id: ID) {
  return (
    props.docs.find((doc) => doc.id === id)?.title ??
    graph.data.value?.nodes.find((node) => node.id === id)?.title ??
    similar.data.value?.items.find((item) => item.id === id)?.title ??
    id
  )
}

function supportsWebGL2() {
  try {
    const canvas = document.createElement('canvas')
    return !!canvas.getContext('webgl2')
  } catch {
    return false
  }
}

function destroy() {
  observer?.disconnect()
  observer = null
  renderer?.kill()
  renderer = null
}

function mount() {
  destroy()
  const el = host.value
  if (!el || !webglOk.value || !laidOut.value.length) return
  try {
    const graphData = new UndirectedGraph()
    const edgeColor = prefs.isDark ? '#52525b' : '#d4d4d8'
    const labelColor = prefs.isDark ? '#f4f4f5' : '#27272a'
    for (const node of laidOut.value) {
      graphData.addNode(node.id, {
        x: node.x,
        y: node.y,
        size: node.size,
        color: node.color,
        label: node.title.length > 42 ? `${node.title.slice(0, 41)}…` : node.title,
      })
    }
    for (const edge of assembled.value.edges) {
      if (!graphData.hasNode(edge.source) || !graphData.hasNode(edge.target) || graphData.hasEdge(edge.source, edge.target)) continue
      graphData.addEdge(edge.source, edge.target, { size: 0.6 + edge.score * 0.8, color: edgeColor })
    }
    const created = new Sigma(graphData, el, {
      settings: {
        allowInvalidContainer: true,
        renderLabels: true,
        itemSizesReference: 'screen',
        stagePadding: 48,
        labelRenderedSizeThreshold: 1,
        hideEdgesOnMove: true,
        enableEdgeEvents: false,
        enableNodeDrag: false,
        enableCameraRotation: false,
        enableCameraMouseRotation: false,
        minCameraRatio: 0.15,
        maxCameraRatio: 8,
        zoomDuration: reduced.value === 'reduce' ? 0 : 200,
        inertiaDuration: reduced.value === 'reduce' ? 0 : 180,
      },
      nodeReducer: () => ({ labelColor, cursor: 'pointer' }),
    })
    created.on('clickNode', ({ node }) => {
      void router.push(`/documents/${node}`)
    })
    created.on('webglContextLost', () => {
      webglOk.value = false
    })
    created.resize()
    renderer = created
    observer = new ResizeObserver(() => created.resize())
    observer.observe(el)
  } catch {
    webglOk.value = false
  }
}

watch([laidOut, () => prefs.isDark, webglOk, host], () => mount(), { flush: 'post' })
onBeforeUnmount(destroy)

function setPercent(event: Event) {
  const value = Number((event.target as HTMLInputElement).value) / 100
  scoreParam.value = Math.abs(value - 0.2) < 0.001 ? undefined : value.toFixed(2)
}

function open(id: string) {
  void router.push(`/documents/${id}`)
}

function retry() {
  void graph.refetch()
  void similar.refetch()
}
</script>

<template>
  <div data-testid="view-graph" class="flex h-full min-h-[420px] flex-col">
    <div class="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3 md:px-6">
      <SegmentedControl v-model="mode" :options="modeOptions" :label="t('graph.mode')" />
      <label class="flex min-h-11 items-center gap-3 text-sm">
        <span>{{ t('graph.similarity') }}</span>
        <input
          type="range"
          min="0"
          max="100"
          step="5"
          class="h-11 w-36 accent-primary"
          :value="percent"
          :aria-valuemin="0"
          :aria-valuemax="100"
          :aria-valuenow="percent"
          :aria-valuetext="t('graph.score', { percent })"
          @input="setPercent"
        />
        <span class="w-10 text-xs text-muted-foreground tabular">{{ t('graph.score', { percent }) }}</span>
      </label>
      <p v-if="mode === 'neighborhood' && focusNode" class="min-w-0 truncate text-sm text-muted-foreground">
        {{ t('graph.around', { title: focusNode.title }) }}
      </p>
    </div>

    <p v-if="assembled.truncated" class="px-4 pb-2 text-xs text-muted-foreground md:px-6" role="status">
      {{ t('graph.truncated', { count: laidOut.length }) }}
    </p>
    <p v-if="showList" class="px-4 pb-2 text-xs text-muted-foreground md:px-6">{{ t('graph.fallback') }}</p>

    <div class="relative min-h-0 flex-1">
      <div v-if="pending" class="absolute inset-0 px-4 md:px-6">
        <Skeleton class="h-full min-h-64 rounded-xl" />
      </div>
      <EmptyState
        v-else-if="unavailable"
        :icon="Waypoints"
        :title="t('graph.unavailable')"
        :description="t('graph.unavailableBody')"
        class="h-full"
      >
        <button type="button" class="h-11 rounded-lg border border-border px-4 text-sm font-medium hover:bg-hover" @click="retry">
          {{ t('common.retry') }}
        </button>
      </EmptyState>
      <EmptyState v-else-if="empty" :icon="Waypoints" :title="t('graph.empty')" :description="t('graph.emptyBody')" class="h-full" />
      <ul v-else-if="showList" class="h-full overflow-y-auto px-4 pb-24 md:px-6">
        <li v-for="row in fallback" :key="row.id" class="border-b border-border">
          <button
            type="button"
            class="flex min-h-11 w-full items-center gap-3 py-2 text-left hover:bg-hover"
            @click="open(row.id)"
          >
            <span class="min-w-0 flex-1 truncate text-sm">{{ row.title }}</span>
            <span v-if="row.reason" class="hidden shrink-0 text-xs text-muted-foreground sm:inline">{{ row.reason }}</span>
            <span v-if="row.score != null" class="w-10 shrink-0 text-right text-xs text-muted-foreground tabular">
              {{ t('graph.score', { percent: Math.round(row.score * 100) }) }}
            </span>
          </button>
        </li>
      </ul>
      <template v-else>
        <div ref="host" class="absolute inset-0 bg-background" :aria-label="t('graph.canvas', { count: laidOut.length })" />
        <ul class="sr-only">
          <li v-for="node in laidOut" :key="node.id">
            <a :href="router.resolve(`/documents/${node.id}`).href" @click.prevent="open(node.id)">{{ node.title }}</a>
          </li>
        </ul>
      </template>
    </div>
  </div>
</template>
