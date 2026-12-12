<script setup lang="ts">
import { PopoverRoot, PopoverTrigger } from 'reka-ui'
import { ChevronsUpDown } from '@lucide/vue'
import { type HTMLAttributes } from 'vue'
import PopoverContent from '@/components/ui/PopoverContent.vue'
import ListboxPicker from './ListboxPicker.vue'
import type { PickerOption } from '@/components/documents/types'
import { cn } from '@/lib/utils'

const props = defineProps<{
  options: PickerOption[]
  label: string
  multiple?: boolean
  allowCreate?: boolean
  allowClear?: boolean
  clearLabel?: string
  placeholder?: string
  triggerClass?: HTMLAttributes['class']
  hideChevron?: boolean
}>()
const model = defineModel<string | null | string[]>()
const open = defineModel<boolean>('open', { default: false })
const emit = defineEmits<{ create: [name: string]; change: [value: string | null | string[]] }>()

function onUpdate(v: string | null | string[] | undefined) {
  model.value = v ?? null
  emit('change', v ?? null)
  if (!props.multiple) open.value = false
}
</script>

<template>
  <PopoverRoot v-model:open="open">
    <PopoverTrigger
      :aria-label="label"
      :class="
        cn(
          'group flex min-h-8 w-full items-center gap-2 rounded-md px-2 text-left text-[13px] outline-none transition-colors hover:bg-hover focus-visible:ring-2 focus-visible:ring-ring data-[state=open]:bg-hover pointer-coarse:min-h-11',
          triggerClass,
        )
      "
    >
      <span class="flex min-w-0 flex-1 items-center gap-1.5"><slot /></span>
      <ChevronsUpDown v-if="!hideChevron" class="size-3.5 shrink-0 text-subtle-foreground opacity-0 group-hover:opacity-100" />
    </PopoverTrigger>
    <PopoverContent align="start" class="w-72 p-0">
      <ListboxPicker
        :model-value="model"
        :options="options"
        :multiple="multiple"
        :allow-create="allowCreate"
        :allow-clear="allowClear"
        :clear-label="clearLabel"
        :placeholder="placeholder"
        @update:model-value="onUpdate"
        @create="emit('create', $event)"
      />
    </PopoverContent>
  </PopoverRoot>
</template>
