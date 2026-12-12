<script setup lang="ts">
import type { HTMLAttributes } from 'vue'
import { ref } from 'vue'
import { cn } from '@/lib/utils'

defineOptions({ inheritAttrs: false })
const props = defineProps<{ class?: HTMLAttributes['class']; invalid?: boolean }>()
const model = defineModel<string | number | null>()
const el = ref<HTMLInputElement>()

defineExpose({ focus: () => el.value?.focus(), select: () => el.value?.select(), el })
</script>

<template>
  <input
    ref="el"
    v-model="model"
    v-bind="$attrs"
    :aria-invalid="invalid || undefined"
    :class="
      cn(
        'flex h-9 w-full min-w-0 rounded-lg border border-input bg-background px-3 text-sm text-foreground shadow-xs',
        'placeholder:text-subtle-foreground transition-[border-color,box-shadow] duration-150',
        'focus-visible:outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/20',
        'disabled:cursor-not-allowed disabled:opacity-50',
        'aria-invalid:border-destructive aria-invalid:ring-destructive/20',
        'file:border-0 file:bg-transparent file:text-sm file:font-medium',
        props.class,
      )
    "
  />
</template>
