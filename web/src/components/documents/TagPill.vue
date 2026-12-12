<script setup lang="ts">
import { X } from '@lucide/vue'
import { computed, type HTMLAttributes } from 'vue'
import { useI18n } from 'vue-i18n'
import { cn } from '@/lib/utils'
import { safeColor } from '@/lib/palette'

const props = defineProps<{
  name: string
  color?: string | null
  removable?: boolean
  size?: 'sm' | 'md'
  class?: HTMLAttributes['class']
}>()
const emit = defineEmits<{ remove: [] }>()
const { t } = useI18n()

const c = computed(() => safeColor(props.color))
</script>

<template>
  <span
    :class="
      cn(
        'inline-flex max-w-full items-center gap-1.5 rounded-md font-medium text-foreground/85 ring-1 ring-inset',
        size === 'md' ? 'h-6 px-2 text-xs' : 'h-5 px-1.5 text-[11px]',
        props.class,
      )
    "
    :style="{
      backgroundColor: `color-mix(in oklch, ${c} 12%, transparent)`,
      '--tw-ring-color': `color-mix(in oklch, ${c} 28%, transparent)`,
    }"
  >
    <span class="size-1.5 shrink-0 rounded-full" :style="{ background: c }" aria-hidden="true" />
    <span class="truncate">{{ name }}</span>
    <button
      v-if="removable"
      type="button"
      class="-mr-0.5 inline-flex size-4 items-center justify-center rounded text-muted-foreground hover:bg-foreground/10 hover:text-foreground"
      :aria-label="t('picker.removeTag', { name })"
      @click.stop="emit('remove')"
    >
      <X class="size-3" />
    </button>
  </span>
</template>
