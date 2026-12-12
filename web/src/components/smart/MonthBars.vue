<script setup lang="ts">
import { computed } from 'vue'
import { barLayout, monthNames } from '@/lib/year-review'

/** Twelve vertical bars, January first, drawn with design tokens. */
const props = defineProps<{ values: number[]; label: string; format: (v: number) => string; locale: string; tone?: 'primary' | 'success' }>()

const W = 360
const H = 120
const bars = computed(() => barLayout(props.values, W, H))
const months = computed(() => monthNames(props.locale))
const top = computed(() => Math.max(0, ...props.values))
</script>

<template>
  <figure class="m-0">
    <svg :viewBox="`0 0 ${W} ${H + 18}`" class="h-auto w-full" role="img" :aria-label="label">
      <title>{{ label }}</title>
      <line x1="0" :x2="W" :y1="H + 0.5" :y2="H + 0.5" class="stroke-border" stroke-width="1" />
      <g v-for="b in bars" :key="b.index">
        <rect
          :x="b.x"
          :y="b.y"
          :width="b.width"
          :height="b.height"
          rx="3"
          :class="[tone === 'success' ? 'fill-success' : 'fill-primary', b.value === top && top > 0 ? 'opacity-100' : 'opacity-70']"
        >
          <title>{{ months[b.index] }}: {{ format(b.value) }}</title>
        </rect>
        <text :x="b.x + b.width / 2" :y="H + 13" text-anchor="middle" class="fill-muted-foreground" font-size="9">{{ months[b.index]?.slice(0, 3) }}</text>
      </g>
    </svg>
  </figure>
</template>
