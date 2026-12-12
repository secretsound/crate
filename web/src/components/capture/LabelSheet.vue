<script setup lang="ts">
import { computed } from 'vue'
import { labelBox, type LabelPage, type SheetPreset } from '@/lib/labels'
import { qrMatrix, type QrMatrix } from '@/lib/qr'

/**
 * One sheet of labels as a single SVG measured in millimetres, so what the
 * browser prints lines up with the sticker sheet. `fluid` scales it to its
 * container for the on-screen preview; otherwise it has its exact paper size.
 */
const props = defineProps<{
  page: LabelPage
  preset: SheetPreset
  payload: (asn: number) => string
  fluid?: boolean
  guides?: boolean
}>()

const cache = new Map<string, QrMatrix>()
function matrix(text: string): QrMatrix {
  let m = cache.get(text)
  if (!m) {
    m = qrMatrix(text)
    cache.set(text, m)
  }
  return m
}

const cells = computed(() =>
  props.page.cells.map((c) => {
    const box = labelBox(c.width, c.height, 1.2)
    return { ...c, box, qr: c.asn === null ? null : matrix(props.payload(c.asn)) }
  }),
)
</script>

<template>
  <svg
    xmlns="http://www.w3.org/2000/svg"
    :viewBox="`0 0 ${preset.pageWidth} ${preset.pageHeight}`"
    :width="fluid ? undefined : `${preset.pageWidth}mm`"
    :height="fluid ? undefined : `${preset.pageHeight}mm`"
    :class="fluid ? 'h-auto w-full bg-white' : 'block bg-white'"
    role="img"
    :aria-label="`Label sheet ${page.index + 1}`"
    data-testid="label-sheet"
  >
    <g v-for="(c, i) in cells" :key="i" :transform="`translate(${c.x} ${c.y})`">
      <rect v-if="guides" :width="c.width" :height="c.height" fill="none" stroke="#cbd5e1" stroke-width="0.15" stroke-dasharray="1 1" />
      <template v-if="c.asn !== null && c.qr">
        <svg :x="c.box.qrX" :y="c.box.qrY" :width="c.box.qr" :height="c.box.qr" :viewBox="`0 0 ${c.qr.size} ${c.qr.size}`" shape-rendering="crispEdges">
          <path :d="c.qr.path" fill="#000" />
        </svg>
        <text
          :x="c.box.side ? c.box.textX : c.width / 2"
          :y="c.box.textY + c.box.textHeight / 2"
          :font-size="c.box.fontSize"
          :text-anchor="c.box.side ? 'start' : 'middle'"
          dominant-baseline="central"
          font-family="ui-monospace, Menlo, Consolas, monospace"
          font-weight="600"
          fill="#000"
        >ASN {{ c.asn }}</text>
      </template>
    </g>
  </svg>
</template>
