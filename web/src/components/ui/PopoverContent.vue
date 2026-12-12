<script setup lang="ts">
import { PopoverContent, PopoverPortal } from 'reka-ui'
import type { HTMLAttributes } from 'vue'
import { cn } from '@/lib/utils'

const props = withDefaults(
  defineProps<{
    align?: 'start' | 'center' | 'end'
    side?: 'top' | 'right' | 'bottom' | 'left'
    sideOffset?: number
    class?: HTMLAttributes['class']
  }>(),
  { align: 'start', sideOffset: 6 },
)
const emit = defineEmits<{ openAutoFocus: [e: Event]; closeAutoFocus: [e: Event] }>()
</script>

<template>
  <PopoverPortal>
    <PopoverContent
      :align="align"
      :side="side"
      :side-offset="sideOffset"
      :collision-padding="8"
      :class="
        cn(
          'z-[60] w-72 rounded-lg border border-border bg-popover text-popover-foreground shadow-lg outline-none',
          'data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-[0.97]',
          'data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-[0.97] duration-150',
          props.class,
        )
      "
      @open-auto-focus="emit('openAutoFocus', $event)"
      @close-auto-focus="emit('closeAutoFocus', $event)"
    >
      <slot />
    </PopoverContent>
  </PopoverPortal>
</template>
