<script setup lang="ts">
import { Check, Plus, Search } from '@lucide/vue'
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { PickerOption } from '@/components/documents/types'
import { cn } from '@/lib/utils'

/**
 * Searchable single/multi-select list with optional "create new". Rendered
 * inline (inside a popover or dialog).
 */
const props = withDefaults(
  defineProps<{
    options: PickerOption[]
    multiple?: boolean
    allowCreate?: boolean
    allowClear?: boolean
    clearLabel?: string
    placeholder?: string
    autofocus?: boolean
    maxHeight?: string
  }>(),
  { autofocus: true, maxHeight: '16rem' },
)
const model = defineModel<string | null | string[]>()
const emit = defineEmits<{ create: [name: string]; pick: [id: string | null] }>()
const { t } = useI18n()

const query = ref('')
const active = ref(0)
const input = ref<HTMLInputElement>()
const listEl = ref<HTMLElement>()
const uid = `lb-${Math.random().toString(36).slice(2, 8)}`

const selectedSet = computed(() => {
  const v = model.value
  return new Set(Array.isArray(v) ? v : v ? [v] : [])
})

type Row = { kind: 'clear' } | { kind: 'option'; option: PickerOption } | { kind: 'create'; name: string }

const rows = computed<Row[]>(() => {
  const q = query.value.trim().toLowerCase()
  const filtered = q
    ? props.options.filter((o) => o.label.toLowerCase().includes(q) || o.hint?.toLowerCase().includes(q))
    : props.options
  const out: Row[] = []
  if (props.allowClear && !q && !props.multiple) out.push({ kind: 'clear' })
  for (const option of filtered) out.push({ kind: 'option', option })
  const exact = props.options.some((o) => o.label.toLowerCase() === q)
  if (props.allowCreate && q && !exact) out.push({ kind: 'create', name: query.value.trim() })
  return out
})

watch(query, () => (active.value = 0))

onMounted(() => {
  if (props.autofocus) void nextTick(() => input.value?.focus())
})

function choose(row: Row | undefined) {
  if (!row) return
  if (row.kind === 'create') {
    emit('create', row.name)
    query.value = ''
    return
  }
  if (row.kind === 'clear') {
    model.value = null
    emit('pick', null)
    return
  }
  const id = row.option.id
  if (props.multiple) {
    const cur = Array.isArray(model.value) ? model.value : []
    model.value = cur.includes(id) ? cur.filter((x) => x !== id) : [...cur, id]
  } else {
    model.value = id
  }
  emit('pick', id)
}

function onKeydown(e: KeyboardEvent) {
  const n = rows.value.length
  if (e.key === 'ArrowDown' && n) {
    e.preventDefault()
    active.value = (active.value + 1) % n
  } else if (e.key === 'ArrowUp' && n) {
    e.preventDefault()
    active.value = (active.value - 1 + n) % n
  } else if (e.key === 'Enter') {
    e.preventDefault()
    choose(rows.value[active.value])
  } else return
  void nextTick(() => listEl.value?.querySelector(`[data-index="${active.value}"]`)?.scrollIntoView({ block: 'nearest' }))
}
</script>

<template>
  <div class="flex flex-col">
    <div class="flex h-10 items-center gap-2 border-b border-border px-3">
      <Search class="size-4 shrink-0 text-muted-foreground" />
      <input
        ref="input"
        v-model="query"
        role="combobox"
        aria-expanded="true"
        :aria-controls="uid"
        :aria-activedescendant="rows.length ? `${uid}-${active}` : undefined"
        :placeholder="placeholder ?? t('picker.search')"
        class="h-full min-w-0 flex-1 bg-transparent text-sm outline-none placeholder:text-subtle-foreground"
        @keydown="onKeydown"
      />
    </div>
    <ul
      :id="uid"
      ref="listEl"
      role="listbox"
      :aria-multiselectable="multiple || undefined"
      class="overflow-y-auto p-1 scrollbar-thin"
      :style="{ maxHeight }"
    >
      <li v-if="!rows.length" class="px-3 py-6 text-center text-sm text-muted-foreground">{{ t('picker.noResults') }}</li>
      <li
        v-for="(row, i) in rows"
        :id="`${uid}-${i}`"
        :key="row.kind === 'option' ? row.option.id : row.kind"
        role="option"
        :data-index="i"
        :aria-selected="row.kind === 'option' ? selectedSet.has(row.option.id) : row.kind === 'clear' && selectedSet.size === 0"
        :class="
          cn(
            'flex min-h-8 cursor-default items-center gap-2 rounded-md px-2 py-1 text-sm pointer-coarse:min-h-11',
            i === active ? 'bg-hover' : '',
          )
        "
        @mousemove="active = i"
        @click="choose(row)"
      >
        <template v-if="row.kind === 'option'">
          <span :style="{ width: `${(row.option.depth ?? 0) * 12}px` }" class="shrink-0" />
          <component :is="row.option.icon" v-if="row.option.icon" class="size-3.5 shrink-0" :style="{ color: row.option.color }" />
          <span v-else-if="row.option.color" class="size-2.5 shrink-0 rounded-full" :style="{ background: row.option.color }" />
          <span class="min-w-0 flex-1 truncate">{{ row.option.label }}</span>
          <span v-if="row.option.hint" class="shrink-0 text-xs text-subtle-foreground">{{ row.option.hint }}</span>
          <Check v-if="selectedSet.has(row.option.id)" class="size-4 shrink-0 text-primary-text" />
        </template>
        <template v-else-if="row.kind === 'clear'">
          <span class="flex-1 text-muted-foreground">{{ clearLabel ?? t('common.none') }}</span>
          <Check v-if="selectedSet.size === 0" class="size-4 shrink-0 text-primary-text" />
        </template>
        <template v-else>
          <Plus class="size-4 shrink-0 text-primary-text" />
          <span class="truncate text-primary-text">{{ t('picker.create', { name: row.name }) }}</span>
        </template>
      </li>
    </ul>
  </div>
</template>
