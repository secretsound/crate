<script setup lang="ts">
import { ChevronRight } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import type { Folder, ID } from '@/api'
import { useFolderDropTarget } from '@/composables/useDropTarget'
import { cn } from '@/lib/utils'
import { defineComponent, h, type PropType } from 'vue'
import { RouterLink } from 'vue-router'

defineProps<{ chain: Folder[] }>()
const { t } = useI18n()

/** A breadcrumb link that also accepts dropped documents/folders. */
const Crumb = defineComponent({
  props: { id: { type: String as PropType<ID | null>, default: null }, label: { type: String, required: true }, current: Boolean },
  setup(p) {
    const { over, handlers } = useFolderDropTarget(() => p.id, { acceptFiles: false })
    return () =>
      h(
        RouterLink,
        {
          to: p.id ? { name: 'folders', params: { folderId: p.id } } : { name: 'folders' },
          'aria-current': p.current ? 'page' : undefined,
          class: cn(
            'truncate rounded px-1.5 py-0.5 transition-colors',
            p.current ? 'font-semibold text-foreground' : 'text-muted-foreground hover:bg-hover hover:text-foreground',
            over.value && 'bg-primary-soft text-primary-text ring-2 ring-ring',
          ),
          onDragenter: handlers.onDragenter,
          onDragover: handlers.onDragover,
          onDragleave: handlers.onDragleave,
          onDrop: handlers.onDrop,
        },
        () => p.label,
      )
  },
})
</script>

<template>
  <nav :aria-label="t('nav.folders')" class="-ml-1.5 flex min-w-0 items-center gap-0.5 text-sm">
    <Crumb :id="null" :label="t('browse.root')" :current="chain.length === 0" class="shrink-0" />
    <template v-for="(f, i) in chain" :key="f.id">
      <ChevronRight class="size-3.5 shrink-0 text-subtle-foreground" aria-hidden="true" />
      <Crumb :id="f.id" :label="f.name" :current="i === chain.length - 1" />
    </template>
  </nav>
</template>
