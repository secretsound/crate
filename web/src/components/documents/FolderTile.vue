<script setup lang="ts">
import { Folder, FolderOpen } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import type { Folder as FolderT } from '@/api'
import { useFolderDropTarget } from '@/composables/useDropTarget'
import { startFolderDrag } from '@/lib/dnd'
import { cn } from '@/lib/utils'

const props = defineProps<{ folder: FolderT; layout: 'grid' | 'list' }>()
defineEmits<{ contextmenu: [] }>()
const { t } = useI18n()
const { over, handlers } = useFolderDropTarget(() => props.folder.id)
</script>

<template>
  <RouterLink
    :to="{ name: 'folders', params: { folderId: folder.id }, query: $route.query.view ? { view: $route.query.view } : {} }"
    draggable="true"
    :class="
      cn(
        'group flex items-center gap-3 outline-none transition-[background-color,border-color,box-shadow] duration-150 focus-visible:ring-2 focus-visible:ring-ring',
        layout === 'grid'
          ? 'h-14 rounded-lg border border-border bg-surface px-3.5 hover:border-border-strong hover:bg-hover/60'
          : 'h-11 border-b border-border px-3 hover:bg-hover/60',
        over && 'border-ring bg-primary-soft ring-2 ring-ring/40',
      )
    "
    @dragstart="startFolderDrag($event, folder.id, folder.name)"
    @contextmenu="$emit('contextmenu')"
    v-on="handlers"
  >
    <component :is="over ? FolderOpen : Folder" class="size-5 shrink-0 text-primary-text" :class="!over && 'fill-primary-soft-strong'" />
    <div class="min-w-0 flex-1">
      <div class="truncate text-[13px] font-medium">{{ folder.name }}</div>
      <div v-if="layout === 'grid'" class="text-xs text-muted-foreground">
        {{ t('common.documentsCount', { count: folder.documentCount }, folder.documentCount) }}
      </div>
    </div>
    <span v-if="layout === 'list'" class="text-xs text-muted-foreground tabular">
      {{ t('common.documentsCount', { count: folder.documentCount }, folder.documentCount) }}
    </span>
  </RouterLink>
</template>
