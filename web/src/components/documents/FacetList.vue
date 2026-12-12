<script setup lang="ts">
import { Check } from '@lucide/vue'
import { ref, computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { cn } from '@/lib/utils'
import type { Facet } from './types'

const props = defineProps<{ title: string; facets: Facet[] }>()
const emit = defineEmits<{ toggle: [value: string] }>()
const { t } = useI18n()
const expanded = ref(false)
const shown = computed(() => (expanded.value ? props.facets : props.facets.slice(0, 6)))
</script>

<template>
  <section v-if="facets.length">
    <h3 class="mb-1 px-2 text-xs font-medium text-muted-foreground">{{ title }}</h3>
    <ul class="flex flex-col gap-px">
      <li v-for="f in shown" :key="f.value">
        <button
          type="button"
          :aria-pressed="f.active"
          :class="
            cn(
              'flex h-8 w-full items-center gap-2 rounded-md px-2 text-left text-[13px] transition-colors pointer-coarse:h-11',
              f.active ? 'bg-primary-soft font-medium text-primary-text' : 'hover:bg-hover',
            )
          "
          @click="emit('toggle', f.value)"
        >
          <span v-if="f.color" class="size-2 shrink-0 rounded-full" :style="{ background: f.color }" />
          <span class="min-w-0 flex-1 truncate">{{ f.label }}</span>
          <Check v-if="f.active" class="size-3.5" />
          <span v-else class="text-xs text-subtle-foreground tabular">{{ f.count }}</span>
        </button>
      </li>
    </ul>
    <button
      v-if="facets.length > 6"
      type="button"
      class="mt-0.5 px-2 text-xs font-medium text-primary-text hover:underline"
      @click="expanded = !expanded"
    >
      {{ expanded ? t('common.close') : `${t('common.more')} (${facets.length - 6})` }}
    </button>
  </section>
</template>
