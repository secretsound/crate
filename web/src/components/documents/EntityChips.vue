<script setup lang="ts">
import { X } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ID } from '@/api'
import { useEntities } from '@/queries'
import { entityIcon } from '@/lib/entities'
import { safeColor } from '@/lib/palette'
import { cn } from '@/lib/utils'

const props = defineProps<{ ids: ID[]; removable?: boolean; max?: number; size?: 'sm' | 'md' }>()
const emit = defineEmits<{ remove: [id: ID] }>()
const { t } = useI18n()
const entities = useEntities()

const items = computed(() => {
  const byId = new Map((entities.data.value ?? []).map((e) => [e.id, e]))
  return props.ids.flatMap((id) => {
    const e = byId.get(id)
    return e ? [e] : []
  })
})
const shown = computed(() => (props.max ? items.value.slice(0, props.max) : items.value))
const more = computed(() => items.value.length - shown.value.length)
</script>

<template>
  <span v-if="items.length" class="inline-flex min-w-0 flex-wrap items-center gap-1">
    <span
      v-for="e in shown"
      :key="e.id"
      :class="
        cn(
          'inline-flex max-w-full items-center gap-1 rounded-full border border-border bg-surface pr-2 pl-1.5 text-foreground/85',
          size === 'md' ? 'h-6 text-xs' : 'h-5 text-[11px]',
        )
      "
      data-testid="entity-chip"
    >
      <component :is="entityIcon(e.type)" class="size-3 shrink-0" :style="{ color: safeColor(e.color) }" />
      <span class="truncate">{{ e.name }}</span>
      <button
        v-if="removable"
        type="button"
        class="-mr-1 inline-flex size-4 items-center justify-center rounded-full text-muted-foreground hover:bg-hover hover:text-foreground"
        :aria-label="t('entities.remove', { name: e.name })"
        @click.stop="emit('remove', e.id)"
      >
        <X class="size-3" />
      </button>
    </span>
    <span v-if="more > 0" class="text-[11px] text-muted-foreground">+{{ more }}</span>
  </span>
</template>
