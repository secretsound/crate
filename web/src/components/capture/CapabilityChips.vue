<script setup lang="ts">
import { computed, type HTMLAttributes } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ScannerCapabilities } from '@/api'
import { cn } from '@/lib/utils'

/** Small chips summarising what a scanner can do. */
const props = defineProps<{ caps: ScannerCapabilities | null; class?: HTMLAttributes['class'] }>()
const { t } = useI18n()

const chips = computed(() => {
  const c = props.caps
  if (!c) return []
  const out: string[] = []
  if (c.platen) out.push(t('capture.caps.flatbed'))
  if (c.feeder) out.push(t('capture.caps.feeder'))
  if (c.feederDuplex) out.push(t('capture.caps.duplex'))
  const dpi = [c.platen, c.feeder].flatMap((i) => i?.resolutions ?? [])
  if (dpi.length) out.push(`≤ ${Math.max(...dpi)} dpi`)
  return out
})
</script>

<template>
  <ul v-if="chips.length" :class="cn('flex flex-wrap gap-1', props.class)">
    <li v-for="c in chips" :key="c" class="rounded-full border border-border bg-background px-2 py-0.5 text-[11px] text-muted-foreground">{{ c }}</li>
  </ul>
</template>
