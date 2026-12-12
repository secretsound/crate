<script setup lang="ts" generic="T extends string">
import { ToggleGroupItem, ToggleGroupRoot } from 'reka-ui'
import { cn } from '@/lib/utils'
import type { SegmentOption } from './actions'
import Tip from './Tip.vue'

const props = defineProps<{ options: SegmentOption<T>[]; label: string; iconOnly?: boolean; size?: 'sm' | 'md' }>()
const model = defineModel<T>({ required: true })

function onUpdate(v: unknown) {
  if (typeof v === 'string' && v) model.value = v as T
}
</script>

<template>
  <ToggleGroupRoot
    type="single"
    :model-value="model"
    :aria-label="label"
    class="inline-flex items-center gap-0.5 rounded-lg border border-border bg-muted/60 p-0.5"
    @update:model-value="onUpdate"
  >
    <Tip v-for="opt in props.options" :key="opt.value" :content="iconOnly ? opt.hint || opt.label : opt.hint">
      <ToggleGroupItem
        :value="opt.value"
        :disabled="opt.disabled"
        :aria-label="opt.label"
        :class="
          cn(
            'inline-flex items-center justify-center gap-1.5 rounded-md font-medium text-muted-foreground transition-colors',
            'hover:text-foreground aria-pressed:bg-background aria-pressed:text-foreground aria-pressed:shadow-sm dark:aria-pressed:bg-surface-raised',
            'shrink-0 whitespace-nowrap disabled:pointer-events-none disabled:opacity-40 [&_svg]:size-4',
            size === 'sm' ? 'h-7 px-2 text-xs' : 'h-8 px-2.5 text-[13px]',
            iconOnly && (size === 'sm' ? 'w-7 px-0' : 'w-8 px-0'),
          )
        "
      >
        <component :is="opt.icon" v-if="opt.icon" />
        <span v-if="!iconOnly">{{ opt.label }}</span>
      </ToggleGroupItem>
    </Tip>
  </ToggleGroupRoot>
</template>
