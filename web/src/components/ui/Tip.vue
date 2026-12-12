<script setup lang="ts">
import { TooltipContent, TooltipPortal, TooltipRoot, TooltipTrigger } from 'reka-ui'

withDefaults(
  defineProps<{
    content?: string
    side?: 'top' | 'right' | 'bottom' | 'left'
    shortcut?: string
    disabled?: boolean
  }>(),
  { side: 'top' },
)
</script>

<template>
  <TooltipRoot v-if="(content || $slots.content) && !disabled" :delay-duration="400">
    <TooltipTrigger as-child><slot /></TooltipTrigger>
    <TooltipPortal>
      <TooltipContent
        :side="side"
        :side-offset="6"
        class="z-[70] flex max-w-72 items-center gap-2 rounded-md bg-foreground px-2 py-1 text-xs font-medium text-background shadow-md data-[state=delayed-open]:animate-in data-[state=delayed-open]:fade-in-0 data-[state=closed]:animate-out data-[state=closed]:fade-out-0"
      >
        <slot name="content">{{ content }}</slot>
        <span v-if="shortcut" class="rounded bg-background/15 px-1 text-[11px]">{{ shortcut }}</span>
      </TooltipContent>
    </TooltipPortal>
  </TooltipRoot>
  <slot v-else />
</template>
