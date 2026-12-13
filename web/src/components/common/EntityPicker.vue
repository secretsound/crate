<script setup lang="ts">
import { PopoverRoot, PopoverTrigger } from 'reka-ui'
import { ArrowLeft, ChevronsUpDown } from '@lucide/vue'
import { computed, ref, watch, type HTMLAttributes } from 'vue'
import { useI18n } from 'vue-i18n'
import type { EntityType, ID } from '@/api'
import PopoverContent from '@/components/ui/PopoverContent.vue'
import ListboxPicker from './ListboxPicker.vue'
import { useEntities } from '@/queries'
import { createEntity } from '@/composables/useEntityActions'
import { ENTITY_TYPES, entityIcon, entityOptions } from '@/lib/entities'
import { cn } from '@/lib/utils'

/** Picker for entities, with create-new and a type step. Single-select is the document addressee. */
const props = defineProps<{
  modelValue: ID[] | ID | null
  label: string
  /** Hide "create new" (for filters). */
  noCreate?: boolean
  /** One entity, with a way to clear it. */
  single?: boolean
  triggerClass?: HTMLAttributes['class']
  hideChevron?: boolean
}>()
const emit = defineEmits<{ change: [ids: ID[]]; select: [id: ID | null] }>()
const { t } = useI18n()
const entities = useEntities()
const open = ref(false)
const pending = ref<string | null>(null)

const options = computed(() => entityOptions(entities.data.value ?? [], (type) => t(`entities.types.${type}`)))
const pickerValue = computed(() =>
  props.single ? (typeof props.modelValue === 'string' ? props.modelValue : null) : Array.isArray(props.modelValue) ? props.modelValue : [],
)

watch(open, (v) => {
  if (!v) pending.value = null
})

function onUpdate(v: string | null | string[] | undefined) {
  if (props.single) {
    emit('select', typeof v === 'string' ? v : null)
    open.value = false
    return
  }
  emit('change', Array.isArray(v) ? v : [])
}

async function create(type: EntityType) {
  const name = pending.value
  pending.value = null
  if (!name) return
  const item = await createEntity(name, type)
  if (!item) return
  if (props.single) {
    emit('select', item.id)
    open.value = false
    return
  }
  const current = Array.isArray(props.modelValue) ? props.modelValue : []
  emit('change', [...current, item.id])
}
</script>

<template>
  <PopoverRoot v-model:open="open">
    <PopoverTrigger
      :aria-label="label"
      data-testid="entity-picker"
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
      <div v-if="pending" class="flex flex-col p-1" role="group" :aria-label="t('entities.chooseType', { name: pending })">
        <button
          type="button"
          class="mb-1 flex h-8 items-center gap-2 rounded-md px-2 text-left text-xs text-muted-foreground hover:bg-hover"
          @click="pending = null"
        >
          <ArrowLeft class="size-3.5" />
          <span class="truncate">{{ t('entities.chooseType', { name: pending }) }}</span>
        </button>
        <button
          v-for="type in ENTITY_TYPES"
          :key="type"
          type="button"
          class="flex min-h-8 items-center gap-2 rounded-md px-2 text-sm hover:bg-hover focus-visible:bg-hover focus-visible:outline-none pointer-coarse:min-h-11"
          :data-testid="`entity-type-${type}`"
          @click="create(type)"
        >
          <component :is="entityIcon(type)" class="size-4 text-muted-foreground" />
          {{ t(`entities.types.${type}`) }}
        </button>
      </div>
      <ListboxPicker
        v-else
        :model-value="pickerValue"
        :options="options"
        :multiple="!single"
        :allow-clear="single"
        :allow-create="!noCreate"
        :placeholder="t('entities.search')"
        @update:model-value="onUpdate"
        @create="pending = $event"
      />
    </PopoverContent>
  </PopoverRoot>
</template>
