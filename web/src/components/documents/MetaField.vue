<script setup lang="ts">
import { Info } from '@lucide/vue'
import Tip from '@/components/ui/Tip.vue'

defineProps<{ label: string; hint?: string; for?: string }>()
</script>

<template>
  <div class="grid grid-cols-[6.5rem_minmax(0,1fr)] items-start gap-2">
    <div class="flex h-8 items-center gap-1 text-[13px] text-muted-foreground pointer-coarse:h-11">
      <label v-if="$props.for" :for="$props.for">{{ label }}</label>
      <span v-else>{{ label }}</span>
      <Tip v-if="hint" :content="hint">
        <button type="button" class="inline-flex size-4 items-center justify-center rounded-full text-subtle-foreground hover:text-foreground" :aria-label="hint">
          <Info class="size-3" />
        </button>
      </Tip>
    </div>
    <div class="min-w-0"><slot /></div>
  </div>
</template>
