<script setup lang="ts">
import { computed } from 'vue'
import { shares } from '@/lib/year-review'

/** A ranked list with a bar behind each row, sized relative to the largest. */
const props = defineProps<{ rows: { name: string; value: number; text: string }[]; tone?: 'primary' | 'success' }>()
const widths = computed(() => shares(props.rows.map((r) => r.value)))
</script>

<template>
  <ol class="flex flex-col gap-2">
    <li v-for="(row, i) in rows" :key="row.name" class="text-sm">
      <div class="flex items-baseline justify-between gap-3">
        <span class="min-w-0 truncate">{{ row.name }}</span>
        <span class="shrink-0 tabular-nums text-muted-foreground">{{ row.text }}</span>
      </div>
      <div class="mt-1 h-1.5 overflow-hidden rounded-full bg-muted" aria-hidden="true">
        <div class="h-full rounded-full" :class="tone === 'success' ? 'bg-success' : 'bg-primary'" :style="{ width: `${Math.max(2, (widths[i] ?? 0) * 100)}%` }" />
      </div>
    </li>
  </ol>
</template>
