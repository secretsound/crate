<script setup lang="ts">
import { useId } from 'vue'

defineProps<{ title: string; description?: string }>()
const id = useId()
</script>

<template>
  <section class="rounded-xl border border-border bg-card p-5 shadow-xs" :aria-labelledby="id">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <div class="min-w-0">
        <h2 :id="id" class="text-[15px] font-semibold tracking-tight">{{ title }}</h2>
        <p v-if="description" class="mt-0.5 text-sm text-muted-foreground">{{ description }}</p>
      </div>
      <div v-if="$slots.actions" class="flex shrink-0 items-center gap-2"><slot name="actions" /></div>
    </div>
    <div class="mt-4"><slot /></div>
  </section>
</template>
